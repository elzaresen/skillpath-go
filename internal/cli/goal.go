package cli

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/planner"
)

func (a *app) goalCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "goal", Short: "Set or show your goal: a role, a project or a new stack"}

	var kind string
	set := &cobra.Command{
		Use:   "set GOAL",
		Short: "Set your goal",
		Example: `  skillpath goal set "backend developer in Go"
  skillpath goal set "build a REST API with auth and Postgres" --kind project
  skillpath goal set Kubernetes --kind stack`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p, err := a.currentProfile(ctx)
			if err != nil {
				return err
			}
			text := strings.Join(args, " ")
			k := planner.GoalKind(kind)
			if kind == "" {
				k = planner.GoalRole
				if _, err := a.graph.Find(text); err == nil {
					k = planner.GoalStack
				}
			}
			if !k.Valid() {
				return fmt.Errorf("--kind must be role, project or stack")
			}
			p.Goal = planner.Goal{Kind: k, Text: text}
			if err := a.store.UpdateProfile(ctx, p); err != nil {
				return err
			}
			// The old analysis no longer applies; the next gap/replan recomputes it.
			if err := a.store.ReplaceTargets(ctx, p.ID, nil); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Goal set: %s\n", goalString(p.Goal))
			if steps, err := a.store.Steps(ctx, p.ID); err == nil && len(steps) > 0 {
				fmt.Fprintln(a.out, "You already have a path. Run `skillpath replan` to update it; completed steps are kept.")
			} else {
				fmt.Fprintln(a.out, "Next: `skillpath gap` to see what's missing.")
			}
			return nil
		},
	}
	set.Flags().StringVarP(&kind, "kind", "k", "", "role, project or stack (default: stack if GOAL is a skill name, else role)")

	show := &cobra.Command{
		Use:   "show",
		Short: "Show your goal",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := a.currentProfile(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintln(a.out, goalString(p.Goal))
			return nil
		},
	}
	cmd.AddCommand(set, show)
	return cmd
}

func (a *app) gapCmd() *cobra.Command {
	var refresh bool
	cmd := &cobra.Command{
		Use:   "gap",
		Short: "List the skills missing for your goal",
		Long: `Lists the skills your goal needs that you don't have at the required level.
The first run asks Claude (or the offline rules); the result is saved, and
'gap add' / 'gap rm' adjust it by hand.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := a.currentProfile(cmd.Context())
			if err != nil {
				return err
			}
			gaps, err := a.gaps(cmd.Context(), p, refresh)
			if err != nil {
				return err
			}
			return a.printGaps(p, gaps)
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "ask again instead of using the saved analysis")

	var level int
	add := &cobra.Command{
		Use:   "add NAME",
		Short: "Add a skill to the gap by hand",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.override(cmd.Context(), args[0], planner.OverrideAdd, level)
		},
	}
	add.Flags().IntVarP(&level, "level", "l", 3, "required level, 1-5")

	rm := &cobra.Command{
		Use:   "rm NAME",
		Short: "Remove a skill from the gap (you don't want to learn it)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.override(cmd.Context(), args[0], planner.OverrideRemove, 0)
		},
	}

	reset := &cobra.Command{
		Use:   "reset NAME",
		Short: "Undo a manual add/rm for a skill",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			p, err := a.currentProfile(ctx)
			if err != nil {
				return err
			}
			s, err := a.findSkill(args[0])
			if err != nil {
				return err
			}
			if err := a.store.ClearOverride(ctx, p.ID, s.ID); err != nil {
				return err
			}
			gaps, err := a.gaps(ctx, p, false)
			if err != nil {
				return err
			}
			return a.printGaps(p, gaps)
		},
	}
	cmd.AddCommand(add, rm, reset)
	return cmd
}

func (a *app) override(ctx context.Context, name string, action planner.OverrideAction, level int) error {
	if action == planner.OverrideAdd && (level < planner.MinLevel || level > planner.MaxLevel) {
		return fmt.Errorf("--level must be between %d and %d", planner.MinLevel, planner.MaxLevel)
	}
	p, err := a.currentProfile(ctx)
	if err != nil {
		return err
	}
	s, err := a.findSkill(name)
	if err != nil {
		return err
	}
	if err := a.store.SetOverride(ctx, p.ID, planner.Override{SkillID: s.ID, Action: action, Level: level}); err != nil {
		return err
	}
	verb := "Added"
	if action == planner.OverrideRemove {
		verb = "Removed"
	}
	fmt.Fprintf(a.out, "%s %s.\n\n", verb, s.Name)
	gaps, err := a.gaps(ctx, p, false)
	if err != nil {
		return err
	}
	if err := a.printGaps(p, gaps); err != nil {
		return err
	}
	if steps, err := a.store.Steps(ctx, p.ID); err == nil && len(steps) > 0 {
		fmt.Fprintln(a.out, "\nRun `skillpath replan` to apply this to your path.")
	}
	return nil
}

// targets returns the saved analysis, or computes and saves a new one.
func (a *app) targets(ctx context.Context, p planner.Profile, refresh bool) ([]planner.Target, error) {
	if p.Goal.IsZero() {
		return nil, fmt.Errorf("no goal yet: run `skillpath goal set \"<role, project or stack>\"`")
	}
	if !refresh {
		saved, err := a.store.Targets(ctx, p.ID)
		if err != nil || len(saved) > 0 {
			return saved, err
		}
	}
	req, err := a.request(ctx, p)
	if err != nil {
		return nil, err
	}
	res, err := a.advisor.Targets(ctx, req)
	if err != nil {
		return nil, err
	}
	reportSource(a, res)
	return res.Value, a.store.ReplaceTargets(ctx, p.ID, res.Value)
}

// gaps computes the current gap from saved targets, skills and overrides.
func (a *app) gaps(ctx context.Context, p planner.Profile, refresh bool) ([]planner.Gap, error) {
	targets, err := a.targets(ctx, p, refresh)
	if err != nil {
		return nil, err
	}
	have, err := a.store.Skills(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	overrides, err := a.store.Overrides(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return planner.ComputeGaps(a.graph, targets, have, overrides), nil
}

func (a *app) printGaps(p planner.Profile, gaps []planner.Gap) error {
	fmt.Fprintf(a.out, "Missing for %s:\n\n", goalString(p.Goal))
	if len(gaps) == 0 {
		fmt.Fprintln(a.out, "Nothing. Your profile already covers this goal.")
		return nil
	}
	tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SKILL\tYOU\tNEEDED\tWHY")
	for _, g := range gaps {
		why := g.Reason
		if g.Source == planner.SourceManual {
			why = "added by you"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", a.graph.Name(g.SkillID), planner.LevelName(g.Have), planner.LevelName(g.Need), why)
	}
	return tw.Flush()
}
