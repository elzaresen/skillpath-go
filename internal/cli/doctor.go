package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go/internal/advisor"
	"github.com/elzaresen/skillpath-go/internal/config"
)

// doctorCmd shows the settings in effect, so users can see why Claude is or
// isn't being used. It never prints a secret, only its last four characters.
func (a *app) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Show where settings and your API key come from",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			w := a.out
			fmt.Fprintf(w, "Database:    %s\n", a.dbPath)
			if name, err := a.store.ActiveProfile(cmd.Context()); err == nil {
				fmt.Fprintf(w, "Profile:     %s\n", name)
			} else {
				fmt.Fprintln(w, "Profile:     (none yet)")
			}

			fmt.Fprint(w, "Env files:   ")
			if len(a.env.Files) == 0 {
				fmt.Fprintf(w, "none found (looked for %s)\n", envCandidates(a.envFile))
			} else {
				for i, f := range a.env.Files {
					if i > 0 {
						fmt.Fprint(w, "             ")
					}
					abs, _ := filepath.Abs(f.Path)
					perm := "permissions ok"
					if f.TooOpen {
						perm = "⚠ readable by other users, run chmod 600"
					}
					fmt.Fprintf(w, "%s (%s)\n", abs, perm)
				}
			}

			key := os.Getenv("ANTHROPIC_API_KEY")
			switch {
			case a.offline:
				fmt.Fprintln(w, "Claude:      off (--offline)")
			case key == "" && os.Getenv("ANTHROPIC_AUTH_TOKEN") == "":
				fmt.Fprintln(w, "Claude:      off, no ANTHROPIC_API_KEY found. Offline rules will be used.")
				fmt.Fprintln(w, "             Add `ANTHROPIC_API_KEY=...` to ./.env or "+filepath.Join(configDir(), ".env"))
			default:
				src := a.env.SourceOf("ANTHROPIC_API_KEY")
				if key == "" {
					src, key = a.env.SourceOf("ANTHROPIC_AUTH_TOKEN"), os.Getenv("ANTHROPIC_AUTH_TOKEN")
				}
				fmt.Fprintf(w, "Claude:      on, key %s from %s\n", config.Mask(key), src)
				fmt.Fprintf(w, "Model:       %s (timeout %s)\n", advisor.DefaultModel, a.llmTimeout)
			}
			return nil
		},
	}
}

func envCandidates(explicit string) string {
	if explicit != "" {
		return explicit
	}
	files := config.DefaultEnvFiles(configDir())
	return files[0] + " and " + files[1]
}
