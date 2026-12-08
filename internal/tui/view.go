package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/elzaresen/skillpath-go/internal/planner"
	"github.com/elzaresen/skillpath-go/internal/service"
)

const (
	headerHeight = 3 // tabs line, goal line, blank
	footerHeight = 4 // input/status, help
	detailHeight = 7 // path screen detail panel
)

// layout resizes the widgets to the window.
func (m *Model) layout() {
	w := max(m.width-4, 40)
	body := max(m.height-headerHeight-footerHeight-2, 5)
	if m.help.ShowAll {
		body -= 2
	}

	m.skillTable.SetColumns([]table.Column{{Title: "Skill", Width: 22}, {Title: "Level", Width: 18}, {Title: "Years", Width: 6}})
	m.skillTable.SetWidth(22 + 18 + 6 + 6)
	m.skillTable.SetHeight(fit(len(m.skills), body-2))

	why := max(w-22-10-10-8, 20)
	m.gapTable.SetColumns([]table.Column{
		{Title: "Skill", Width: 20}, {Title: "You", Width: 9}, {Title: "Needed", Width: 9}, {Title: "Why", Width: why},
	})
	m.gapTable.SetWidth(w)
	m.gapTable.SetHeight(fit(len(m.gaps), body))

	title := max(w-4-5-8-10, 20)
	m.pathTable.SetColumns([]table.Column{
		{Title: "", Width: 2}, {Title: "#", Width: 3}, {Title: "Step", Width: title}, {Title: "Hours", Width: 6},
	})
	m.pathTable.SetWidth(w)
	// Progress bar and blank line, then the replan summary, then the table and
	// the detail panel share what is left.
	room := body - 2 - detailHeight
	if d := m.diffBlock(); d != "" {
		room -= lipgloss.Height(d) + 1
	}
	m.pathTable.SetHeight(fit(len(m.steps), max(room, 4)))
	m.progress.SetWidth(min(w/2, 50))
	m.input.SetWidth(w - 6)
	m.help.SetWidth(w)
}

// fit returns the height of a table showing n rows (plus its header), capped
// at most lines.
func fit(n, most int) int {
	return min(n+2, most)
}

// diffBlock is the replan summary, wrapped to the window.
func (m Model) diffBlock() string {
	if len(m.diff) == 0 {
		return ""
	}
	w := max(m.width-4, 40)
	lines := make([]string, len(m.diff))
	for i, l := range m.diff {
		lines[i] = lipgloss.Wrap(l, w, ", ")
	}
	return strings.Join(lines, "\n")
}

// refreshTables copies the data into the table rows.
func (m *Model) refreshTables() {
	g := m.svc.Graph
	rows := make([]table.Row, 0, len(m.skills))
	for _, s := range m.skills {
		rows = append(rows, table.Row{g.Name(s.SkillID), levelBar(s.Level), fmt.Sprintf("%.1f", s.Years)})
	}
	m.skillTable.SetRows(rows)

	rows = rows[:0:0]
	for _, gp := range m.gaps {
		why := gp.Reason
		if gp.Source == planner.SourceManual {
			why = "added by you"
		}
		rows = append(rows, table.Row{g.Name(gp.SkillID), planner.LevelName(gp.Have), planner.LevelName(gp.Need), why})
	}
	m.gapTable.SetRows(rows)

	rows = rows[:0:0]
	next, hasNext := planner.NextStep(m.steps)
	for _, s := range m.steps {
		mark := "○"
		switch {
		case s.Status == planner.StepDone:
			mark = "✓"
		case hasNext && s.ID == next.ID:
			mark = "→"
		}
		rows = append(rows, table.Row{mark, fmt.Sprint(s.Position), s.Title, fmt.Sprintf("~%dh", s.Hours)})
	}
	m.pathTable.SetRows(rows)
	m.layout()
}

func levelBar(l int) string {
	l = min(max(l, 0), planner.MaxLevel)
	return strings.Repeat("●", l) + strings.Repeat("○", planner.MaxLevel-l) + " " + planner.LevelName(l)
}

// View renders the whole screen.
func (m Model) View() tea.View {
	var body string
	switch {
	case !m.hasProfile:
		body = panelStyle.Render(titleStyle.Render("skillpath") + "\n\n" +
			textStyle.Render("Build a learning path from the skills you have to the goal you want.") + "\n" +
			mutedStyle.Render("Type your name below to create a profile."))
	case m.screen == screenProfile:
		body = m.viewProfile()
	case m.screen == screenGap:
		body = m.viewGap()
	case m.screen == screenPath:
		body = m.viewPath()
	}

	page := lipgloss.JoinVertical(lipgloss.Left,
		m.viewHeader(),
		"",
		body,
		"",
		m.viewFooter(),
	)
	v := tea.NewView(lipgloss.NewStyle().Padding(1, 2).Render(page))
	v.AltScreen = true
	v.WindowTitle = "skillpath"
	return v
}

func (m Model) viewHeader() string {
	tabs := []string{logoStyle.Render("skillpath")}
	for s := screen(0); s < screenCount; s++ {
		style := tabStyle
		if s == m.screen {
			style = activeTabStyle
		}
		tabs = append(tabs, style.Render(fmt.Sprintf("%d %s", s+1, s.title())))
	}
	line := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)
	if !m.hasProfile {
		return line
	}
	goal := mutedStyle.Render("no goal yet")
	if !m.profile.Goal.IsZero() {
		goal = textStyle.Render(m.profile.Goal.Text) + mutedStyle.Render(" ["+string(m.profile.Goal.Kind)+"]")
	}
	return line + "\n" + mutedStyle.Render(m.profile.Name+" → ") + goal
}

func (m Model) viewProfile() string {
	info := lipgloss.JoinVertical(lipgloss.Left,
		titleStyle.Render(m.profile.Name),
		mutedStyle.Render(fmt.Sprintf("%.1f years of experience", m.profile.YearsExperience)),
		"",
		mutedStyle.Render("Goal"),
		textStyle.Render(goalOrNone(m.profile.Goal)),
		"",
		mutedStyle.Render("Skills"),
		textStyle.Render(fmt.Sprintf("%d in your profile", len(m.skills))),
	)
	left := panelStyle.Width(34).Render(info)
	skills := m.skillTable.View()
	if len(m.skills) == 0 {
		skills = mutedStyle.Render("No skills yet. Press a to add one, e.g. \"TypeScript 4\".")
	}
	right := panelStyle.Render(titleStyle.Render("Your skills") + "\n" + skills)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
}

func (m Model) viewGap() string {
	switch {
	case m.profile.Goal.IsZero():
		return mutedStyle.Render("Set a goal first: go to Profile and press g.")
	case !m.analysed:
		return mutedStyle.Render("No analysis yet. Press r and Claude will compare your skills with your goal.")
	case len(m.gaps) == 0:
		return goodStyle.Render("Nothing missing: your profile already covers this goal.")
	}
	return m.gapTable.View()
}

func (m Model) viewPath() string {
	if len(m.steps) == 0 {
		return mutedStyle.Render("No path yet. Press p to build one from your gap analysis.")
	}
	done, total, doneHours, totalHours := service.Progress(m.steps)
	pct := 0.0
	if totalHours > 0 {
		pct = float64(doneHours) / float64(totalHours)
	}
	header := lipgloss.JoinHorizontal(lipgloss.Center,
		m.progress.ViewAs(pct),
		mutedStyle.Render(fmt.Sprintf("  %d/%d steps · %d/%d hours", done, total, doneHours, totalHours)),
	)

	parts := []string{header, ""}
	if d := m.diffBlock(); d != "" {
		parts = append(parts, d, "")
	}
	parts = append(parts, m.pathTable.View(), m.viewStepDetail())
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m Model) viewStepDetail() string {
	st, ok := m.selectedStep()
	if !ok {
		return ""
	}
	w := max(m.width-6, 40)
	status := mutedStyle.Render("to do")
	if st.Status == planner.StepDone {
		status = goodStyle.Render("done " + st.DoneAt.Local().Format("Jan 2"))
	}
	source := mutedStyle.Render("offline rules")
	if st.Source == planner.SourceClaude {
		source = titleStyle.Render("✦ Claude")
	}
	head := fmt.Sprintf("%s  %s → %s  ·  %s  ·  %s",
		titleStyle.Render(m.svc.Graph.Name(st.SkillID)),
		planner.LevelName(st.FromLevel), planner.LevelName(st.TargetLevel), status, source)
	return panelStyle.Width(w).Render(head + "\n" + textStyle.Render(lipgloss.Wrap(st.Detail, w-4, " ")))
}

func (m Model) viewFooter() string {
	var top string
	switch {
	case m.input.Focused():
		top = inputStyle.Width(max(m.width-6, 40)).Render(m.input.View())
		if m.status != "" && m.statusKind == statusError {
			top += "\n" + badStyle.Render(m.status)
		}
	case m.busy != "":
		top = m.spinner.View() + " " + textStyle.Render(m.busy)
	default:
		style := map[statusKind]lipgloss.Style{
			statusInfo: mutedStyle, statusGood: goodStyle, statusWarn: warnStyle, statusError: badStyle,
		}[m.statusKind]
		top = style.Render(m.status)
	}
	return top + "\n" + m.help.View(m.helpFor())
}

func goalOrNone(g planner.Goal) string {
	if g.IsZero() {
		return "not set (press g)"
	}
	return g.Text
}
