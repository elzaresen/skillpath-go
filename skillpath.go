// Package skillpath holds assets shared by the skillpath CLI.
package skillpath

import _ "embed"

// SkillsJSON is the skill graph from the hackathon starter kit, embedded at
// build time so the binary works from any directory.
//
//go:embed skills.json
var SkillsJSON []byte
