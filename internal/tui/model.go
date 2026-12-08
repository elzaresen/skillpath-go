// Package tui is an interactive terminal UI for skillpath, built with Bubble
// Tea and Bubbles. It uses the same service layer as the command line.
package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/table"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/service"
)

type screen int

const (
	screenProfile screen = iota
	screenGap
	screenPath
	screenCount
)

func (s screen) title() string {
	return [...]string{"Profile", "Gap analysis", "Learning path"}[s]
}

// inputPurpose says what the text input is collecting.
type inputPurpose int

const (
	inputNone inputPurpose = iota
	inputCreateProfile
	inputAddSkill
	inputSetGoal
	inputAddGap
)

type statusKind int

const (
	statusInfo statusKind = iota
	statusGood
	statusWarn
	statusError
)

// Model is the root Bubble Tea model.
type Model struct {
	ctx         context.Context
	svc         *service.Service
	profileName string // --profile, or "" for the active one

	width, height int
	screen        screen
	keys          keyMap
	help          help.Model

	// data
	hasProfile bool
	profile    planner.Profile
	skills     []planner.SkillLevel
	gaps       []planner.Gap
	analysed   bool
	steps      []planner.Step
	diff       []string // last replan summary, shown on the path screen

	// widgets
	skillTable, gapTable, pathTable table.Model
	spinner                         spinner.Model
	progress                        progress.Model
	input                           textinput.Model
	purpose                         inputPurpose

	busy       string // what we're waiting for; "" when idle
	status     string
	statusKind statusKind
}

// New builds the UI for the given profile name ("" = active profile).
func New(ctx context.Context, svc *service.Service, profileName string) Model {
	newTable := func(focused bool) table.Model {
		t := table.New(table.WithFocused(focused), table.WithStyles(tableStyles()))
		return t
	}
	in := textinput.New()
	in.Prompt = "› "
	in.CharLimit = 120

	return Model{
		ctx:         ctx,
		svc:         svc,
		profileName: profileName,
		keys:        newKeyMap(),
		help:        help.New(),
		skillTable:  newTable(true),
		gapTable:    newTable(true),
		pathTable:   newTable(true),
		spinner:     spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(titleStyle)),
		progress:    progress.New(progress.WithDefaultBlend(), progress.WithWidth(40)),
		input:       in,
		width:       100,
		height:      30,
	}
}

// Init loads data and starts the spinner.
func (m Model) Init() tea.Cmd {
	return tea.Batch(load(m.ctx, m.svc, m.profileName), m.spinner.Tick)
}

// Update handles keys, window size, and results of background work.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case loadedMsg:
		return m.onLoaded(msg)

	case analysedMsg:
		m.busy = ""
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		m.gaps, m.analysed = msg.gaps, true
		m.setNotices(msg.notices, fmt.Sprintf("%d skills missing for your goal.", len(msg.gaps)))
		m.refreshTables()
		return m, nil

	case replannedMsg:
		m.busy = ""
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		m.steps = msg.res.Steps
		m.diff = m.diffLines(msg.res)
		m.setNotices(msg.notices, "Path updated. Completed steps are kept.")
		// The gap may have been recomputed too.
		return m, load(m.ctx, m.svc, m.profileName)

	case doneMsg:
		m.busy = ""
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		next := "Path complete. Set a new goal on the Profile screen."
		if st, ok := planner.NextStep(m.stepsAfterDone(msg.step)); ok {
			next = "Next: " + st.Title
		}
		m.setStatus(statusGood, fmt.Sprintf("✓ %s is now %s. %s",
			m.svc.Graph.Name(msg.step.SkillID), planner.LevelName(msg.step.TargetLevel), next))
		return m, load(m.ctx, m.svc, m.profileName)

	case savedMsg:
		if msg.err != nil {
			return m.fail(msg.err), nil
		}
		m.setStatus(statusGood, msg.status)
		return m, load(m.ctx, m.svc, m.profileName)

	case tea.KeyPressMsg:
		if m.input.Focused() {
			return m.updateInput(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m Model) onLoaded(msg loadedMsg) (tea.Model, tea.Cmd) {
	if isNoProfile(msg.err) {
		m.hasProfile = false
		m.setStatus(statusInfo, "Welcome! Create a profile to start.")
		return m, m.ask(inputCreateProfile, "Your name", "")
	}
	if msg.err != nil {
		return m.fail(msg.err), nil
	}
	m.hasProfile = true
	m.profile, m.skills, m.gaps, m.analysed, m.steps = msg.profile, msg.skills, msg.gaps, msg.analysed, msg.steps
	m.refreshTables()
	if m.status == "" {
		m.setStatus(statusInfo, m.hint())
	}
	return m, nil
}

// hint suggests the next useful action based on what's filled in.
func (m Model) hint() string {
	switch {
	case len(m.skills) == 0:
		return "Add the skills you already have: press a."
	case m.profile.Goal.IsZero():
		return "Set a goal: press g (a role, a project or a stack)."
	case !m.analysed:
		return "Go to Gap analysis (tab) and press r to find what's missing."
	case len(m.steps) == 0:
		return "Go to Learning path (tab) and press p to build your path."
	}
	return "Pick a step on Learning path and press enter when it's done."
}

func (m Model) updateKeys(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := m.keys
	switch {
	case key.Matches(msg, k.Quit):
		return m, tea.Quit
	case key.Matches(msg, k.Help):
		m.help.ShowAll = !m.help.ShowAll
		m.layout()
		return m, nil
	case key.Matches(msg, k.NextTab):
		m.screen = (m.screen + 1) % screenCount
		return m, nil
	case key.Matches(msg, k.PrevTab):
		m.screen = (m.screen + screenCount - 1) % screenCount
		return m, nil
	}
	if m.busy != "" || !m.hasProfile {
		return m, nil // ignore actions while Claude is thinking
	}

	switch m.screen {
	case screenProfile:
		switch {
		case key.Matches(msg, k.AddSkill):
			return m, m.ask(inputAddSkill, "Skill and level 1-5, e.g. Docker 2", "")
		case key.Matches(msg, k.SetGoal):
			return m, m.ask(inputSetGoal, "Your goal, e.g. backend developer in Go", m.profile.Goal.Text)
		case key.Matches(msg, k.RemoveSkill):
			if s, ok := m.selectedSkill(); ok {
				name := m.svc.Graph.Name(s.SkillID)
				return m, save("Removed "+name+".", func() error {
					return m.svc.Store.RemoveSkill(m.ctx, m.profile.ID, s.SkillID)
				})
			}
		}
		var cmd tea.Cmd
		m.skillTable, cmd = m.skillTable.Update(msg)
		return m, cmd

	case screenGap:
		switch {
		case key.Matches(msg, k.Analyse):
			if m.profile.Goal.IsZero() {
				m.setStatus(statusWarn, "Set a goal first: Profile screen, press g.")
				return m, nil
			}
			m.busy = "Asking Claude which skills your goal needs…"
			return m, tea.Batch(analyse(m.ctx, m.svc, m.profile), m.spinner.Tick)
		case key.Matches(msg, k.AddGap):
			return m, m.ask(inputAddGap, "Skill to add to the gap and level, e.g. GraphQL 2", "")
		case key.Matches(msg, k.DropGap):
			if g, ok := m.selectedGap(); ok {
				name := m.svc.Graph.Name(g.SkillID)
				return m, save("Removed "+name+" from the gap. Replan on Learning path to apply it.", func() error {
					return m.svc.Store.SetOverride(m.ctx, m.profile.ID,
						planner.Override{SkillID: g.SkillID, Action: planner.OverrideRemove})
				})
			}
		}
		var cmd tea.Cmd
		m.gapTable, cmd = m.gapTable.Update(msg)
		return m, cmd

	case screenPath:
		switch {
		case key.Matches(msg, k.Replan):
			if m.profile.Goal.IsZero() {
				m.setStatus(statusWarn, "Set a goal first: Profile screen, press g.")
				return m, nil
			}
			m.busy = "Asking Claude to plan your path…"
			return m, tea.Batch(replan(m.ctx, m.svc, m.profile), m.spinner.Tick)
		case key.Matches(msg, k.Done):
			if st, ok := m.selectedStep(); ok {
				if st.Status == planner.StepDone {
					m.setStatus(statusWarn, "That step is already done.")
					return m, nil
				}
				m.busy = "Saving…"
				m.diff = nil
				return m, complete(m.ctx, m.svc, m.profile, st.Position)
			}
		}
		var cmd tea.Cmd
		m.pathTable, cmd = m.pathTable.Update(msg)
		return m, cmd
	}
	return m, nil
}

// ask focuses the text input for a purpose.
func (m *Model) ask(p inputPurpose, placeholder, value string) tea.Cmd {
	m.purpose = p
	m.input.Placeholder = placeholder
	m.input.SetValue(value)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m Model) updateInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Cancel):
		if m.purpose == inputCreateProfile {
			return m, tea.Quit // nothing to show without a profile
		}
		m.input.Blur()
		m.purpose = inputNone
		return m, nil
	case key.Matches(msg, m.keys.Submit):
		value := strings.TrimSpace(m.input.Value())
		if value == "" {
			return m, nil
		}
		cmd, err := m.submit(value)
		if err != nil {
			m.setStatus(statusError, err.Error())
			return m, nil // keep the input open to fix it
		}
		m.input.Blur()
		m.input.Reset()
		m.purpose = inputNone
		return m, cmd
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// submit validates the input and returns the command that saves it.
func (m Model) submit(value string) (tea.Cmd, error) {
	ctx, svc, p := m.ctx, m.svc, m.profile
	switch m.purpose {
	case inputCreateProfile:
		return save("Profile created. Now add your skills: press a.", func() error {
			_, err := svc.Store.CreateProfile(ctx, value, 0)
			return err
		}), nil

	case inputAddSkill, inputAddGap:
		name, level, err := parseSkillLevel(value)
		if err != nil {
			return nil, err
		}
		s, err := svc.Graph.Find(name)
		if err != nil {
			return nil, fmt.Errorf("unknown skill %q (try the exact name from skills.json)", name)
		}
		if m.purpose == inputAddSkill {
			return save(fmt.Sprintf("%s added at %s.", s.Name, planner.LevelName(level)), func() error {
				return svc.Store.SetSkill(ctx, p.ID, planner.SkillLevel{SkillID: s.ID, Level: level})
			}), nil
		}
		return save(fmt.Sprintf("%s added to the gap. Replan on Learning path to apply it.", s.Name), func() error {
			return svc.Store.SetOverride(ctx, p.ID, planner.Override{SkillID: s.ID, Action: planner.OverrideAdd, Level: level})
		}), nil

	case inputSetGoal:
		goal := planner.Goal{Kind: svc.GoalKindFor(value), Text: value}
		return func() tea.Msg {
			hasPath, err := svc.SetGoal(ctx, &p, goal)
			status := "Goal set. Press r on Gap analysis to find what's missing."
			if hasPath {
				status = "Goal set. Press p on Learning path to replan; completed steps are kept."
			}
			return savedMsg{status: status, err: err}
		}, nil
	}
	return nil, nil
}

// parseSkillLevel reads "Docker 2" or "Docker"; the level defaults to 3.
func parseSkillLevel(s string) (string, int, error) {
	fields := strings.Fields(s)
	level := 3
	if n, err := strconv.Atoi(fields[len(fields)-1]); err == nil && len(fields) > 1 {
		if n < planner.MinLevel || n > planner.MaxLevel {
			return "", 0, fmt.Errorf("level must be 1 to 5")
		}
		level, fields = n, fields[:len(fields)-1]
	}
	return strings.Join(fields, " "), level, nil
}

func (m *Model) setStatus(k statusKind, s string) { m.statusKind, m.status = k, s }

func (m Model) fail(err error) Model {
	m.busy = ""
	m.setStatus(statusError, err.Error())
	return m
}

// setNotices turns advisor notices into the status line: a fallback warning
// wins over a success message.
func (m *Model) setNotices(notices []service.Notice, success string) {
	for _, n := range notices {
		if n.Fallback != nil {
			m.setStatus(statusWarn, fmt.Sprintf("⚠ Claude unavailable for the %s: %v. Used offline rules.", n.What, n.Fallback))
			return
		}
	}
	if len(notices) > 0 {
		success = "✦ Personalised by Claude. " + success
	}
	m.setStatus(statusGood, success)
}

// diffLines summarises a replan in a few lines, grouping skills by change.
// The first build of a path has nothing to compare with, so it returns nil.
func (m Model) diffLines(r service.Replanned) []string {
	d := r.Diff
	if len(d.Kept) == 0 && len(d.Done) == 0 && len(d.Removed) == 0 {
		return nil
	}
	if !d.Changed() {
		return []string{mutedStyle.Render("Path is up to date: nothing added or removed.")}
	}
	g := m.svc.Graph
	done := map[int]bool{}
	for _, s := range d.Done {
		done[s.SkillID] = true
	}
	var added, raised []string
	for _, s := range d.Added {
		name := g.Name(s.SkillID) + " → " + planner.LevelName(s.TargetLevel)
		if done[s.SkillID] {
			raised = append(raised, name)
		} else {
			added = append(added, name)
		}
	}
	removed := map[string][]string{}
	var reasons []string
	for _, s := range d.Removed {
		why, ok := r.RemovedWhy[s.SkillID]
		if !ok {
			why = "the goal doesn't need it"
		}
		if _, seen := removed[why]; !seen {
			reasons = append(reasons, why)
		}
		removed[why] = append(removed[why], g.Name(s.SkillID))
	}

	var out []string
	if len(added) > 0 {
		out = append(out, goodStyle.Render("+ added "+strings.Join(added, ", ")))
	}
	if len(raised) > 0 {
		out = append(out, goodStyle.Render("↑ raised "+strings.Join(raised, ", ")))
	}
	for _, why := range reasons {
		out = append(out, badStyle.Render("- removed "+strings.Join(removed[why], ", ")+" ("+why+")"))
	}
	out = append(out, mutedStyle.Render(fmt.Sprintf("= kept %d open, ✓ kept %d completed", len(d.Kept), len(d.Done))))
	return out
}

func (m Model) stepsAfterDone(done planner.Step) []planner.Step {
	out := make([]planner.Step, len(m.steps))
	copy(out, m.steps)
	for i := range out {
		if out[i].Position == done.Position {
			out[i].Status = planner.StepDone
		}
	}
	return out
}

func (m Model) selectedSkill() (planner.SkillLevel, bool) {
	i := m.skillTable.Cursor()
	if i < 0 || i >= len(m.skills) {
		return planner.SkillLevel{}, false
	}
	return m.skills[i], true
}

func (m Model) selectedGap() (planner.Gap, bool) {
	i := m.gapTable.Cursor()
	if i < 0 || i >= len(m.gaps) {
		return planner.Gap{}, false
	}
	return m.gaps[i], true
}

func (m Model) selectedStep() (planner.Step, bool) {
	i := m.pathTable.Cursor()
	if i < 0 || i >= len(m.steps) {
		return planner.Step{}, false
	}
	return m.steps[i], true
}

// Run starts the UI and blocks until the user quits.
func Run(ctx context.Context, svc *service.Service, profileName string) error {
	_, err := tea.NewProgram(New(ctx, svc, profileName), tea.WithContext(ctx)).Run()
	return err
}
