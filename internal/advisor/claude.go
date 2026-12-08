package advisor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

// DefaultModel is the Claude model used for advice.
const DefaultModel = "claude-opus-5-5"

// Errors for responses that came back but can't be used.
var (
	ErrRefused       = errors.New("Claude declined the request")
	ErrTruncated     = errors.New("Claude's answer was cut off")
	ErrInvalidAnswer = errors.New("Claude's answer did not match the skill graph")
)

// Claude is an Advisor backed by the Claude API.
type Claude struct {
	client anthropic.Client
	graph  *skillgraph.Graph
	model  string
	system string
}

// NewClaude builds a Claude advisor. Extra options (API key, base URL) are
// passed to the SDK; by default it reads ANTHROPIC_API_KEY.
func NewClaude(g *skillgraph.Graph, opts ...option.RequestOption) *Claude {
	opts = append([]option.RequestOption{option.WithMaxRetries(1)}, opts...)
	return &Claude{
		client: anthropic.NewClient(opts...),
		graph:  g,
		model:  DefaultModel,
		system: systemPrompt(g),
	}
}

func systemPrompt(g *skillgraph.Graph) string {
	var b strings.Builder
	b.WriteString(`You are a senior engineering mentor helping a developer move into an unfamiliar stack, role or project.
You only ever refer to skills from the skill graph below, by their numeric id. Levels run 1-5: 1 aware, 2 basic, 3 working, 4 strong, 5 expert.
Use the developer's existing skills: say concretely what transfers from what they already know, and skip what they don't need.
Keep reasons to one sentence and step details to two or three sentences with one concrete practice project.

Skill graph (id | name | parent id):
`)
	for _, s := range g.All() {
		parent := "-"
		if s.ParentID != nil {
			parent = fmt.Sprint(*s.ParentID)
		}
		fmt.Fprintf(&b, "%d | %s | %s\n", s.ID, s.Name, parent)
	}
	return b.String()
}

type learnerJSON struct {
	Goal            string      `json:"goal"`
	GoalKind        string      `json:"goal_kind"`
	YearsExperience float64     `json:"years_experience"`
	Skills          []skillJSON `json:"current_skills"`
	Gaps            []gapJSON   `json:"gaps,omitempty"`
}

type skillJSON struct {
	ID    int     `json:"skill_id"`
	Name  string  `json:"name"`
	Level int     `json:"level"`
	Years float64 `json:"years,omitempty"`
}

type gapJSON struct {
	ID   int    `json:"skill_id"`
	Name string `json:"name"`
	Have int    `json:"current_level"`
	Need int    `json:"target_level"`
}

func (c *Claude) learner(req Request, gaps []planner.Gap) learnerJSON {
	l := learnerJSON{Goal: req.Profile.Goal.Text, GoalKind: string(req.Profile.Goal.Kind), YearsExperience: req.Profile.YearsExperience}
	for _, s := range req.Skills {
		l.Skills = append(l.Skills, skillJSON{ID: s.SkillID, Name: c.graph.Name(s.SkillID), Level: s.Level, Years: s.Years})
	}
	for _, g := range gaps {
		l.Gaps = append(l.Gaps, gapJSON{ID: g.SkillID, Name: c.graph.Name(g.SkillID), Have: g.Have, Need: g.Need})
	}
	return l
}

func object(props map[string]any, required ...string) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

var (
	intType = map[string]any{"type": "integer"}
	strType = map[string]any{"type": "string"}
)

var targetsSchema = object(map[string]any{
	"skills": map[string]any{"type": "array", "items": object(map[string]any{
		"skill_id": intType, "level": intType, "reason": strType,
	}, "skill_id", "level", "reason")},
}, "skills")

var stepsSchema = object(map[string]any{
	"steps": map[string]any{"type": "array", "items": object(map[string]any{
		"skill_id": intType, "skill_name": strType, "title": strType, "detail": strType, "hours": intType,
	}, "skill_id", "skill_name", "title", "detail", "hours")},
}, "steps")

// Targets implements Advisor.
func (c *Claude) Targets(ctx context.Context, req Request) ([]planner.Target, error) {
	prompt, err := json.Marshal(c.learner(req, nil))
	if err != nil {
		return nil, err
	}
	var out struct {
		Skills []struct {
			SkillID int    `json:"skill_id"`
			Level   int    `json:"level"`
			Reason  string `json:"reason"`
		} `json:"skills"`
	}
	instruction := "List every skill from the graph this developer needs for their goal, with the level the goal requires. " +
		"Include skills they already have if the goal needs a higher level. Usually 5-12 skills.\n\nDeveloper:\n"
	if err := c.ask(ctx, instruction+string(prompt), targetsSchema, &out); err != nil {
		return nil, err
	}

	seen := map[int]bool{}
	var targets []planner.Target
	for _, s := range out.Skills {
		if _, ok := c.graph.ByID(s.SkillID); !ok || seen[s.SkillID] {
			continue // ignore invented or duplicate ids
		}
		seen[s.SkillID] = true
		targets = append(targets, planner.Target{
			SkillID: s.SkillID, Level: planner.ClampLevel(s.Level), Reason: s.Reason, Source: planner.SourceClaude,
		})
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: no known skills in the answer", ErrInvalidAnswer)
	}
	return targets, nil
}

// Steps implements Advisor. Claude orders the gaps and writes personalised
// guidance; any gap it leaves out is appended with the rule-based template.
func (c *Claude) Steps(ctx context.Context, req Request, gaps []planner.Gap) ([]planner.Step, error) {
	if len(gaps) == 0 {
		return nil, nil
	}
	prompt, err := json.Marshal(c.learner(req, gaps))
	if err != nil {
		return nil, err
	}
	var out struct {
		Steps []struct {
			SkillID   int    `json:"skill_id"`
			SkillName string `json:"skill_name"`
			Title     string `json:"title"`
			Detail    string `json:"detail"`
			Hours     int    `json:"hours"`
		} `json:"steps"`
	}
	instruction := "Write a learning path that closes every gap below, exactly one step per gap skill, in the order the developer should learn them " +
		"(foundations first, and use what they already know to go faster). Estimate hours realistically for their experience. " +
		"For each step, copy skill_id and skill_name exactly from the gap it closes; skill_id is not the step number.\n\nDeveloper:\n"
	if err := c.ask(ctx, instruction+string(prompt), stepsSchema, &out); err != nil {
		return nil, err
	}

	byID := make(map[int]planner.Gap, len(gaps))
	for _, g := range gaps {
		byID[g.SkillID] = g
	}
	var steps []planner.Step
	for _, s := range out.Steps {
		gap, ok := byID[s.SkillID]
		if !ok {
			// A wrong ID (for example the step number) with the right name is
			// recoverable; anything else is not a gap or is already used.
			sk, err := c.graph.Find(s.SkillName)
			if err != nil {
				continue
			}
			if gap, ok = byID[sk.ID]; !ok {
				continue
			}
			s.SkillID = sk.ID
		}
		delete(byID, s.SkillID)
		steps = append(steps, planner.Step{
			SkillID: s.SkillID, FromLevel: gap.Have, TargetLevel: gap.Need,
			Title: s.Title, Detail: s.Detail, Hours: max(s.Hours, 1),
			Status: planner.StepTodo, Source: planner.SourceClaude,
		})
	}
	if len(steps) < (len(gaps)+1)/2 {
		return nil, fmt.Errorf("%w: only %d of %d gaps covered", ErrInvalidAnswer, len(steps), len(gaps))
	}
	// Append anything Claude skipped, in rule order.
	var missing []planner.Gap
	for _, g := range gaps {
		if _, left := byID[g.SkillID]; left {
			missing = append(missing, g)
		}
	}
	steps = append(steps, planner.RuleSteps(c.graph, missing)...)
	for i := range steps {
		steps[i].Position = i + 1
	}
	return steps, nil
}

// ask sends one request with a JSON-schema constrained answer and decodes it.
func (c *Claude) ask(ctx context.Context, prompt string, schema map[string]any, dst any) error {
	msg, err := c.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     c.model,
		MaxTokens: 16000,
		System:    []anthropic.BetaTextBlockParam{{Text: c.system}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt)),
		},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffortLow,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: schema},
		},
		// If a safety classifier declines, let the API retry on a fallback model.
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})
	if err != nil {
		return err
	}
	switch msg.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return ErrRefused
	case anthropic.BetaStopReasonMaxTokens:
		return ErrTruncated
	}
	var text strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	if err := json.Unmarshal([]byte(text.String()), dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidAnswer, err)
	}
	return nil
}

// describe turns an error from the Claude call into a short, user-facing reason.
func describe(err error, timeout time.Duration) error {
	var apiErr *anthropic.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("no answer within %s", timeout)
	case errors.As(err, &apiErr):
		switch apiErr.StatusCode {
		case 401:
			return errors.New("API key rejected (401)")
		case 429:
			return errors.New("rate limited (429)")
		case 529:
			return errors.New("API overloaded (529)")
		default:
			return fmt.Errorf("API error %d", apiErr.StatusCode)
		}
	case errors.Is(err, ErrRefused), errors.Is(err, ErrTruncated), errors.Is(err, ErrInvalidAnswer):
		return err
	default:
		return fmt.Errorf("network error: %v", err)
	}
}
