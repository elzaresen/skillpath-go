# Work log

Record the decisions that shaped your solution, and why you made them. Pick real choices you had to weigh, not every small step. Judges and reviewers read this alongside your code, demo and agent files.

Keep it short: a few lines per field is enough. Don't put your name or other personal details in this file.

## Linking decisions to your git history

Every decision has an ID (`D1`, `D2`, ...), is logged in the same commit as the first code that carries it out (or earlier), and every commit that carries it out ends with a `Decision: Dn` trailer.

```
git log --grep="Decision: D4" --oneline
git log --oneline -- .worklog/README.md
```

## About your build

| | |
|---|---|
| Stack you built in | Go (1.27) |
| Interface (API, CLI, UI, other) | CLI (`skillpath`, built with Cobra) |
| Coding agent(s) and model(s) | Claude Code, Claude Opus 5.5 |
| LLM used in the agent feature | Claude Opus 5.5 (`claude-opus-5-5`) via the official Anthropic Go SDK |
| Extensions built, if any | _filled in as they land_ |

## Decisions

### D1. Build a CLI in Go, not a web UI

- **When:** 2026-12-08
- **Area:** architecture, interface
- **Context:** My home stack is TypeScript, React and Next.js; the assigned options were Java, Kotlin and Go. I picked Go. With under a day left I had to pick an interface that shows all five capabilities and is scored on idiomatic Go.
- **Options considered:** (a) Go JSON API + a Next.js frontend; (b) Go server-rendered HTML with `html/template` + htmx; (c) a Go CLI.
- **Choice:** (c) a CLI.
- **Why:** (a) puts much of the visible code in my home stack, which risks the entry looking off-stack. (b) is valid Go, but a lot of the time and code would go to templates and CSS. A CLI is where Go is most at home (`docker`, `kubectl`, `gh`), keeps every hour on Go itself, and demos clearly in a terminal. Trade-off: less visual polish in the video; an interactive TUI (Bubble Tea) is the planned extension if time allows.
- **Agent's role:** The agent first proposed (b). When I asked whether a CLI would work, it compared the two on build time, idiomatic-Go score and deadline risk, and switched its recommendation to (c). I made the call.
- **Commits:** _see `git log --grep="Decision: D1"`_
- **Looking back:** _to fill in after the demo_

### D2. Cobra for the command tree

- **When:** 2026-12-08
- **Area:** tooling, interface
- **Context:** The CLI has nested commands (`profile create`, `skill add`, `gap add`, `path`, `done`, `replan`) and shared flags (`--profile`, `--db`, `--offline`).
- **Options considered:** standard library `flag`; `urfave/cli`; `spf13/cobra`.
- **Choice:** Cobra.
- **Why:** It is the de-facto standard for Go CLIs (used by `kubectl`, `gh`, `hugo`), gives nested subcommands, persistent flags, help text and shell completion for free. `flag` would mean hand-writing subcommand dispatch. Trade-off: one dependency.
- **Agent's role:** Agent proposed Cobra with the reasoning above; I accepted.
- **Commits:** _see `git log --grep="Decision: D2"`_
- **Looking back:** _to fill in_

### D3. Embed the skill graph with `go:embed` and validate it at load

- **When:** 2026-12-08
- **Area:** data
- **Context:** `skills.json` is a flat list with `parent_id`; entries aren't ordered (Jira comes before its parent, Project Management) and there are no prerequisites or levels, only a tree up to 3 levels deep.
- **Options considered:** read the file from the working directory at runtime; load it into SQLite; embed it in the binary.
- **Choice:** embed it (`//go:embed skills.json` in the root package) and build an indexed, immutable `Graph` that rejects missing parents and duplicate IDs. Name lookup is case-insensitive with aliases (`go`→Golang, `k8s`→Kubernetes).
- **Why:** the binary works from any directory with no setup, and the graph is reference data, not user data, so it doesn't belong in the DB. Trade-off: changing the graph means rebuilding.
- **Agent's role:** The agent checked the file's integrity first (100 skills, 40 roots, all parents exist, max depth 2) and pointed out the odd parents (Kotlin under Android, Jest under JavaScript), which the code treats as data, not as errors.
- **Commits:** _see `git log --grep="Decision: D3"`_
- **Looking back:** _to fill in_

### D4. SQLite through the pure-Go `modernc.org/sqlite` driver

- **When:** 2026-12-08
- **Area:** data
- **Context:** Profiles, skills, the saved gap analysis, manual overrides and path progress must persist between CLI runs, for more than one user.
- **Options considered:** a JSON file; SQLite via `mattn/go-sqlite3` (cgo); SQLite via `modernc.org/sqlite` (pure Go); Postgres.
- **Choice:** SQLite via `modernc.org/sqlite`, standard `database/sql`, schema embedded and applied on open, one transaction for "complete step + raise skill level".
- **Why:** relational data with real constraints (`CHECK` on levels, cascading deletes) and transactions, a single file with nothing to install, and no cgo, so `go install` works on any machine. Postgres would add a server to run for a CLI. Trade-off: the pure-Go driver compiles slowly the first time and is a little slower than cgo, which doesn't matter here.
- **Agent's role:** Agent proposed it; I accepted.
- **Commits:** _see `git log --grep="Decision: D4"`_
- **Looking back:** _to fill in_

### D5. Replanning keeps completed steps and reports a diff

- **When:** 2026-12-08
- **Area:** architecture (domain logic)
- **Context:** The progress check must say "what happens if the path changes": the goal changes, the user adds a skill, or removes something from the gap.
- **Options considered:** regenerate the whole path from scratch; patch only the affected steps in place; keep completed steps and regenerate only the open ones, then report added / removed / kept.
- **Choice:** the last one. `planner.Replan` is a pure function that returns the new path plus a `Diff`; `skillpath replan` prints the diff. Completing a step also raises the user's skill level, so the next gap analysis naturally stops listing it.
- **Why:** progress is never lost, the user sees exactly what changed and why, and keeping it pure makes it trivial to test. Trade-off: an open step's custom text can change when it is regenerated.
- **Agent's role:** Agent designed and tested it; I reviewed the demo output.
- **Commits:** _see `git log --grep="Decision: D5"`_
- **Looking back:** _to fill in_

### D6. Agent feature: Claude behind an interface, with an offline rules fallback

- **When:** 2026-12-08
- **Area:** agent feature, reliability
- **Context:** Judges score how well the agent feature works, including when the LLM call fails. The skill graph alone can't say what "backend developer in Go" needs, or how a TypeScript developer should learn it.
- **Options considered:** LLM only (fails hard without a key or network); rules only (no agent feature); one `Advisor` interface with two implementations (Claude and rules) and a `Resilient` wrapper that tries Claude and falls back.
- **Choice:** the interface + wrapper. Claude Opus 5.5 via the official Go SDK, structured outputs (JSON schema), low effort for CLI latency, a configurable timeout (`--llm-timeout`), 1 SDK retry, and server-side refusal fallbacks. Every answer is validated against the graph: invented skill IDs are dropped, levels clamped, skipped gaps filled by the rules. Any failure (no key, timeout, 4xx/5xx, refusal, cut-off or invalid answer) prints `⚠ Claude unavailable: <reason>. Using offline rules.` and the command still succeeds. Ctrl-C stops instead of falling back.
- **Why:** the CLI never breaks because of the LLM, and the user always knows which brain answered. With Claude, reasons and steps are personalised to existing skills ("your TypeScript interfaces map to Go interfaces"); without it, the user still gets a correct, ordered path. Trade-off: two code paths to maintain, kept small by sharing domain types.
- **Agent's role:** Agent wrote the advisor and a fake Claude server (`httptest`) to test each failure mode without network or keys.
- **Commits:** _see `git log --grep="Decision: D6"`_
- **Looking back:** _to fill in_

## Anything else

_Known limitations and next steps are added at the end._
