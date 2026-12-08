package advisor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/elzaresen/skillpath-go"
	"github.com/elzaresen/skillpath-go/internal/advisor"
	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

func graph(t *testing.T) *skillgraph.Graph {
	t.Helper()
	g, err := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

var req = advisor.Request{Profile: planner.Profile{
	Name: "t", Goal: planner.Goal{Kind: planner.GoalRole, Text: "backend developer in Go"},
}}

// fakeClaude serves Messages API responses whose text is the given JSON body.
func fakeClaude(t *testing.T, status int, answer string, stopReason string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"api_error","message":"boom"}}`))
			return
		}
		body, _ := json.Marshal(map[string]any{
			"id": "msg_test", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
			"content":     []map[string]any{{"type": "text", "text": answer}},
			"stop_reason": stopReason,
			"usage":       map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

// slowServer never answers until the test ends.
func slowServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs first: cleanups are LIFO
	return srv
}

func newClaude(t *testing.T, g *skillgraph.Graph, url string) *advisor.Claude {
	return advisor.NewClaude(g, option.WithBaseURL(url), option.WithAPIKey("test-key"), option.WithMaxRetries(0))
}

func TestClaudeTargetsValidatesAnswer(t *testing.T) {
	g := graph(t)
	// 52 = Golang, 9999 is invented, 13 = Docker with an out-of-range level.
	srv, _ := fakeClaude(t, 200, `{"skills":[
		{"skill_id":52,"level":4,"reason":"core language"},
		{"skill_id":9999,"level":3,"reason":"made up"},
		{"skill_id":13,"level":9,"reason":"containers"}]}`, "end_turn")

	got, err := newClaude(t, g, srv.URL).Targets(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d targets, want 2 (invented id dropped): %+v", len(got), got)
	}
	if got[1].Level != planner.MaxLevel {
		t.Errorf("level not clamped: %d", got[1].Level)
	}
	if got[0].Source != planner.SourceClaude {
		t.Errorf("source = %s", got[0].Source)
	}
}

func TestClaudeStepsFillsSkippedGaps(t *testing.T) {
	g := graph(t)
	gaps := []planner.Gap{{SkillID: 52, Have: 0, Need: 4}, {SkillID: 13, Have: 1, Need: 3}}
	srv, _ := fakeClaude(t, 200, `{"steps":[{"skill_id":13,"title":"Containers","detail":"Dockerize a Go app.","hours":6}]}`, "end_turn")

	steps, err := newClaude(t, g, srv.URL).Steps(context.Background(), req, gaps)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].SkillID != 13 || steps[1].SkillID != 52 {
		t.Fatalf("steps = %+v", steps)
	}
	if steps[0].Source != planner.SourceClaude || steps[1].Source != planner.SourceRules {
		t.Errorf("sources = %s, %s", steps[0].Source, steps[1].Source)
	}
}

func TestClaudeStepsRecoversWrongIDByName(t *testing.T) {
	g := graph(t)
	gaps := []planner.Gap{{SkillID: 52, Have: 0, Need: 4}, {SkillID: 13, Have: 1, Need: 3}}
	// Claude numbered the steps instead of copying the skill IDs.
	srv, _ := fakeClaude(t, 200, `{"steps":[
		{"skill_id":1,"skill_name":"`+g.Name(13)+`","title":"Containers","detail":"d","hours":6},
		{"skill_id":2,"skill_name":"`+g.Name(52)+`","title":"Go","detail":"d","hours":30}]}`, "end_turn")

	steps, err := newClaude(t, g, srv.URL).Steps(context.Background(), req, gaps)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[0].SkillID != 13 || steps[1].SkillID != 52 {
		t.Fatalf("steps = %+v", steps)
	}
	for _, s := range steps {
		if s.Source != planner.SourceClaude {
			t.Errorf("step %d source = %s", s.Position, s.Source)
		}
	}
}

func TestResilientFallsBack(t *testing.T) {
	g := graph(t)
	tests := []struct {
		name       string
		status     int
		answer     string
		stop       string
		timeout    time.Duration
		wantReason string
	}{
		{"server error", 500, "", "", time.Second, "API error 500"},
		{"bad key", 401, "", "", time.Second, "API key rejected"},
		{"not json", 200, "sorry, no", "end_turn", time.Second, "did not match"},
		{"refusal", 200, "", "refusal", time.Second, "declined"},
		{"only invented skills", 200, `{"skills":[{"skill_id":9999,"level":3,"reason":"x"}]}`, "end_turn", time.Second, "did not match"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := fakeClaude(t, tt.status, tt.answer, tt.stop)
			r := &advisor.Resilient{Primary: newClaude(t, g, srv.URL), Backup: advisor.Rules{Graph: g}, Timeout: tt.timeout}

			res, err := r.Targets(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			if calls.Load() == 0 {
				t.Fatal("Claude was never called")
			}
			if !res.Degraded() || res.Source != planner.SourceRules || len(res.Value) == 0 {
				t.Fatalf("want degraded rules result, got %+v", res)
			}
			if !strings.Contains(res.FallbackReason.Error(), tt.wantReason) {
				t.Errorf("reason = %q, want it to mention %q", res.FallbackReason, tt.wantReason)
			}
		})
	}
}

func TestResilientTimeout(t *testing.T) {
	g := graph(t)
	slow := slowServer(t)
	r := &advisor.Resilient{Primary: newClaude(t, g, slow.URL), Backup: advisor.Rules{Graph: g}, Timeout: 50 * time.Millisecond}

	res, err := r.Targets(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Degraded() || !strings.Contains(res.FallbackReason.Error(), "no answer within") {
		t.Fatalf("want timeout fallback, got %+v", res)
	}
}

func TestResilientDisabledSkipsClaude(t *testing.T) {
	g := graph(t)
	r := &advisor.Resilient{Disabled: errors.New("--offline is set"), Backup: advisor.Rules{Graph: g}, Timeout: time.Second}
	res, err := r.Steps(context.Background(), req, []planner.Gap{{SkillID: 52, Need: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if res.FallbackReason.Error() != "--offline is set" || len(res.Value) != 1 {
		t.Fatalf("got %+v", res)
	}
}

func TestResilientStopsOnCancel(t *testing.T) {
	g := graph(t)
	slow := slowServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	r := &advisor.Resilient{Primary: newClaude(t, g, slow.URL), Backup: advisor.Rules{Graph: g}, Timeout: time.Minute,
		OnAttempt: func(string) { go func() { time.Sleep(20 * time.Millisecond); cancel() }() }}

	if _, err := r.Targets(ctx, req); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
