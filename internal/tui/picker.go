package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sergeyslonimsky/gamedrop/internal/scan"
)

// maxRows is how many list rows to show at once. More would not help: if the
// main binary is not in the first dozen, the ranking has missed anyway.
const maxRows = 12

// PickExecutable shows the executables that were found and returns the chosen
// one.
//
// The list is hand-written rather than built on bubbles/list: that component
// brings filtering, pagination and delegates, and this is a dozen rows with one
// action.
func PickExecutable(found []scan.Executable) (scan.Executable, error) {
	if len(found) == 0 {
		return scan.Executable{}, ErrCanceled
	}
	if len(found) == 1 {
		// A choice between one option is not a choice.
		return found[0], nil
	}

	out, err := tea.NewProgram(pickerModel{items: found}).Run()
	if err != nil {
		return scan.Executable{}, err
	}
	final := out.(pickerModel)
	if final.canceled {
		return scan.Executable{}, ErrCanceled
	}
	return final.items[final.idx], nil
}

type pickerModel struct {
	items    []scan.Executable
	idx      int
	offset   int
	canceled bool
}

func (m pickerModel) Init() tea.Cmd { return nil }

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
	case "home":
		m.idx = 0
	case "end":
		m.idx = len(m.items) - 1
	}

	// Keep the selected row inside the scroll window.
	switch {
	case m.idx < m.offset:
		m.offset = m.idx
	case m.idx >= m.offset+maxRows:
		m.offset = m.idx - maxRows + 1
	}
	return m, nil
}

func (m pickerModel) View() tea.View {
	var b strings.Builder

	b.WriteString(styleTitle.Render("Which file launches the game?"))
	b.WriteString("\n")
	b.WriteString(styleHint.Render("  the largest one usually is; support programs are marked with a dot"))
	b.WriteString("\n\n")

	end := min(m.offset+maxRows, len(m.items))
	for i := m.offset; i < end; i++ {
		e := m.items[i]

		mark := " "
		if e.Junk {
			mark = styleDim.Render("·")
		}

		name := e.Rel
		if i == m.idx {
			name = styleFocus.Render(name)
		} else if e.Junk {
			name = styleDim.Render(name)
		}

		fmt.Fprintf(&b, "%s %s %-46s %s\n",
			cursor(i == m.idx), mark, name,
			styleDim.Render(fmt.Sprintf("%8.1f MB", float64(e.Size)/(1<<20))))
	}

	if end < len(m.items) {
		fmt.Fprintf(&b, "  %s\n", styleDim.Render(fmt.Sprintf("…%d more", len(m.items)-end)))
	}

	b.WriteString("\n")
	b.WriteString(styleHint.Render("  ↑↓ choose · Enter confirm · Esc type a path instead"))
	b.WriteString("\n")
	return tea.NewView(b.String())
}

// Confirm is a plain yes/no question.
func Confirm(question string) (bool, error) {
	out, err := tea.NewProgram(confirmModel{question: question}).Run()
	if err != nil {
		return false, err
	}
	return out.(confirmModel).yes, nil
}

type confirmModel struct {
	question string
	yes      bool
}

func (m confirmModel) Init() tea.Cmd { return nil }

func (m confirmModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "ctrl+c", "esc":
		return m, tea.Quit
	case "enter":
		m.yes = true
		return m, tea.Quit
	}
	// Text rather than String: a shifted letter arrives as "Y", and the answer
	// should not depend on Caps Lock.
	switch strings.ToLower(key.Text) {
	case "y":
		m.yes = true
		return m, tea.Quit
	case "n", "q":
		return m, tea.Quit
	}
	return m, nil
}

func (m confirmModel) View() tea.View {
	return tea.NewView(fmt.Sprintf("\n  %s\n\n%s\n",
		m.question,
		styleHint.Render("  Enter yes · Esc no")))
}
