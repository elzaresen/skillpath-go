# Demo of the interactive UI (skillpath tui), rendered with VHS.
#   vhs demo/tui.tape      (run from the repo root, with ANTHROPIC_API_KEY in .env)

Output demo/skillpath-tui.mp4

Require go

Set Shell zsh
Set FontSize 16
Set Width 1500
Set Height 900
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 55ms

Hide
Type "export PROMPT='❯ ' RPROMPT=''; go build -o bin/skillpath ./cmd/skillpath && export PATH=$PWD/bin:$PATH; export SKILLPATH_DB=$(mktemp -d)/tui.db; clear"
Enter
Sleep 8s
Show

Type "skillpath tui"
Enter
Sleep 1.5s

# First run: create a profile, add skills, set a goal.
Type "alex"
Enter
Sleep 1s
Type "a"
Type "TypeScript 4"
Enter
Sleep 600ms
Type "a"
Type "React 4"
Enter
Sleep 600ms
Type "a"
Type "SQL 2"
Enter
Sleep 600ms
Type "g"
Type "backend developer in Go"
Enter
Sleep 2s
Screenshot demo/tui-profile.png

# Gap analysis with Claude.
Tab
Sleep 1s
Type "r"
Sleep 2s
Screenshot demo/tui-thinking.png
Sleep 16s
Screenshot demo/tui-gap.png
Sleep 2s
Down
Down
Sleep 800ms

# Build the path with Claude, then complete step 1.
Tab
Sleep 1s
Type "p"
Sleep 22s
Screenshot demo/tui-path.png
Sleep 2s
Enter
Sleep 2s
Down
Sleep 1.5s
Screenshot demo/tui-done.png
Sleep 2s

# Change the goal and replan: completed steps are kept.
Tab
Sleep 600ms
Type "g"
Ctrl+U
Type "Go backend developer building AI features with RAG"
Enter
Sleep 1.5s
Tab
Tab
Sleep 800ms
Type "p"
Sleep 28s
Screenshot demo/tui-replan.png
Sleep 4s
Type "?"
Sleep 2s
Type "q"
Sleep 1s
