package cli

import (
	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/tui"
)

func (a *app) tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tui",
		Short: "Open the interactive terminal UI",
		Long: `Opens a full-screen UI with three screens: your profile, the gap analysis
and the learning path. It uses the same database, profile and Claude settings
as the other commands.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Progress goes to the UI's spinner, not to stderr.
			a.advisor.OnAttempt = nil
			return tui.Run(cmd.Context(), a.svc, a.profile)
		},
	}
}
