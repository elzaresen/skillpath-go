package skillgraph_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/elzaresen/skillpath-go"
	"github.com/elzaresen/skillpath-go/internal/skillgraph"
)

func TestLoadEmbeddedGraph(t *testing.T) {
	g, err := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(g.All()); n != 100 {
		t.Errorf("got %d skills, want 100", n)
	}
}

func TestLoadRejectsMissingParent(t *testing.T) {
	_, err := skillgraph.Load(strings.NewReader(`[{"id":1,"name":"A","parent_id":99}]`))
	if !errors.Is(err, skillgraph.ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestFindAndAncestors(t *testing.T) {
	g, _ := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	tests := []struct {
		query, want string
		ancestors   []string
	}{
		{"golang", "Golang", nil},
		{"go", "Golang", nil},
		{"  React ", "React.js", []string{"JavaScript"}},
		{"nextjs", "Next.js", []string{"Node.js", "JavaScript"}},
		{"Azure DevOps", "Azure DevOps", []string{"Azure", "DevOps"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			s, err := g.Find(tt.query)
			if err != nil {
				t.Fatal(err)
			}
			if s.Name != tt.want {
				t.Fatalf("Find(%q) = %s, want %s", tt.query, s.Name, tt.want)
			}
			var got []string
			for _, a := range g.Ancestors(s.ID) {
				got = append(got, a.Name)
			}
			if strings.Join(got, ",") != strings.Join(tt.ancestors, ",") {
				t.Errorf("ancestors = %v, want %v", got, tt.ancestors)
			}
		})
	}
	if _, err := g.Find("cobol"); !errors.Is(err, skillgraph.ErrNotFound) {
		t.Errorf("Find(cobol) err = %v, want ErrNotFound", err)
	}
}

func TestMentionedMatchesWholeTokens(t *testing.T) {
	g, _ := skillgraph.Load(bytes.NewReader(skillpath.SkillsJSON))
	var names []string
	for _, s := range g.Mentioned("Backend Go dev using k8s, not Google Cloud") {
		names = append(names, s.Name)
	}
	got := strings.Join(names, ",")
	if want := "Golang,Google Cloud,Kubernetes"; got != want {
		t.Fatalf("Mentioned = %s, want %s", got, want)
	}
}
