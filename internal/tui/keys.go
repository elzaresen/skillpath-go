package tui

import "charm.land/bubbles/v2/key"

// keyMap lists every binding; the help bar shows the ones that apply to the
// current screen.
type keyMap struct {
	NextTab, PrevTab, Quit, Help key.Binding
	// Profile screen
	AddSkill, RemoveSkill, SetGoal key.Binding
	// Gap screen
	Analyse, DropGap, AddGap key.Binding
	// Path screen
	Done, Replan key.Binding
	// Input mode
	Submit, Cancel key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		NextTab:     key.NewBinding(key.WithKeys("tab", "right", "l"), key.WithHelp("tab", "next screen")),
		PrevTab:     key.NewBinding(key.WithKeys("shift+tab", "left", "h"), key.WithHelp("shift+tab", "previous")),
		Quit:        key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
		Help:        key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more keys")),
		AddSkill:    key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add skill")),
		RemoveSkill: key.NewBinding(key.WithKeys("x", "delete", "backspace"), key.WithHelp("x", "remove skill")),
		SetGoal:     key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "set goal")),
		Analyse:     key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "analyse with Claude")),
		DropGap:     key.NewBinding(key.WithKeys("x", "delete", "backspace"), key.WithHelp("x", "not interested")),
		AddGap:      key.NewBinding(key.WithKeys("+", "a"), key.WithHelp("+", "add to gap")),
		Done:        key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter", "mark done")),
		Replan:      key.NewBinding(key.WithKeys("p", "r"), key.WithHelp("p", "build / replan")),
		Submit:      key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save")),
		Cancel:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
	}
}

// helpKeys adapts the key map to the bubbles help component for one screen.
type helpKeys struct {
	short []key.Binding
	full  [][]key.Binding
}

func (h helpKeys) ShortHelp() []key.Binding  { return h.short }
func (h helpKeys) FullHelp() [][]key.Binding { return h.full }

func (m Model) helpFor() helpKeys {
	k := m.keys
	if m.input.Focused() {
		return helpKeys{short: []key.Binding{k.Submit, k.Cancel}}
	}
	nav := []key.Binding{k.NextTab, k.PrevTab, k.Help, k.Quit}
	var actions []key.Binding
	switch m.screen {
	case screenProfile:
		actions = []key.Binding{k.AddSkill, k.RemoveSkill, k.SetGoal}
	case screenGap:
		actions = []key.Binding{k.Analyse, k.DropGap, k.AddGap}
	case screenPath:
		actions = []key.Binding{k.Done, k.Replan}
	}
	return helpKeys{short: append(actions, k.NextTab, k.Help, k.Quit), full: [][]key.Binding{actions, nav}}
}
