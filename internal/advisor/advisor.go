// Package advisor decides what a goal requires and how to learn it. There are
// two implementations of the same interface — Claude and offline rules — and
// Resilient, which tries Claude first and falls back to the rules on any
// failure, reporting why.
package advisor

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

// Request is what an advisor knows about the learner.
type Request struct {
	Profile planner.Profile
	Skills  []planner.SkillLevel
}

// Advisor produces the skills a goal needs and a learning path for gaps.
type Advisor interface {
	Targets(ctx context.Context, req Request) ([]planner.Target, error)
	Steps(ctx context.Context, req Request, gaps []planner.Gap) ([]planner.Step, error)
}

// ErrDisabled means the LLM was not used on purpose (offline flag, no key).
var ErrDisabled = errors.New("Claude is not enabled")

// Rules is the deterministic offline advisor.
type Rules struct {
	Graph *skillgraph.Graph
}

// Targets implements Advisor.
func (r Rules) Targets(_ context.Context, req Request) ([]planner.Target, error) {
	return planner.RuleTargets(r.Graph, req.Profile.Goal)
}

// Steps implements Advisor.
func (r Rules) Steps(_ context.Context, _ Request, gaps []planner.Gap) ([]planner.Step, error) {
	return planner.RuleSteps(r.Graph, gaps), nil
}

// Result carries a value plus where it came from. When the primary advisor
// failed, FallbackReason explains why the backup was used.
type Result[T any] struct {
	Value          T
	Source         planner.Source
	FallbackReason error
}

// Degraded reports whether the result came from the backup advisor.
func (r Result[T]) Degraded() bool { return r.FallbackReason != nil }

// Resilient calls Primary with a timeout and falls back to Backup on any error.
// A nil Primary means the LLM is disabled; Disabled then says why.
type Resilient struct {
	Primary  Advisor
	Disabled error
	Backup   Advisor
	Timeout  time.Duration
	// OnAttempt, if set, is called before the primary is tried (for progress output).
	OnAttempt func(what string)
}

// Targets asks Primary for required skills, falling back to Backup.
func (r *Resilient) Targets(ctx context.Context, req Request) (Result[[]planner.Target], error) {
	return attempt(ctx, r, "gap analysis",
		func(ctx context.Context, a Advisor) ([]planner.Target, error) { return a.Targets(ctx, req) })
}

// Steps asks Primary for a learning path, falling back to Backup.
func (r *Resilient) Steps(ctx context.Context, req Request, gaps []planner.Gap) (Result[[]planner.Step], error) {
	return attempt(ctx, r, "learning path",
		func(ctx context.Context, a Advisor) ([]planner.Step, error) { return a.Steps(ctx, req, gaps) })
}

func attempt[T any](ctx context.Context, r *Resilient, what string, call func(context.Context, Advisor) (T, error)) (Result[T], error) {
	var reason error
	if r.Primary == nil {
		reason = r.Disabled
		if reason == nil {
			reason = ErrDisabled
		}
	} else {
		if r.OnAttempt != nil {
			r.OnAttempt(what)
		}
		pctx, cancel := context.WithTimeout(ctx, r.Timeout)
		v, err := call(pctx, r.Primary)
		cancel()
		if err == nil {
			return Result[T]{Value: v, Source: planner.SourceClaude}, nil
		}
		if ctx.Err() != nil { // the user pressed Ctrl-C: don't fall back, stop.
			return Result[T]{}, ctx.Err()
		}
		reason = describe(err, r.Timeout)
	}

	v, err := call(ctx, r.Backup)
	if err != nil {
		return Result[T]{}, fmt.Errorf("%s: Claude unavailable (%v) and offline rules failed: %w", what, reason, err)
	}
	return Result[T]{Value: v, Source: planner.SourceRules, FallbackReason: reason}, nil
}
