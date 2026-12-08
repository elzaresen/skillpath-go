package tui

import (
	"charm.land/bubbles/v2/table"
	"charm.land/lipgloss/v2"
)

var (
	colAccent = lipgloss.Color("#B48EFF")
	colGood   = lipgloss.Color("#7FD88F")
	colWarn   = lipgloss.Color("#F5C26B")
	colBad    = lipgloss.Color("#F27878")
	colMuted  = lipgloss.Color("#8A8FA3")
	colText   = lipgloss.Color("#E6E8EF")
	colPanel  = lipgloss.Color("#3B3F51")

	logoStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#1E1E2E")).
			Background(colAccent).Padding(0, 1)
	tabStyle       = lipgloss.NewStyle().Foreground(colMuted).Padding(0, 2)
	activeTabStyle = lipgloss.NewStyle().Foreground(colText).Bold(true).Padding(0, 2).
			Underline(true)
	mutedStyle = lipgloss.NewStyle().Foreground(colMuted)
	textStyle  = lipgloss.NewStyle().Foreground(colText)
	titleStyle = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	goodStyle  = lipgloss.NewStyle().Foreground(colGood)
	warnStyle  = lipgloss.NewStyle().Foreground(colWarn)
	badStyle   = lipgloss.NewStyle().Foreground(colBad)
	panelStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colPanel).
			Padding(0, 1)
	inputStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colAccent).
			Padding(0, 1)
)

func tableStyles() table.Styles {
	s := table.DefaultStyles()
	s.Header = s.Header.Foreground(colMuted).BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colPanel).BorderBottom(true)
	s.Selected = s.Selected.Foreground(lipgloss.Color("#1E1E2E")).Background(colAccent).Bold(true)
	return s
}
