package tui

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/elzaresen/skillpath-go"
	"github.com/elzaresen/skillpath-go/internal/advisor"
	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/service"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
	"github.com/elzaresen/skillpath-go/internal/store"
)

func newService(t *testing.T) *service.Service {
	t.Helper()
	ctx := context.Background()
	g, err := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "tui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &service.Service{
		Graph: g, Store: st, Now: time.Now,
		Advisor: &advisor.Resilient{Disabled: errors.New("offline in tests"), Backup: advisor.Rules{Graph: g}, Timeout: time.Second},
	}
}

// drive feeds a message to the model and runs the resulting commands
// synchronously (skipping spinner ticks and batches of them), like the
// Bubble Tea runtime would.
func drive(t *testing.T, m tea.Model, msg tea.Msg) Model {
	t.Helper()
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		var cmd tea.Cmd
		m, cmd = m.Update(queue[0])
		queue = queue[1:]
		queue = append(queue, run(cmd)...)
	}
	return m.(Model)
}

func run(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	// Timers (cursor blink, spinner) sleep before answering; our own commands
	// are fast, so anything slower than this is a timer and is skipped.
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(300 * time.Millisecond):
		return nil
	}
	switch msg := msg.(type) {
	case nil:
		return nil
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, run(c)...)
		}
		return out
	case loadedMsg, analysedMsg, replannedMsg, doneMsg, savedMsg:
		return []tea.Msg{msg}
	default:
		return nil // spinner ticks, cursor blinks: not needed here
	}
}

func typeText(t *testing.T, m Model, s string) Model {
	for _, r := range s {
		m = drive(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return drive(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
}

func press(t *testing.T, m Model, k rune) Model {
	return drive(t, m, tea.KeyPressMsg{Code: k, Text: string(k)})
}

func TestFullFlowOffline(t *testing.T) {
	svc := newService(t)
	m := New(context.Background(), svc, "")
	m.input.SetVirtualCursor(false) // the real cursor has no blink timer to wait on
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, run(m.Init())[0])

	// No profile yet: the UI asks for a name.
	if m.hasProfile || m.purpose != inputCreateProfile {
		t.Fatalf("want profile prompt, got hasProfile=%v purpose=%v", m.hasProfile, m.purpose)
	}
	m = typeText(t, m, "alex")
	if !m.hasProfile || m.profile.Name != "alex" {
		t.Fatalf("profile not created: %+v", m.profile)
	}

	// Add a skill and a goal from the profile screen.
	m = press(t, m, 'a')
	m = typeText(t, m, "TypeScript 4")
	m = press(t, m, 'g')
	m = typeText(t, m, "backend developer in Go")
	if len(m.skills) != 1 || m.profile.Goal.Text != "backend developer in Go" {
		t.Fatalf("skills=%v goal=%q status=%q", m.skills, m.profile.Goal.Text, m.status)
	}

	// Gap screen: analyse (falls back to rules), then drop the first gap.
	m = drive(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = press(t, m, 'r')
	if !m.analysed || len(m.gaps) == 0 {
		t.Fatalf("no gaps after analysis; status=%q", m.status)
	}
	if m.statusKind != statusWarn || !strings.Contains(m.status, "offline in tests") {
		t.Errorf("fallback not reported: %q", m.status)
	}
	before := len(m.gaps)
	m = press(t, m, 'x')
	if len(m.gaps) != before-1 {
		t.Fatalf("gap not removed: %d → %d", before, len(m.gaps))
	}

	// Path screen: build, complete the first step, then replan after a goal change.
	m = drive(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	m = press(t, m, 'p')
	if len(m.steps) != len(m.gaps) {
		t.Fatalf("steps=%d gaps=%d", len(m.steps), len(m.gaps))
	}
	m = drive(t, m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.steps[0].Status != planner.StepDone || !strings.Contains(m.status, "Next:") {
		t.Fatalf("step 1 not done: %+v status=%q", m.steps[0], m.status)
	}

	m.screen = screenProfile
	m = press(t, m, 'g')
	m.input.SetValue("")
	m = typeText(t, m, "Go backend developer with Kubernetes")
	m.screen = screenPath
	m = press(t, m, 'p')
	if m.steps[0].Status != planner.StepDone {
		t.Errorf("completed step lost on replan")
	}
	if !strings.Contains(strings.Join(m.diff, "\n"), "Kubernetes") {
		t.Errorf("diff doesn't mention Kubernetes: %v", m.diff)
	}

	// Every screen renders.
	for s := screen(0); s < screenCount; s++ {
		m.screen = s
		if out := m.View().Content; !strings.Contains(out, "skillpath") {
			t.Errorf("screen %s rendered without header", s.title())
		}
	}
}

func TestParseSkillLevel(t *testing.T) {
	tests := []struct {
		in    string
		name  string
		level int
		err   bool
	}{
		{"Docker 2", "Docker", 2, false},
		{"Docker", "Docker", 3, false},
		{"REST API 4", "REST API", 4, false},
		{"Docker 9", "", 0, true},
		{"5", "5", 3, false},
	}
	for _, tt := range tests {
		name, level, err := parseSkillLevel(tt.in)
		if (err != nil) != tt.err || name != tt.name || level != tt.level {
			t.Errorf("parseSkillLevel(%q) = %q, %d, %v", tt.in, name, level, err)
		}
	}
}
