// Package planner holds the domain model and the deterministic, rule-based
// logic: which skills a goal needs, what the gap is, how to order a learning
// path, and how to merge a new path into one already in progress.
package planner

import "time"

// Levels run from 1 (aware) to 5 (expert).
const (
	MinLevel = 1
	MaxLevel = 5
)

// LevelName gives a short human label for a level.
func LevelName(l int) string {
	switch {
	case l <= 0:
		return "none"
	case l == 1:
		return "aware"
	case l == 2:
		return "basic"
	case l == 3:
		return "working"
	case l == 4:
		return "strong"
	default:
		return "expert"
	}
}

// ClampLevel forces a level into [MinLevel, MaxLevel].
func ClampLevel(l int) int { return min(max(l, MinLevel), MaxLevel) }

// GoalKind is what the user is aiming at.
type GoalKind string

const (
	GoalRole    GoalKind = "role"    // e.g. "backend developer"
	GoalProject GoalKind = "project" // e.g. "build a REST API with auth"
	GoalStack   GoalKind = "stack"   // e.g. "Golang"
)

// Valid reports whether k is a known goal kind.
func (k GoalKind) Valid() bool { return k == GoalRole || k == GoalProject || k == GoalStack }

// Goal is free text plus its kind.
type Goal struct {
	Kind GoalKind
	Text string
}

// IsZero reports whether no goal has been set.
func (g Goal) IsZero() bool { return g.Text == "" }

// Profile is one learner.
type Profile struct {
	ID              int64
	Name            string
	YearsExperience float64
	Goal            Goal
}

// SkillLevel is a skill the learner already has.
type SkillLevel struct {
	SkillID int
	Level   int
	Years   float64
}

// Source says who produced a result: Claude or the offline rules.
type Source string

const (
	SourceClaude Source = "claude"
	SourceRules  Source = "rules"
	SourceManual Source = "manual"
)

// Target is a skill (and level) the goal requires.
type Target struct {
	SkillID int
	Level   int
	Reason  string
	Source  Source
}

// OverrideAction is how the user adjusted the gap analysis by hand.
type OverrideAction string

const (
	OverrideAdd    OverrideAction = "add"
	OverrideRemove OverrideAction = "remove"
)

// Override is a manual addition to, or removal from, the gap.
type Override struct {
	SkillID int
	Action  OverrideAction
	Level   int
}

// Gap is a required skill the learner doesn't have at the required level.
type Gap struct {
	SkillID int
	Have    int
	Need    int
	Reason  string
	Source  Source
}

// StepStatus tracks progress through a path.
type StepStatus string

const (
	StepTodo StepStatus = "todo"
	StepDone StepStatus = "done"
)

// Step is one item of a learning path.
type Step struct {
	ID          int64
	Position    int
	SkillID     int
	FromLevel   int
	TargetLevel int
	Title       string
	Detail      string
	Hours       int
	Status      StepStatus
	Source      Source
	DoneAt      time.Time
}
