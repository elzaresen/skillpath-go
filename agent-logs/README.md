# Agent session logs

The Claude Code session (Claude Opus 5.5, desktop app) that built this project,
from reading the starter kit to the demo recordings and the Bubble Tea UI.

- [`transcript.md`](transcript.md): readable version, with long tool output shortened.
- [`session.jsonl`](session.jsonl): the conversation records (prompts, replies, tool calls and results).

Both were produced by [`tools/exportlogs`](../tools/exportlogs/main.go) from the raw
session log. It keeps only conversation records, drops internal telemetry and file
backups, and redacts home and temp paths, emails, names, the hostname, account and
session IDs (replaced with stable `id-NNNN` placeholders), API-key-shaped strings,
image data, and one directory listing that named unrelated private projects.

The agent configuration that guided the session is [`CLAUDE.md`](../CLAUDE.md).

To regenerate after more work:

```bash
go run ./tools/exportlogs -in ~/.claude/projects/<project-dir>/<session>.jsonl \
    -out agent-logs -terms /path/outside/repo/private-terms.txt
```
