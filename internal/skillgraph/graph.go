// Package skillgraph models the skill taxonomy: a forest of skills where each
// skill may have one parent (for example React.js → JavaScript).
package skillgraph

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// ErrNotFound is returned when a skill name or ID is not in the graph.
var ErrNotFound = errors.New("skill not found")

// Skill is one node of the graph.
type Skill struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	ParentID *int   `json:"parent_id"`
}

// Graph is an immutable, indexed view of the skill taxonomy.
type Graph struct {
	byID     map[int]Skill
	byName   map[string]int
	children map[int][]int
	ordered  []Skill // sorted by name, for stable listings
}

// aliases maps common shorthand to canonical skill names in skills.json.
var aliases = map[string]string{
	"go":          "Golang",
	"react":       "React.js",
	"reactjs":     "React.js",
	"node":        "Node.js",
	"nodejs":      "Node.js",
	"next":        "Next.js",
	"nextjs":      "Next.js",
	"vue":         "Vue.js",
	"express":     "Express.js",
	"nest":        "Nest.js",
	"postgres":    "PostgreSQL",
	"k8s":         "Kubernetes",
	"ts":          "TypeScript",
	"js":          "JavaScript",
	"gcp":         "Google Cloud",
	"rest":        "REST API",
	"csharp":      "C#",
	"dotnet":      ".NET",
	"mongo":       "MongoDB",
	"tailwindcss": "Tailwind",
}

// Load parses a JSON array of skills and validates that every parent exists.
func Load(r io.Reader) (*Graph, error) {
	var skills []Skill
	if err := json.NewDecoder(r).Decode(&skills); err != nil {
		return nil, fmt.Errorf("decode skill graph: %w", err)
	}
	return New(skills)
}

// New builds a Graph from a list of skills.
func New(skills []Skill) (*Graph, error) {
	g := &Graph{
		byID:     make(map[int]Skill, len(skills)),
		byName:   make(map[string]int, len(skills)),
		children: make(map[int][]int),
	}
	for _, s := range skills {
		if _, dup := g.byID[s.ID]; dup {
			return nil, fmt.Errorf("duplicate skill id %d", s.ID)
		}
		g.byID[s.ID] = s
		g.byName[normalize(s.Name)] = s.ID
	}
	for _, s := range skills {
		if s.ParentID == nil {
			continue
		}
		if _, ok := g.byID[*s.ParentID]; !ok {
			return nil, fmt.Errorf("skill %q: parent %d: %w", s.Name, *s.ParentID, ErrNotFound)
		}
		g.children[*s.ParentID] = append(g.children[*s.ParentID], s.ID)
	}
	g.ordered = slices.Clone(skills)
	slices.SortFunc(g.ordered, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return g, nil
}

// ByID returns the skill with the given ID.
func (g *Graph) ByID(id int) (Skill, bool) {
	s, ok := g.byID[id]
	return s, ok
}

// Name returns the skill's name, or a placeholder for unknown IDs.
func (g *Graph) Name(id int) string {
	if s, ok := g.byID[id]; ok {
		return s.Name
	}
	return fmt.Sprintf("skill#%d", id)
}

// Find looks a skill up by name, case-insensitively, also accepting aliases
// such as "go" for Golang or "k8s" for Kubernetes.
func (g *Graph) Find(name string) (Skill, error) {
	key := normalize(name)
	if id, ok := g.byName[key]; ok {
		return g.byID[id], nil
	}
	if canonical, ok := aliases[key]; ok {
		return g.byID[g.byName[normalize(canonical)]], nil
	}
	return Skill{}, fmt.Errorf("%q: %w", name, ErrNotFound)
}

// Ancestors returns the chain of parents from the direct parent up to the root.
func (g *Graph) Ancestors(id int) []Skill {
	var out []Skill
	for s, ok := g.byID[id]; ok && s.ParentID != nil; s, ok = g.byID[*s.ParentID] {
		out = append(out, g.byID[*s.ParentID])
	}
	return out
}

// Depth is the number of ancestors a skill has; roots have depth 0.
func (g *Graph) Depth(id int) int { return len(g.Ancestors(id)) }

// Children returns the direct children of a skill.
func (g *Graph) Children(id int) []Skill {
	out := make([]Skill, 0, len(g.children[id]))
	for _, c := range g.children[id] {
		out = append(out, g.byID[c])
	}
	return out
}

// All returns every skill sorted by name.
func (g *Graph) All() []Skill { return slices.Clone(g.ordered) }

// Mentioned returns the skills whose name or alias appears as a whole token in
// free text, e.g. "backend Go developer with k8s" → Golang, Kubernetes.
func (g *Graph) Mentioned(text string) []Skill {
	lower := " " + strings.ToLower(text) + " "
	seen := map[int]bool{}
	var out []Skill
	add := func(id int) {
		if !seen[id] {
			seen[id] = true
			out = append(out, g.byID[id])
		}
	}
	for _, s := range g.ordered {
		if containsToken(lower, strings.ToLower(s.Name)) {
			add(s.ID)
		}
	}
	for alias, canonical := range aliases {
		if containsToken(lower, alias) {
			add(g.byName[normalize(canonical)])
		}
	}
	slices.SortFunc(out, func(a, b Skill) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// containsToken reports whether needle appears in haystack bounded by
// non-alphanumeric characters, so "go" matches "a go dev" but not "google".
func containsToken(haystack, needle string) bool {
	for i := 0; ; {
		j := strings.Index(haystack[i:], needle)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(needle)
		if !isWordByte(haystack[start-1]) && (end >= len(haystack) || !isWordByte(haystack[end])) {
			return true
		}
		i = start + 1
	}
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '#' || b == '+'
}

func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
