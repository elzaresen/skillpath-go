package cli

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/store"
)

func (a *app) pathCmd() *cobra.Command {
	var details bool
	cmd := &cobra.Command{
		Use:   "path",
		Short: "Show your learning path (creating it on first run)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			p, err := a.currentProfile(ctx)
			if err != nil {
				return err
			}
			steps, err := a.store.Steps(ctx, p.ID)
			if err != nil {
				return err
			}
			if len(steps) == 0 {
				if steps, _, err = a.rebuild(ctx, p, nil, false); err != nil {
					return err
				}
			}
			a.printPath(p, steps, details)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&details, "details", "d", false, "show guidance for every step, not just the next one")
	return cmd
}

func (a *app) replanCmd() *cobra.Command {
	var refresh bool
	cmd := &cobra.Command{
		Use:   "replan",
		Short: "Rebuild the open part of your path after your goal, skills or gap changed",
		Long: `Recomputes the gap and the open steps of your path. Completed steps are
always kept; steps you no longer need are removed and new ones added. The
command prints exactly what changed.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			p, err := a.currentProfile(ctx)
			if err != nil {
				return err
			}
			current, err := a.store.Steps(ctx, p.ID)
			if err != nil {
				return err
			}
			steps, diff, err := a.rebuild(ctx, p, current, refresh)
			if err != nil {
				return err
			}
			overrides, err := a.store.Overrides(ctx, p.ID)
			if err != nil {
				return err
			}
			targets, err := a.store.Targets(ctx, p.ID)
			if err != nil {
				return err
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
			a.printDiff(diff, why)
			fmt.Fprintln(a.out)
			a.printPath(p, steps, false)
			return nil
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "also re-run the gap analysis for an unchanged goal")
	return cmd
}

// rebuild generates fresh steps for the current gap and merges them with the
// existing path, keeping completed steps.
func (a *app) rebuild(ctx context.Context, p planner.Profile, current []planner.Step, refresh bool) ([]planner.Step, planner.Diff, error) {
	gaps, err := a.gaps(ctx, p, refresh)
	if err != nil {
		return nil, planner.Diff{}, err
	}
	var fresh []planner.Step
	if len(gaps) > 0 {
		req, err := a.request(ctx, p)
		if err != nil {
			return nil, planner.Diff{}, err
		}
		res, err := a.advisor.Steps(ctx, req, gaps)
		if err != nil {
			return nil, planner.Diff{}, err
		}
		reportSource(a, res)
		fresh = res.Value
	}
	steps, diff := planner.Replan(current, fresh)
	if err := a.store.SavePath(ctx, p.ID, steps); err != nil {
		return nil, diff, err
	}
	// Reload so new steps carry their database IDs.
	steps, err = a.store.Steps(ctx, p.ID)
	return steps, diff, err
}

func (a *app) doneCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "done STEP",
		Short: "Mark a step of your path as done and see what's next",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			n, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("STEP must be a step number from `skillpath path`")
			}
			p, err := a.currentProfile(ctx)
			if err != nil {
				return err
			}
			st, err := a.store.CompleteStep(ctx, p.ID, n, a.now())
			switch {
			case errors.Is(err, store.ErrNotFound):
				return fmt.Errorf("there is no step %d; see `skillpath path`", n)
			case errors.Is(err, store.ErrExists):
				return fmt.Errorf("step %d is already done", n)
			case err != nil:
				return err
			}
			fmt.Fprintf(a.out, "✓ Step %d done: %s\n", n, st.Title)
			fmt.Fprintf(a.out, "  %s is now %s.\n\n", a.graph.Name(st.SkillID), levelBar(st.TargetLevel))

			steps, err := a.store.Steps(ctx, p.ID)
			if err != nil {
				return err
			}
			a.printNext(steps)
			return nil
		},
	}
}

func (a *app) nextCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "next",
		Short: "Show the next step of your path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := a.currentProfile(cmd.Context())
			if err != nil {
				return err
			}
			steps, err := a.store.Steps(cmd.Context(), p.ID)
			if err != nil {
				return err
			}
			if len(steps) == 0 {
				return errors.New("no path yet: run `skillpath path`")
			}
			a.printNext(steps)
			return nil
		},
	}
}

func (a *app) printNext(steps []planner.Step) {
	next, ok := planner.NextStep(steps)
	if !ok {
		fmt.Fprintln(a.out, "🎉 Path complete. Set a new goal with `skillpath goal set`.")
		return
	}
	done, total, doneHours, totalHours := progress(steps)
	fmt.Fprintf(a.out, "Next → %d. %s (~%dh)\n", next.Position, next.Title, next.Hours)
	fmt.Fprintf(a.out, "  %s\n\n", next.Detail)
	fmt.Fprintf(a.out, "Progress: %d/%d steps, %d/%d hours\n", done, total, doneHours, totalHours)
}

func (a *app) printPath(p planner.Profile, steps []planner.Step, details bool) {
	fmt.Fprintf(a.out, "Learning path for %s → %s\n\n", p.Name, goalString(p.Goal))
	if len(steps) == 0 {
		fmt.Fprintln(a.out, "Nothing to learn. Your profile already covers this goal.")
		return
	}
	next, hasNext := planner.NextStep(steps)
	for _, s := range steps {
		mark, note := "○", ""
		switch {
		case s.Status == planner.StepDone:
			mark, note = "✓", "  done "+s.DoneAt.Local().Format("Jan 2")
		case hasNext && s.ID == next.ID:
			mark, note = "→", "  ← next"
		}
		fmt.Fprintf(a.out, " %s %2d. %s (~%dh)%s\n", mark, s.Position, s.Title, s.Hours, note)
		if details || (hasNext && s.ID == next.ID) {
			fmt.Fprintf(a.out, "        %s\n", s.Detail)
		}
	}
	done, total, doneHours, totalHours := progress(steps)
	fmt.Fprintf(a.out, "\nProgress: %d/%d steps, %d/%d hours\n", done, total, doneHours, totalHours)
}

// printDiff shows what replanning changed. removedWhy explains, per skill, why
// an open step was dropped; skills not in it are no longer needed by the goal.
func (a *app) printDiff(d planner.Diff, removedWhy map[int]string) {
	if !d.Changed() {
		fmt.Fprintln(a.out, "Path is up to date: nothing added or removed.")
		return
	}
	completed := map[int]bool{}
	for _, s := range d.Done {
		completed[s.SkillID] = true
	}
	fmt.Fprintln(a.out, "Path changed:")
	for _, s := range d.Added {
		verb := "added  "
		if completed[s.SkillID] {
			verb = "raised " // a completed step already covered a lower level
		}
		fmt.Fprintf(a.out, "  + %s %s (to %s)\n", verb, a.graph.Name(s.SkillID), planner.LevelName(s.TargetLevel))
	}
	for _, s := range d.Removed {
		why, ok := removedWhy[s.SkillID]
		if !ok {
			why = "the goal doesn't need it"
		}
		fmt.Fprintf(a.out, "  - removed %s (%s)\n", a.graph.Name(s.SkillID), why)
	}
	fmt.Fprintf(a.out, "  = kept    %d open step(s)\n", len(d.Kept))
	fmt.Fprintf(a.out, "  ✓ kept    %d completed step(s)\n", len(d.Done))
}

func progress(steps []planner.Step) (done, total, doneHours, totalHours int) {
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
