package planner

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

// ErrUnknownGoal is returned when the offline rules can't map a goal to skills.
var ErrUnknownGoal = errors.New("goal not recognised by the offline rules")

type requirement struct {
	name  string
	level int
}

// roleTemplates maps keywords in a goal to the skills that role typically
// needs. They are deliberately small: Claude produces richer results, and the
// templates only have to be a sensible offline fallback.
var roleTemplates = []struct {
	keywords []string
	label    string
	needs    []requirement
}{
	{[]string{"backend", "back-end", "server", "api"}, "backend", []requirement{
		{"REST API", 3}, {"SQL", 3}, {"PostgreSQL", 3}, {"Docker", 3}, {"Git", 3}, {"Linux", 2}, {"Microservices", 2}, {"Redis", 2},
	}},
	{[]string{"frontend", "front-end", "ui", "web app"}, "frontend", []requirement{
		{"JavaScript", 4}, {"TypeScript", 3}, {"React.js", 3}, {"HTML", 3}, {"CSS", 3}, {"Git", 3}, {"Jest", 2},
	}},
	{[]string{"fullstack", "full-stack", "full stack"}, "full-stack", []requirement{
		{"TypeScript", 3}, {"React.js", 3}, {"Node.js", 3}, {"REST API", 3}, {"SQL", 3}, {"PostgreSQL", 2}, {"Docker", 2}, {"Git", 3},
	}},
	{[]string{"devops", "sre", "platform", "infrastructure", "cloud"}, "DevOps", []requirement{
		{"DevOps", 3}, {"Docker", 4}, {"Kubernetes", 3}, {"Terraform", 3}, {"Linux", 3}, {"Bash", 3}, {"GitHub Actions", 3}, {"AWS", 3}, {"Grafana", 2},
	}},
	{[]string{"data engineer", "data", "etl", "analytics"}, "data", []requirement{
		{"Python", 3}, {"SQL", 4}, {"Pandas", 3}, {"Data Engineering", 3}, {"Data Analytics", 2}, {"Docker", 2},
	}},
	{[]string{"mobile", "ios", "android", "app developer"}, "mobile", []requirement{
		{"Mobile", 3}, {"React Native", 3}, {"Firebase", 2}, {"REST API", 2}, {"Git", 3},
	}},
	{[]string{"ai", "llm", "machine learning", "ml", "genai"}, "AI", []requirement{
		{"Python", 3}, {"AI Engineering", 3}, {"Prompt Engineering", 3}, {"RAG", 2}, {"LangChain", 2}, {"OpenAI API", 2}, {"REST API", 2},
	}},
	{[]string{"qa", "test", "testing", "quality"}, "QA", []requirement{
		{"QA", 3}, {"Automation Testing", 3}, {"Playwright", 3}, {"Postman", 2}, {"Git", 2},
	}},
}

// RuleTargets maps a goal to required skills without any LLM: role keywords
// select a template, and any skill named in the goal is required at level 4
// with its parent skills at level 3.
func RuleTargets(g *skillgraph.Graph, goal Goal) ([]Target, error) {
	byID := map[int]Target{}
	put := func(t Target) {
		if cur, ok := byID[t.SkillID]; !ok || t.Level > cur.Level {
			byID[t.SkillID] = t
		}
	}

	text := strings.ToLower(goal.Text)
	if goal.Kind != GoalStack {
		for _, tpl := range roleTemplates {
			if !slices.ContainsFunc(tpl.keywords, func(k string) bool { return hasWord(text, k) }) {
				continue
			}
			for _, r := range tpl.needs {
				s, err := g.Find(r.name)
				if err != nil {
					return nil, fmt.Errorf("role template %s: %w", tpl.label, err)
				}
				put(Target{SkillID: s.ID, Level: r.level, Reason: "typical for a " + tpl.label + " role", Source: SourceRules})
			}
		}
	}

	for _, s := range g.Mentioned(goal.Text) {
		put(Target{SkillID: s.ID, Level: 4, Reason: "named in your goal", Source: SourceRules})
		for _, a := range g.Ancestors(s.ID) {
			put(Target{SkillID: a.ID, Level: 3, Reason: "foundation for " + s.Name, Source: SourceRules})
		}
	}
	if goal.Kind == GoalStack || goal.Kind == GoalProject {
		// Any new stack or project needs version control.
		if git, err := g.Find("Git"); err == nil {
			put(Target{SkillID: git.ID, Level: 3, Reason: "needed for any stack or project", Source: SourceRules})
		}
	}

	if len(byID) == 0 {
		return nil, fmt.Errorf("%q: %w; name a skill (e.g. \"Golang\") or a role (backend, frontend, devops, data, mobile, AI, QA)", goal.Text, ErrUnknownGoal)
	}
	out := make([]Target, 0, len(byID))
	for _, t := range byID {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Target) int { return strings.Compare(g.Name(a.SkillID), g.Name(b.SkillID)) })
	return out, nil
}

func hasWord(text, word string) bool {
	padded := " " + text + " "
	for _, sep := range []string{" ", ",", ".", "/", "(", ")"} {
		padded = strings.ReplaceAll(padded, sep, " ")
	}
	return strings.Contains(padded, " "+word+" ")
}

// ComputeGaps compares required targets with the learner's skills and applies
// manual overrides: "remove" drops a skill from the gap, "add" forces one in.
func ComputeGaps(g *skillgraph.Graph, targets []Target, have []SkillLevel, overrides []Override) []Gap {
	levels := make(map[int]int, len(have))
	for _, s := range have {
		levels[s.SkillID] = s.Level
	}
	need := make(map[int]Target, len(targets))
	for _, t := range targets {
		need[t.SkillID] = t
	}
	for _, o := range overrides {
		switch o.Action {
		case OverrideRemove:
			delete(need, o.SkillID)
		case OverrideAdd:
			need[o.SkillID] = Target{SkillID: o.SkillID, Level: o.Level, Reason: "added by you", Source: SourceManual}
		}
	}

	var gaps []Gap
	for id, t := range need {
		if levels[id] >= t.Level {
			continue
		}
		gaps = append(gaps, Gap{SkillID: id, Have: levels[id], Need: t.Level, Reason: t.Reason, Source: t.Source})
	}
	SortGaps(g, gaps)
	return gaps
}

// SortGaps orders gaps by importance (higher required level first, then
// smaller gaps as quick wins, then name), and then pulls each skill's parent
// skills in front of it, so foundations always come before what builds on them.
func SortGaps(g *skillgraph.Graph, gaps []Gap) {
	slices.SortStableFunc(gaps, func(a, b Gap) int {
		if d := b.Need - a.Need; d != 0 {
			return d
		}
		if d := (a.Need - a.Have) - (b.Need - b.Have); d != 0 {
			return d
		}
		return strings.Compare(g.Name(a.SkillID), g.Name(b.SkillID))
	})

	index := make(map[int]Gap, len(gaps))
	for _, gap := range gaps {
		index[gap.SkillID] = gap
	}
	ordered := make([]Gap, 0, len(gaps))
	placed := make(map[int]bool, len(gaps))
	var place func(Gap)
	place = func(gap Gap) {
		if placed[gap.SkillID] {
			return
		}
		placed[gap.SkillID] = true
		// Ancestors are listed nearest-first; place the root first.
		anc := g.Ancestors(gap.SkillID)
		for i := len(anc) - 1; i >= 0; i-- {
			if parent, ok := index[anc[i].ID]; ok {
				place(parent)
			}
		}
		ordered = append(ordered, gap)
	}
	for _, gap := range gaps {
		place(gap)
	}
	copy(gaps, ordered)
}

// HoursPerLevel is the rough offline estimate for one level of progress.
const HoursPerLevel = 8

// RuleSteps turns ordered gaps into a learning path with templated guidance.
func RuleSteps(g *skillgraph.Graph, gaps []Gap) []Step {
	steps := make([]Step, 0, len(gaps))
	for i, gap := range gaps {
		name := g.Name(gap.SkillID)
		detail := fmt.Sprintf("Go from %s (%d) to %s (%d) in %s.", LevelName(gap.Have), gap.Have, LevelName(gap.Need), gap.Need, name)
		if anc := g.Ancestors(gap.SkillID); len(anc) > 0 {
			detail += fmt.Sprintf(" It builds on %s.", anc[0].Name)
		}
		detail += " Read the official docs, then build a small project that uses it."
		steps = append(steps, Step{
			Position:    i + 1,
			SkillID:     gap.SkillID,
			FromLevel:   gap.Have,
			TargetLevel: gap.Need,
			Title:       fmt.Sprintf("Learn %s to %s level", name, LevelName(gap.Need)),
			Detail:      detail,
			Hours:       (gap.Need - gap.Have) * HoursPerLevel,
			Status:      StepTodo,
			Source:      SourceRules,
		})
	}
	return steps
}
