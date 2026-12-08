// Package cli wires the Cobra command tree to the store, planner and advisor.
package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/elzaresen/skillpath-go"
	"github.com/elzaresen/skillpath-go/internal/advisor"
	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
	"github.com/elzaresen/skillpath-go/internal/store"
)

// app holds what every command needs. It is built in PersistentPreRunE.
type app struct {
	out, errOut io.Writer
	graph       *skillgraph.Graph
	store       *store.Store
	advisor     *advisor.Resilient
	now         func() time.Time

	// flags
	dbPath     string
	profile    string
	offline    bool
	llmTimeout time.Duration
}

// Execute runs the CLI with the given arguments and returns the process exit code.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	a := &app{out: stdout, errOut: stderr, now: time.Now}
	root := a.rootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func (a *app) rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "skillpath",
		Short: "Build a learning path from where you are to where you want to be",
		Long: `skillpath stores your skills and a goal (a role, a project or a new stack),
finds the skills you're missing using the skill graph, and turns them into a
learning path you can tick off. Claude personalises the analysis; if it is
unavailable, offline rules take over and the CLI tells you.

Quick start:
  skillpath profile create alex --years 6
  skillpath skill add TypeScript --level 4 --years 5
  skillpath goal set "backend developer in Go"
  skillpath gap
  skillpath path
  skillpath done 1`,
		SilenceUsage:      true,
		SilenceErrors:     true,
		PersistentPreRunE: a.setup,
		PersistentPostRunE: func(*cobra.Command, []string) error {
			if a.store != nil {
				return a.store.Close()
			}
			return nil
		},
	}
	f := root.PersistentFlags()
	f.StringVar(&a.dbPath, "db", envOr("SKILLPATH_DB", defaultDBPath()), "SQLite database file (env SKILLPATH_DB)")
	f.StringVarP(&a.profile, "profile", "p", os.Getenv("SKILLPATH_PROFILE"), "profile to act on (default: the active profile)")
	f.BoolVar(&a.offline, "offline", false, "don't call Claude; use the offline rules")
	f.DurationVar(&a.llmTimeout, "llm-timeout", 90*time.Second, "how long to wait for Claude before falling back")

	root.AddCommand(
		a.profileCmd(),
		a.skillCmd(),
		a.goalCmd(),
		a.gapCmd(),
		a.pathCmd(),
		a.doneCmd(),
		a.nextCmd(),
		a.replanCmd(),
	)
	return root
}

func (a *app) setup(cmd *cobra.Command, _ []string) error {
	g, err := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	if err != nil {
		return err
	}
	a.graph = g

	if dir := filepath.Dir(a.dbPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create data dir: %w", err)
		}
	}
	a.store, err = store.Open(cmd.Context(), a.dbPath)
	if err != nil {
		return err
	}

	a.advisor = &advisor.Resilient{
		Backup:  advisor.Rules{Graph: g},
		Timeout: a.llmTimeout,
		OnAttempt: func(what string) {
			fmt.Fprintf(a.errOut, "… asking Claude for the %s (up to %s)\n", what, a.llmTimeout)
		},
	}
	switch {
	case a.offline:
		a.advisor.Disabled = errors.New("--offline is set")
	case os.Getenv("ANTHROPIC_API_KEY") == "" && os.Getenv("ANTHROPIC_AUTH_TOKEN") == "":
		a.advisor.Disabled = errors.New("ANTHROPIC_API_KEY is not set")
	default:
		a.advisor.Primary = advisor.NewClaude(g)
	}
	return nil
}

// currentProfile resolves --profile or the active profile.
func (a *app) currentProfile(ctx context.Context) (planner.Profile, error) {
	name := a.profile
	if name == "" {
		var err error
		if name, err = a.store.ActiveProfile(ctx); errors.Is(err, store.ErrNotFound) {
			return planner.Profile{}, errors.New("no profile yet: run `skillpath profile create <name>`")
		} else if err != nil {
			return planner.Profile{}, err
		}
	}
	return a.store.Profile(ctx, name)
}

func (a *app) request(ctx context.Context, p planner.Profile) (advisor.Request, error) {
	skills, err := a.store.Skills(ctx, p.ID)
	return advisor.Request{Profile: p, Skills: skills}, err
}

// reportSource tells the user whether Claude or the offline rules answered.
func reportSource[T any](a *app, r advisor.Result[T]) {
	if r.Degraded() {
		fmt.Fprintf(a.errOut, "⚠ Claude unavailable: %v. Using offline rules.\n", r.FallbackReason)
		return
	}
	fmt.Fprintf(a.errOut, "✦ personalised by Claude (%s)\n", advisor.DefaultModel)
}

func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "skillpath.db"
	}
	return filepath.Join(dir, "skillpath", "skillpath.db")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
