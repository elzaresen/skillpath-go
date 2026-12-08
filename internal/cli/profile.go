package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/planner"
)

func (a *app) profileCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "profile",
		Short: "Create, list, switch and show learner profiles",
		RunE:  a.showProfile,
	}

	var years float64
	create := &cobra.Command{
		Use:   "create NAME",
		Short: "Create a profile and make it active",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.store.CreateProfile(cmd.Context(), args[0], years)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Created profile %q (%.1f years of experience). It is now active.\n", p.Name, p.YearsExperience)
			return nil
		},
	}
	create.Flags().Float64Var(&years, "years", 0, "years of professional experience")

	list := &cobra.Command{
		Use:   "list",
		Short: "List profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ps, err := a.store.Profiles(cmd.Context())
			if err != nil {
				return err
			}
			active, _ := a.store.ActiveProfile(cmd.Context())
			for _, p := range ps {
				mark := " "
				if p.Name == active {
					mark = "*"
				}
				fmt.Fprintf(a.out, "%s %s\t%s\n", mark, p.Name, goalString(p.Goal))
			}
			return nil
		},
	}

	use := &cobra.Command{
		Use:   "use NAME",
		Short: "Switch the active profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.store.UseProfile(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Active profile: %s\n", args[0])
			return nil
		},
	}

	show := &cobra.Command{Use: "show", Short: "Show the active profile", Args: cobra.NoArgs, RunE: a.showProfile}

	cmd.AddCommand(create, list, use, show)
	return cmd
}

func (a *app) showProfile(cmd *cobra.Command, _ []string) error {
	ctx := cmd.Context()
	p, err := a.currentProfile(ctx)
	if err != nil {
		return err
	}
	skills, err := a.store.Skills(ctx, p.ID)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Profile:    %s\n", p.Name)
	fmt.Fprintf(a.out, "Experience: %.1f years\n", p.YearsExperience)
	fmt.Fprintf(a.out, "Goal:       %s\n\n", goalString(p.Goal))
	if len(skills) == 0 {
		fmt.Fprintln(a.out, "No skills yet. Add one with `skillpath skill add <name> --level 1-5`.")
		return nil
	}
	tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SKILL\tLEVEL\tYEARS")
	for _, s := range skills {
		fmt.Fprintf(tw, "%s\t%s\t%.1f\n", a.graph.Name(s.SkillID), levelBar(s.Level), s.Years)
	}
	return tw.Flush()
}

func goalString(g planner.Goal) string {
	if g.IsZero() {
		return "(not set)"
	}
	return fmt.Sprintf("%s [%s]", g.Text, g.Kind)
}

// levelBar renders a level as e.g. "●●●○○ working".
func levelBar(l int) string {
	l = min(max(l, 0), planner.MaxLevel)
	return strings.Repeat("●", l) + strings.Repeat("○", planner.MaxLevel-l) + " " + planner.LevelName(l)
}
