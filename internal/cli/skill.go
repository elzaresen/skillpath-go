package cli

import (
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
	"github.com/elzaresen/skillpath-go/internal/store"
)

func (a *app) skillCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "skill", Short: "Manage the skills in your profile, or browse the skill graph"}

	var level int
	var years float64
	add := &cobra.Command{
		Use:     "add NAME",
		Short:   "Add or update a skill you have (level 1 aware … 5 expert)",
		Example: `  skillpath skill add TypeScript --level 4 --years 5`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if level < planner.MinLevel || level > planner.MaxLevel {
				return fmt.Errorf("--level must be between %d and %d", planner.MinLevel, planner.MaxLevel)
			}
			p, err := a.currentProfile(cmd.Context())
			if err != nil {
				return err
			}
			s, err := a.findSkill(args[0])
			if err != nil {
				return err
			}
			if err := a.store.SetSkill(cmd.Context(), p.ID, planner.SkillLevel{SkillID: s.ID, Level: level, Years: years}); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "%s: %s\n", s.Name, levelBar(level))
			return nil
		},
	}
	add.Flags().IntVarP(&level, "level", "l", 3, "level from 1 (aware) to 5 (expert)")
	add.Flags().Float64Var(&years, "years", 0, "years of experience with this skill")

	rm := &cobra.Command{
		Use:   "rm NAME",
		Short: "Remove a skill from your profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.currentProfile(cmd.Context())
			if err != nil {
				return err
			}
			s, err := a.findSkill(args[0])
			if err != nil {
				return err
			}
			if err := a.store.RemoveSkill(cmd.Context(), p.ID, s.ID); errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("%s is not in your profile", s.Name)
			} else if err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Removed %s.\n", s.Name)
			return nil
		},
	}

	graph := &cobra.Command{
		Use:   "graph [FILTER]",
		Short: "Browse the skill graph (optionally filtered by name)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			filter := ""
			if len(args) == 1 {
				filter = strings.ToLower(args[0])
			}
			tw := tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "SKILL\tPARENTS")
			for _, s := range a.graph.All() {
				if filter != "" && !strings.Contains(strings.ToLower(s.Name), filter) {
					continue
				}
				var chain []string
				for _, anc := range a.graph.Ancestors(s.ID) {
					chain = append(chain, anc.Name)
				}
				fmt.Fprintf(tw, "%s\t%s\n", s.Name, strings.Join(chain, " → "))
			}
			return tw.Flush()
		},
	}

	cmd.AddCommand(add, rm, graph)
	return cmd
}

// findSkill resolves a name and suggests close matches when it's unknown.
func (a *app) findSkill(name string) (skillgraph.Skill, error) {
	s, err := a.graph.Find(name)
	if !errors.Is(err, skillgraph.ErrNotFound) {
		return s, err
	}
	var hints []string
	for _, cand := range a.graph.All() {
		if strings.Contains(strings.ToLower(cand.Name), strings.ToLower(name)) {
			hints = append(hints, cand.Name)
		}
	}
	if len(hints) > 0 {
		return s, fmt.Errorf("unknown skill %q; did you mean: %s", name, strings.Join(hints, ", "))
	}
	return s, fmt.Errorf("unknown skill %q; see `skillpath skill graph`", name)
}
