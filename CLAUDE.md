# skillpath — agent instructions

A Go CLI that builds learning paths toward a goal (role, project or new stack) from the skill graph in `skills.json`. Built for the "Go beyond your stack" hackathon; the owner's home stack is TypeScript/React/Next.js, so explain Go idioms by contrast with TS when useful.

## Ground rules
- **Idiomatic Go is scored.** Standard project layout (`cmd/`, `internal/`), small interfaces defined where they're consumed, errors wrapped with `%w` and checked with `errors.Is/As`, `context.Context` as the first parameter of anything that does I/O, table-driven tests. No panics for expected errors.
- **Every LLM call must degrade gracefully.** Any Claude failure (no key, timeout, API error, refusal, invalid output) falls back to the rule-based advisor and the CLI says so on stderr. Never let an LLM error abort a command.
- **No secrets anywhere.** `ANTHROPIC_API_KEY` comes from the environment only; never write it to the DB, logs, tests or docs.
- **Decision log:** every real design choice gets an entry `Dn` in `.worklog/README.md`, added in the same commit as the first code that implements it. Tag each implementing commit with a `Decision: Dn` trailer on the last line. No length limit on the log.
- **Git:** never squash, rebase or force-push.

## Commands
```
go build ./...            # compile
go test ./...             # unit tests (no network; Claude is faked with httptest)
go vet ./...
go run ./cmd/skillpath --help
```

## Layout
- `cmd/skillpath` — main: wires context + signal handling, runs the CLI.
- `internal/cli` — Cobra commands and terminal output.
- `internal/tui` — Bubble Tea v2 UI (`skillpath tui`): model, update, view; Claude calls run as `tea.Cmd`s.
- `internal/service` — workflows shared by the CLI and the TUI (goal, gaps, rebuild path, complete step). Put new workflow logic here, not in a UI package.
- `internal/skillgraph` — loads the embedded skill tree, name lookup, ancestors.
- `internal/store` — SQLite persistence (pure-Go `modernc.org/sqlite`).
- `internal/planner` — domain types plus rule-based gap analysis, path ordering and replanning.
- `internal/advisor` — `Advisor` interface, Claude implementation, rule-based implementation, and the fallback wrapper.
- `internal/config` — `.env` loading (shell variables win), key masking.
