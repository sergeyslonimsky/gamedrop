package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// GameChoice is one row in the game picker.
type GameChoice struct {
	// Name is the shortcut's AppName.
	Name string
	// AppID is shown because it is what the user sees in compatdata and in
	// protontricks, and because two games can share a name.
	AppID uint32
	// Exe is the executable the shortcut currently points at, relative to the
	// game directory when possible.
	Exe string
	// Managed marks the games gamedrop installed, the same dot `list` prints.
	Managed bool
	// Missing marks a shortcut whose executable is no longer there — usually
	// exactly the shortcut the user came here to fix.
	Missing bool
}

// PickGame shows the shortcuts and returns the index of the chosen one.
func PickGame(games []GameChoice) (int, error) {
	if len(games) == 0 {
		return 0, ErrCanceled
	}

	out, err := tea.NewProgram(gamesModel{items: games}).Run()
	if err != nil {
		return 0, err
	}
	final := out.(gamesModel)
	if final.canceled {
		return 0, ErrCanceled
	}
	return final.idx, nil
}

type gamesModel struct {
	items    []GameChoice
	idx      int
	offset   int
	canceled bool
}

func (m gamesModel) Init() tea.Cmd { return nil }

func (m gamesModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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

	switch {
	case m.idx < m.offset:
		m.offset = m.idx
	case m.idx >= m.offset+maxRows:
		m.offset = m.idx - maxRows + 1
	}
	return m, nil
}

func (m gamesModel) View() tea.View {
	var b strings.Builder

	b.WriteString(styleTitle.Render("Which game?"))
	b.WriteString("\n")
	b.WriteString(styleHint.Render("  • marks the games gamedrop installed · ! marks a missing executable"))
	b.WriteString("\n\n")

	end := min(m.offset+maxRows, len(m.items))
	for i := m.offset; i < end; i++ {
		g := m.items[i]

		mark := " "
		if g.Managed {
			mark = styleDim.Render("•")
		}
		state := " "
		if g.Missing {
			state = styleError.Render("!")
		}

		name := fmt.Sprintf("%-28s", Truncate(g.Name, 28))
		if i == m.idx {
			name = styleFocus.Render(name)
		}

		fmt.Fprintf(&b, "%s%s%s %s %s %s\n",
			cursor(i == m.idx), state, mark,
			name,
			styleDim.Render(fmt.Sprintf("%-11d", g.AppID)),
			styleDim.Render(Truncate(g.Exe, 40)))
	}

	if end < len(m.items) {
		fmt.Fprintf(&b, "  %s\n", styleDim.Render(fmt.Sprintf("…%d more", len(m.items)-end)))
	}

	b.WriteString("\n")
	b.WriteString(styleHint.Render("  ↑↓ choose · Enter confirm · Esc cancel"))
	b.WriteString("\n")
	return tea.NewView(b.String())
}

// Truncate cuts s to n runes, marking the cut with an ellipsis.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
