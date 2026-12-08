# skillpath

**Stack: Go 1.27** · CLI built with Cobra · SQLite (pure Go) · Claude Opus 5.5 via the official Anthropic Go SDK

`skillpath` builds a learning path from the skills you have to a goal: a **role**
("backend developer in Go"), a **project** ("a REST API with auth and Postgres")
or a **new stack** ("Kubernetes"). It starts from the skill graph in
[`skills.json`](skills.json), finds what's missing, orders it into steps, and
tracks your progress as you tick them off, even when the goal changes halfway.

Built for the "Go beyond your stack" hackathon by a TypeScript/React developer
learning Go. Decisions and the reasoning behind them are in
[`.worklog/README.md`](.worklog/README.md).

## Run it locally

You need Go 1.27 or newer (`brew install go`). No database server or C compiler is required.

```bash
git clone https://github.com/elzaresen/skillpath-go.git && cd skillpath-go
go build -o skillpath ./cmd/skillpath
./skillpath --help
```

### Use your own Anthropic API key (optional)

Without a key everything works with offline rules. To let Claude personalise
the gap analysis and learning path, use your own key:

1. **Get a key.** Sign in at [console.anthropic.com](https://console.anthropic.com),
   add a few dollars of credit under **Billing** (API usage is billed separately
   from a claude.ai subscription; each Claude call here costs a few cents), then
   **API Keys → Create Key**. Copy it right away: the Console shows it only once.
2. **Put it in a `.env` file** next to where you run `skillpath`:

   ```bash
   cp .env.example .env
   chmod 600 .env          # only you can read it
   ```

   Then edit `.env` and set `ANTHROPIC_API_KEY=sk-ant-...`.
3. **Check it's picked up:**

   ```bash
   ./skillpath doctor
   # Claude:      on, key …a1b2 from .env
   ```

**Where `skillpath` looks for the key**, first match wins:

| Order | Source | Use it when |
|---|---|---|
| 1 | Variables already set in your shell (`export ANTHROPIC_API_KEY=...`) | One-off runs, CI |
| 2 | The file given with `--env-file PATH` (it must exist), otherwise `./.env` in the current directory | Working in this repo |
| 3 | `.env` in the skillpath config dir (`~/Library/Application Support/skillpath/.env` on macOS) | Using `skillpath` from anywhere |

The key is only read from the environment: it is never written to the
database, logs or output. `skillpath doctor` shows only its last four
characters, and the CLI warns if a `.env` holding your key is readable by other
users. `.env` is gitignored; never commit it.

### Interactive UI (`skillpath tui`)

```bash
go run ./cmd/skillpath tui
```

A full-screen UI over the same database and settings: **Profile** (add or
remove skills, set the goal), **Gap analysis** (analyse with Claude, drop or
add skills) and **Learning path** (progress bar, replan summary, step detail).
Claude calls run in the background with a spinner; if Claude is unavailable the
footer says why and the offline rules are used.

| Key | Action |
| --- | --- |
| `tab` / `shift+tab` | next / previous screen |
| `a`, `x`, `g` | Profile: add skill (`Docker 3`), remove skill, set goal |
| `r`, `x`, `+` | Gap: analyse, not interested, add a skill to the gap |
| `enter`, `p` | Path: mark step done, build or replan |
| `?`, `q` | all keys, quit |

### Where data lives

Data is stored in `~/Library/Application Support/skillpath/skillpath.db` on
macOS (your OS's user config dir elsewhere). Override it with `--db`, or with
`SKILLPATH_DB` in your shell or `.env`.

## Walkthrough: the five core capabilities

```bash
# 1. Skill profile: who you are, what you know, what you want
./skillpath profile create alex --years 6
./skillpath skill add TypeScript --level 4 --years 5
./skillpath skill add react --level 4           # aliases work: react, k8s, go, postgres…
./skillpath skill add Git --level 3
./skillpath goal set "backend developer in Go"  # --kind role|project|stack
./skillpath profile

# 2. Gap analysis: what's missing, then adjust it by hand
./skillpath gap
./skillpath gap rm Redis                        # not interested
./skillpath gap add GraphQL --level 2           # add one the analysis missed

# 3. Learning path: ordered steps, foundations first
./skillpath path
./skillpath path --details

# 4. Progress check: finish a step, see what's next, change course
./skillpath done 1                              # marks done, raises your level, shows next
./skillpath next
./skillpath goal set "backend developer in Go with Kubernetes"
./skillpath replan                              # prints added / removed / kept; done steps stay

# 5. Agent feature: the same commands with and without Claude
./skillpath gap --refresh                       # ✦ personalised by Claude
./skillpath gap --refresh --offline             # ⚠ Claude unavailable: --offline is set. Using offline rules.
./skillpath gap --refresh --llm-timeout 1ms     # ⚠ Claude unavailable: no answer within 1ms. Using offline rules.
```

## How the agent feature works

The `Advisor` interface has two implementations: **Claude** and **offline rules**.
`advisor.Resilient` tries Claude first with a timeout and falls back to the
rules on *any* failure. Every command still succeeds, and stderr says which one
answered and why.

| | With Claude | Offline rules |
|---|---|---|
| Gap analysis | Reads your goal and current skills, picks the skills from the graph you need and the level, and explains each in one sentence that refers to what you already know | Role keywords (backend, devops, data…) map to templates; skills named in the goal and their parent skills are required |
| Learning path | Orders the gaps for *you*, writes guidance with a practice project per step, estimates hours from your experience | Parents before children, most important first; templated guidance, 8h per level |

Claude's answers are constrained with a JSON schema and **validated against
the skill graph**: invented skill IDs are dropped, levels clamped to 1-5, and
gaps it skipped are filled in by the rules. Failures handled: no API key,
timeout, network error, 401/429/5xx, refusal (with server-side model fallback
first), cut-off answer, invalid or empty answer. Ctrl-C stops the command
instead of falling back.

## Development

```bash
go test ./...    # unit tests; Claude is faked with httptest, so no key or network needed
go vet ./...
```

```
cmd/skillpath        entry point (signal-aware context)
internal/cli         Cobra commands and terminal output
internal/tui         Bubble Tea UI (skillpath tui)
internal/service     workflows shared by the CLI and the TUI
internal/skillgraph  embedded skill graph: lookup, aliases, ancestors
internal/planner     domain types, rule-based gap analysis, path ordering, replanning
internal/advisor     Advisor interface, Claude client, offline rules, fallback wrapper
internal/store       SQLite persistence
internal/config      .env loading for the API key and SKILLPATH_* settings
```

Agent configuration for the coding agent used to build this lives in [`CLAUDE.md`](CLAUDE.md).
