package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// PickOne shows a plain list under a question and returns the chosen index.
func PickOne(question string, items []string) (int, error) {
	if len(items) == 0 {
		return 0, ErrCanceled
	}
	out, err := tea.NewProgram(choiceModel{question: question, items: items}).Run()
	if err != nil {
		return 0, err
	}
	final := out.(choiceModel)
	if final.canceled {
		return 0, ErrCanceled
	}
	return final.idx, nil
}

type choiceModel struct {
	question string
	items    []string
	idx      int
	offset   int
	canceled bool
}

func (m choiceModel) Init() tea.Cmd { return nil }

func (m choiceModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	switch key.String() {
	case "ctrl+c", "esc", "q":
		m.canceled = true
		return m, tea.Quit
	case "enter":
		return m, tea.Quit
	case "up", "k":
		m.idx = wrap(m.idx-1, len(m.items))
	case "down", "j":
		m.idx = wrap(m.idx+1, len(m.items))
	}

	switch {
	case m.idx < m.offset:
		m.offset = m.idx
	case m.idx >= m.offset+maxRows:
		m.offset = m.idx - maxRows + 1
	}
	return m, nil
}

func (m choiceModel) View() tea.View {
	var b strings.Builder

	b.WriteString(styleTitle.Render(m.question))
	b.WriteString("\n\n")

	end := min(m.offset+maxRows, len(m.items))
	for i := m.offset; i < end; i++ {
		item := Truncate(m.items[i], 70)
		if i == m.idx {
			item = styleFocus.Render(item)
		}
		fmt.Fprintf(&b, "%s%s\n", cursor(i == m.idx), item)
	}
	if end < len(m.items) {
		fmt.Fprintf(&b, "  %s\n", styleDim.Render(fmt.Sprintf("…%d more", len(m.items)-end)))
	}

	b.WriteString("\n")
	b.WriteString(styleHint.Render("  ↑↓ choose · Enter confirm · Esc cancel"))
	b.WriteString("\n")
	return tea.NewView(b.String())
}
