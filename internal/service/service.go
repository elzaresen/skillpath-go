// Package service holds the use cases shared by the command line and the
// terminal UI: resolving the profile, running the gap analysis, building and
// replanning the path, and completing steps. It returns data and notices
// instead of printing, so each front end decides how to show them.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/elzaresen/skillpath-go/internal/advisor"
	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
	"github.com/elzaresen/skillpath-go/internal/store"
)

// Errors a front end can explain to the user.
var (
	ErrNoProfile = errors.New("no profile yet: run `skillpath profile create <name>`")
	ErrNoGoal    = errors.New("no goal yet: run `skillpath goal set \"<role, project or stack>\"`")
)

// Service wires the store, skill graph and advisor together.
type Service struct {
	Graph   *skillgraph.Graph
	Store   *store.Store
	Advisor *advisor.Resilient
	Now     func() time.Time
}

// Notice records who answered one advisor call, and why the fallback was
// used if it was.
type Notice struct {
	What     string // "gap analysis" or "learning path"
	Source   planner.Source
	Fallback error
}

func noticeOf[T any](what string, r advisor.Result[T]) Notice {
	return Notice{What: what, Source: r.Source, Fallback: r.FallbackReason}
}

// Profile returns the named profile, or the active one if name is empty.
func (s *Service) Profile(ctx context.Context, name string) (planner.Profile, error) {
	if name == "" {
		var err error
		if name, err = s.Store.ActiveProfile(ctx); errors.Is(err, store.ErrNotFound) {
			return planner.Profile{}, ErrNoProfile
		} else if err != nil {
			return planner.Profile{}, err
		}
	}
	return s.Store.Profile(ctx, name)
}

// SetGoal saves a new goal and discards the old analysis. It reports whether
// a path already exists, which then needs a replan.
func (s *Service) SetGoal(ctx context.Context, p *planner.Profile, goal planner.Goal) (hasPath bool, err error) {
	if !goal.Kind.Valid() {
		return false, fmt.Errorf("goal kind must be role, project or stack")
	}
	p.Goal = goal
	if err := s.Store.UpdateProfile(ctx, *p); err != nil {
		return false, err
	}
	if err := s.Store.ReplaceTargets(ctx, p.ID, nil); err != nil {
		return false, err
	}
	steps, err := s.Store.Steps(ctx, p.ID)
	return len(steps) > 0, err
}

// GoalKindFor guesses the kind of a goal: a bare skill name is a stack.
func (s *Service) GoalKindFor(text string) planner.GoalKind {
	if _, err := s.Graph.Find(text); err == nil {
		return planner.GoalStack
	}
	return planner.GoalRole
}

func (s *Service) request(ctx context.Context, p planner.Profile) (advisor.Request, error) {
	skills, err := s.Store.Skills(ctx, p.ID)
	return advisor.Request{Profile: p, Skills: skills}, err
}

// Targets returns the saved analysis, or asks the advisor and saves the answer.
func (s *Service) Targets(ctx context.Context, p planner.Profile, refresh bool) ([]planner.Target, []Notice, error) {
	if p.Goal.IsZero() {
		return nil, nil, ErrNoGoal
	}
	if !refresh {
		saved, err := s.Store.Targets(ctx, p.ID)
		if err != nil || len(saved) > 0 {
			return saved, nil, err
		}
	}
	req, err := s.request(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.Advisor.Targets(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	notices := []Notice{noticeOf("gap analysis", res)}
	return res.Value, notices, s.Store.ReplaceTargets(ctx, p.ID, res.Value)
}

// Gaps computes the current gap from targets, skills and manual overrides.
func (s *Service) Gaps(ctx context.Context, p planner.Profile, refresh bool) ([]planner.Gap, []Notice, error) {
	targets, notices, err := s.Targets(ctx, p, refresh)
	if err != nil {
		return nil, notices, err
	}
	have, err := s.Store.Skills(ctx, p.ID)
	if err != nil {
		return nil, notices, err
	}
	overrides, err := s.Store.Overrides(ctx, p.ID)
	if err != nil {
		return nil, notices, err
	}
	return planner.ComputeGaps(s.Graph, targets, have, overrides), notices, nil
}

// SavedGaps computes the gap from the saved analysis only, never calling the
// advisor. analysed is false when there is no saved analysis yet.
func (s *Service) SavedGaps(ctx context.Context, p planner.Profile) (gaps []planner.Gap, analysed bool, err error) {
	targets, err := s.Store.Targets(ctx, p.ID)
	if err != nil || len(targets) == 0 {
		return nil, false, err
	}
	have, err := s.Store.Skills(ctx, p.ID)
	if err != nil {
		return nil, true, err
	}
	overrides, err := s.Store.Overrides(ctx, p.ID)
	if err != nil {
		return nil, true, err
	}
	return planner.ComputeGaps(s.Graph, targets, have, overrides), true, nil
}

// Replanned is the outcome of building or rebuilding a path.
type Replanned struct {
	Steps []planner.Step
	Diff  planner.Diff
	// RemovedWhy explains, per skill, why an open step was dropped. Skills
	// missing from it are simply no longer needed by the goal.
	RemovedWhy map[int]string
}

// Rebuild generates fresh steps for the current gap and merges them into the
// existing path, keeping completed steps.
func (s *Service) Rebuild(ctx context.Context, p planner.Profile, refresh bool) (Replanned, []Notice, error) {
	current, err := s.Store.Steps(ctx, p.ID)
	if err != nil {
		return Replanned{}, nil, err
	}
	gaps, notices, err := s.Gaps(ctx, p, refresh)
	if err != nil {
		return Replanned{}, notices, err
	}
	var fresh []planner.Step
	if len(gaps) > 0 {
		req, err := s.request(ctx, p)
		if err != nil {
			return Replanned{}, notices, err
		}
		res, err := s.Advisor.Steps(ctx, req, gaps)
		if err != nil {
			return Replanned{}, notices, err
		}
		notices = append(notices, noticeOf("learning path", res))
		fresh = res.Value
	}
	steps, diff := planner.Replan(current, fresh)
	if err := s.Store.SavePath(ctx, p.ID, steps); err != nil {
		return Replanned{}, notices, err
	}
	// Reload so new steps carry their database IDs.
	if steps, err = s.Store.Steps(ctx, p.ID); err != nil {
		return Replanned{}, notices, err
	}
	why, err := s.removalReasons(ctx, p)
	return Replanned{Steps: steps, Diff: diff, RemovedWhy: why}, notices, err
}

func (s *Service) removalReasons(ctx context.Context, p planner.Profile) (map[int]string, error) {
	targets, err := s.Store.Targets(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	overrides, err := s.Store.Overrides(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	why := map[int]string{}
	for _, t := range targets {
		why[t.SkillID] = "you already have the level the goal needs"
	}
	for _, o := range overrides {
		if o.Action == planner.OverrideRemove {
			why[o.SkillID] = "you removed it from the gap"
		}
	}
	return why, nil
}

// Path returns the saved path, building it first if there is none.
func (s *Service) Path(ctx context.Context, p planner.Profile) ([]planner.Step, []Notice, error) {
	steps, err := s.Store.Steps(ctx, p.ID)
	if err != nil || len(steps) > 0 {
		return steps, nil, err
	}
	res, notices, err := s.Rebuild(ctx, p, false)
	return res.Steps, notices, err
}

// Complete marks the step at position done and raises the skill level.
func (s *Service) Complete(ctx context.Context, p planner.Profile, position int) (planner.Step, error) {
	st, err := s.Store.CompleteStep(ctx, p.ID, position, s.Now())
	switch {
	case errors.Is(err, store.ErrNotFound):
		return st, fmt.Errorf("there is no step %d", position)
	case errors.Is(err, store.ErrExists):
		return st, fmt.Errorf("step %d is already done", position)
	}
	return st, err
}

// Progress sums completed and total steps and hours.
func Progress(steps []planner.Step) (done, total, doneHours, totalHours int) {
	for _, s := range steps {
		total++
		totalHours += s.Hours
		if s.Status == planner.StepDone {
			done++
			doneHours += s.Hours
		}
	}
	return
}
