package planner_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/elzaresen/skillpath-go"
	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

func loadGraph(t *testing.T) *skillgraph.Graph {
	t.Helper()
	g, err := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func id(t *testing.T, g *skillgraph.Graph, name string) int {
	t.Helper()
	s, err := g.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func TestRuleTargets(t *testing.T) {
	g := loadGraph(t)
	tests := []struct {
		name    string
		goal    planner.Goal
		want    []string // must be present
		wantErr error
	}{
		{"role keyword and named stack", planner.Goal{Kind: planner.GoalRole, Text: "backend developer in Go"},
			[]string{"Golang", "REST API", "PostgreSQL", "Docker"}, nil},
		{"stack goal pulls in parents", planner.Goal{Kind: planner.GoalStack, Text: "Next.js"},
			[]string{"Next.js", "Node.js", "JavaScript", "Git"}, nil},
		{"project mentioning skills", planner.Goal{Kind: planner.GoalProject, Text: "a REST API with Postgres and Redis"},
			[]string{"REST API", "PostgreSQL", "SQL", "Redis", "Git"}, nil},
		{"unknown goal", planner.Goal{Kind: planner.GoalRole, Text: "astronaut"}, nil, planner.ErrUnknownGoal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := planner.RuleTargets(g, tt.goal)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			for _, name := range tt.want {
				want := id(t, g, name)
				if !slices.ContainsFunc(got, func(tg planner.Target) bool { return tg.SkillID == want }) {
					t.Errorf("missing %s in %v", name, got)
				}
			}
		})
	}
}

func TestComputeGapsAppliesLevelsAndOverrides(t *testing.T) {
	g := loadGraph(t)
	goID, sqlID, redisID, dockerID := id(t, g, "Golang"), id(t, g, "SQL"), id(t, g, "Redis"), id(t, g, "Docker")
	targets := []planner.Target{
		{SkillID: goID, Level: 4}, {SkillID: sqlID, Level: 3}, {SkillID: redisID, Level: 2},
	}
	have := []planner.SkillLevel{{SkillID: sqlID, Level: 3}} // already enough SQL
	overrides := []planner.Override{
		{SkillID: redisID, Action: planner.OverrideRemove},
		{SkillID: dockerID, Action: planner.OverrideAdd, Level: 2},
	}

	gaps := planner.ComputeGaps(g, targets, have, overrides)

	var got []int
	for _, gp := range gaps {
		got = append(got, gp.SkillID)
	}
	want := []int{goID, dockerID} // Go needs a higher level, so it comes first
	if !slices.Equal(got, want) {
		t.Fatalf("gaps = %v, want %v", got, want)
	}
	if gaps[1].Source != planner.SourceManual {
		t.Errorf("Docker source = %q, want manual", gaps[1].Source)
	}
}

func TestSortGapsPutsParentsFirst(t *testing.T) {
	g := loadGraph(t)
	next, node, js := id(t, g, "Next.js"), id(t, g, "Node.js"), id(t, g, "JavaScript")
	gaps := []planner.Gap{
		{SkillID: next, Need: 5}, {SkillID: js, Need: 2}, {SkillID: node, Need: 3},
	}
	planner.SortGaps(g, gaps)
	got := []int{gaps[0].SkillID, gaps[1].SkillID, gaps[2].SkillID}
	if want := []int{js, node, next}; !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestReplanKeepsDoneStepsAndReportsChanges(t *testing.T) {
	current := []planner.Step{
		{ID: 1, Position: 1, SkillID: 10, Status: planner.StepDone},
		{ID: 2, Position: 2, SkillID: 20, Status: planner.StepTodo},
		{ID: 3, Position: 3, SkillID: 30, Status: planner.StepTodo},
	}
	fresh := []planner.Step{{SkillID: 40}, {SkillID: 20}}

	path, diff := planner.Replan(current, fresh)

	var skills []int
	for i, s := range path {
		skills = append(skills, s.SkillID)
		if s.Position != i+1 {
			t.Errorf("step %d has position %d", i, s.Position)
		}
	}
	if want := []int{10, 40, 20}; !slices.Equal(skills, want) {
		t.Fatalf("path = %v, want %v", skills, want)
	}
	if len(diff.Done) != 1 || len(diff.Added) != 1 || diff.Added[0].SkillID != 40 ||
		len(diff.Removed) != 1 || diff.Removed[0].SkillID != 30 || len(diff.Kept) != 1 {
		t.Fatalf("unexpected diff: %+v", diff)
	}
	if next, ok := planner.NextStep(path); !ok || next.SkillID != 40 {
		t.Fatalf("next = %+v, %v", next, ok)
	}
}
