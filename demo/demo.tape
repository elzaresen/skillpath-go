# Demo recording for skillpath, rendered with VHS (https://github.com/charmbracelet/vhs).
# Every command really runs; Claude answers live, so timings vary.
#   vhs demo/demo.tape      (run from the repo root, with ANTHROPIC_API_KEY in .env)

Output demo/skillpath-demo.mp4

Require go

Set Shell zsh
Set FontSize 17
Set Width 1600
Set Height 1000
Set Padding 24
Set Theme "Catppuccin Mocha"
Set TypingSpeed 40ms
Set WaitPattern /❯\s*$/
Set WaitTimeout 120s

# Setup, not recorded: build, fresh demo database, short prompt.
Hide
Type "setopt interactivecomments; export PROMPT='❯ ' RPROMPT=''; go build -o bin/skillpath ./cmd/skillpath && export PATH=$PWD/bin:$PATH; export SKILLPATH_DB=$(mktemp -d)/demo.db; clear"
Enter
Wait
Show

Type "# skillpath: a learning path from the skills you have to the goal you want"
Enter
Sleep 1.5s

# ---------- 1. Skill profile ----------
Type "# 1. SKILL PROFILE: who you are, what you know, what you want"
Enter
Type "skillpath profile create alex --years 6"
Enter
Wait
Type "skillpath skill add TypeScript --level 4 --years 5"
Enter
Wait
Type "skillpath skill add react --level 4 --years 4"
Enter
Wait
Type "skillpath skill add SQL --level 2"
Enter
Wait
Type `skillpath goal set "backend developer in Go"`
Enter
Wait
Sleep 1s
Type "clear; skillpath profile"
Enter
Wait
Sleep 3s

# ---------- 2. Gap analysis ----------
Type "clear"
Enter
Type "# 2. GAP ANALYSIS: Claude reads the skill graph, your skills and your goal"
Enter
Type "skillpath gap"
Enter
Wait
Sleep 6s
Type "clear; # Not interested in Kubernetes yet, and I want GraphQL:"
Enter
Type "skillpath gap rm Kubernetes > /dev/null && skillpath gap add GraphQL --level 2"
Enter
Wait
Sleep 5s

# ---------- 3. Learning path ----------
Type "clear"
Enter
Type "# 3. LEARNING PATH: ordered steps, written for a TypeScript developer"
Enter
Type "skillpath path"
Enter
Wait
Sleep 8s

# ---------- 4. Progress check ----------
Type "clear"
Enter
Type "# 4. PROGRESS: finish a step, see what's next"
Enter
Type "skillpath done 1"
Enter
Wait
Sleep 5s
Type "clear; # ...and what happens when the path changes: a new goal"
Enter
Type `skillpath goal set "Go backend developer building AI features with RAG"`
Enter
Wait
Type "skillpath replan"
Enter
Wait
Sleep 9s

# ---------- 5. Agent feature, and when the LLM fails ----------
Type "clear"
Enter
Type "# 5. AGENT FEATURE: above, Claude personalised everything. Now make the LLM call fail:"
Enter
Type "skillpath gap --refresh --llm-timeout 1ms"
Enter
Wait
Sleep 5s
Type "# The command still works, says why, and uses the offline rules."
Enter
Sleep 3s
