package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/service"
)

// Messages carry the results of work done off the UI goroutine. Every call
// that may reach Claude runs inside a tea.Cmd, so the spinner keeps turning.

type loadedMsg struct {
	profile  planner.Profile
	skills   []planner.SkillLevel
	gaps     []planner.Gap
	analysed bool
	steps    []planner.Step
	err      error
}

type analysedMsg struct {
	gaps    []planner.Gap
	notices []service.Notice
	err     error
}

type replannedMsg struct {
	res     service.Replanned
	notices []service.Notice
	err     error
}

type doneMsg struct {
	step planner.Step
	err  error
}

// savedMsg reports a quick write (skill, goal, override) and triggers a reload.
type savedMsg struct {
	status string
	err    error
}

// load reads everything the screens show without calling the advisor.
func load(ctx context.Context, svc *service.Service, profile string) tea.Cmd {
	return func() tea.Msg {
		p, err := svc.Profile(ctx, profile)
		if err != nil {
			return loadedMsg{err: err}
		}
		msg := loadedMsg{profile: p}
		if msg.skills, err = svc.Store.Skills(ctx, p.ID); err != nil {
			return loadedMsg{err: err}
		}
		if msg.gaps, msg.analysed, err = svc.SavedGaps(ctx, p); err != nil {
			return loadedMsg{err: err}
		}
		if msg.steps, err = svc.Store.Steps(ctx, p.ID); err != nil {
			return loadedMsg{err: err}
		}
		return msg
	}
}

func analyse(ctx context.Context, svc *service.Service, p planner.Profile) tea.Cmd {
	return func() tea.Msg {
		gaps, notices, err := svc.Gaps(ctx, p, true)
		return analysedMsg{gaps: gaps, notices: notices, err: err}
	}
}

func replan(ctx context.Context, svc *service.Service, p planner.Profile) tea.Cmd {
	return func() tea.Msg {
		res, notices, err := svc.Rebuild(ctx, p, false)
		return replannedMsg{res: res, notices: notices, err: err}
	}
}

func complete(ctx context.Context, svc *service.Service, p planner.Profile, position int) tea.Cmd {
	return func() tea.Msg {
		st, err := svc.Complete(ctx, p, position)
		return doneMsg{step: st, err: err}
	}
}

// save runs a quick write and reports a status line.
func save(status string, fn func() error) tea.Cmd {
	return func() tea.Msg { return savedMsg{status: status, err: fn()} }
}

// isNoProfile reports whether the store has no profile to show yet.
func isNoProfile(err error) bool { return errors.Is(err, service.ErrNoProfile) }
