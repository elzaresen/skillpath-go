package planner

import "slices"

// Diff describes how a learning path changed after replanning.
type Diff struct {
	Kept    []Step // still-open steps that remain in the new path
	Added   []Step // new steps
	Removed []Step // open steps no longer needed (goal or skills changed)
	Done    []Step // completed steps, always preserved
}

// Changed reports whether replanning altered the open steps.
func (d Diff) Changed() bool { return len(d.Added) > 0 || len(d.Removed) > 0 }

// Replan merges a freshly generated path into the current one. Completed
// steps are never lost and come first; open steps are replaced by the fresh
// ones, keeping the fresh order. It returns the whole renumbered path and the
// diff.
func Replan(current, fresh []Step) ([]Step, Diff) {
	var d Diff
	oldOpen := map[int]Step{}
	for _, s := range current {
		if s.Status == StepDone {
			d.Done = append(d.Done, s)
			continue
		}
		oldOpen[s.SkillID] = s
	}

	next := make([]Step, 0, len(fresh))
	freshSkills := map[int]bool{}
	for _, s := range fresh {
		freshSkills[s.SkillID] = true
		s.Status = StepTodo
		next = append(next, s)
		if _, ok := oldOpen[s.SkillID]; ok {
			d.Kept = append(d.Kept, s)
		} else {
			d.Added = append(d.Added, s)
		}
	}
	for _, s := range current {
		if s.Status != StepDone && !freshSkills[s.SkillID] {
			d.Removed = append(d.Removed, s)
		}
	}

	path := append(slices.Clone(d.Done), next...)
	for i := range path {
		path[i].Position = i + 1
	}
	return path, d
}

// NextStep returns the first open step, if any.
func NextStep(steps []Step) (Step, bool) {
	i := slices.IndexFunc(steps, func(s Step) bool { return s.Status == StepTodo })
	if i < 0 {
		return Step{}, false
	}
	return steps[i], true
}
