package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/store"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestProfilesAndActive(t *testing.T) {
	ctx := context.Background()
	s := open(t)

	if _, err := s.ActiveProfile(ctx); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("empty db active profile err = %v", err)
	}
	if _, err := s.CreateProfile(ctx, "ana", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateProfile(ctx, "ana", 1); !errors.Is(err, store.ErrExists) {
		t.Fatalf("duplicate err = %v, want ErrExists", err)
	}
	if _, err := s.CreateProfile(ctx, "ben", 1); err != nil {
		t.Fatal(err)
	}
	if active, _ := s.ActiveProfile(ctx); active != "ben" {
		t.Fatalf("active = %q, want ben", active)
	}
	if err := s.UseProfile(ctx, "nobody"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("use unknown err = %v", err)
	}

	p, _ := s.Profile(ctx, "ana")
	p.Goal = planner.Goal{Kind: planner.GoalStack, Text: "Golang"}
	if err := s.UpdateProfile(ctx, p); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Profile(ctx, "ana")
	if got.Goal != p.Goal {
		t.Fatalf("goal = %+v, want %+v", got.Goal, p.Goal)
	}
}

func TestCompleteStepRaisesSkillAndSavePathKeepsDone(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	p, _ := s.CreateProfile(ctx, "ana", 3)
	_ = s.SetSkill(ctx, p.ID, planner.SkillLevel{SkillID: 52, Level: 1})

	err := s.SavePath(ctx, p.ID, []planner.Step{
		{Position: 1, SkillID: 52, TargetLevel: 4, Title: "Go", Status: planner.StepTodo, Source: planner.SourceRules},
		{Position: 2, SkillID: 13, TargetLevel: 3, Title: "Docker", Status: planner.StepTodo, Source: planner.SourceRules},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteStep(ctx, p.ID, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteStep(ctx, p.ID, 1, time.Now()); !errors.Is(err, store.ErrExists) {
		t.Fatalf("second completion err = %v, want ErrExists", err)
	}
	if _, err := s.CompleteStep(ctx, p.ID, 9, time.Now()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing step err = %v, want ErrNotFound", err)
	}

	skills, _ := s.Skills(ctx, p.ID)
	if len(skills) != 1 || skills[0].Level != 4 {
		t.Fatalf("skills after done = %+v, want Go at level 4", skills)
	}

	// Replace the open part of the path; the completed step must survive.
	current, _ := s.Steps(ctx, p.ID)
	path, _ := planner.Replan(current, []planner.Step{{SkillID: 88, TargetLevel: 3, Title: "K8s", Source: planner.SourceRules}})
	if err := s.SavePath(ctx, p.ID, path); err != nil {
		t.Fatal(err)
	}
	steps, _ := s.Steps(ctx, p.ID)
	if len(steps) != 2 || steps[0].Status != planner.StepDone || steps[0].SkillID != 52 || steps[1].SkillID != 88 {
		t.Fatalf("steps = %+v", steps)
	}
}
