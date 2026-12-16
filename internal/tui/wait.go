package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// pollInterval is how often the state is re-checked. A second is quick enough
// to feel instant and rare enough not to burn CPU.
const pollInterval = time.Second

// WaitForSteamClosed shows a waiting screen until the user closes Steam, and
// notices the moment it happens on its own.
//
// Steam reads shortcuts.vdf on startup and rewrites it from memory on exit, so
// a write into a running client is thrown away. Killing the process is not
// ours to do, which leaves waiting.
//
// running is called once a second and returns the state and the pid.
func WaitForSteamClosed(running func() (bool, int)) error {
	ok, pid := running()
	if !ok {
		return nil
	}

	out, err := tea.NewProgram(waitModel{running: running, pid: pid}).Run()
	if err != nil {
		return err
	}
	if out.(waitModel).canceled {
		return ErrCanceled
	}
	return nil
}

type waitModel struct {
	running  func() (bool, int)
	pid      int
	frame    int
	canceled bool
}

type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m waitModel) Init() tea.Cmd { return tick() }

func (m waitModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		ok, pid := m.running()
		if !ok {
			return m, tea.Quit
		}
		m.pid = pid
		m.frame++
		return m, tick()

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.canceled = true
			return m, tea.Quit
		case "enter":
			// Enter means "I closed it, check now" without waiting for the tick.
			if ok, pid := m.running(); ok {
				m.pid = pid
				return m, nil
			}
			return m, tea.Quit
		}
	}
	return m, nil
}

// A dot spinner: the animation shows the check is running rather than hung.
var spinnerFrames = []string{"   ", ".  ", ".. ", "..."}

func (m waitModel) View() tea.View {
	var b strings.Builder

	b.WriteString(styleTitle.Render("Steam is running"))
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "  Close Steam completely — through its Exit menu, not to the tray.\n")
	fmt.Fprintf(&b, "  %s\n\n", styleDim.Render(fmt.Sprintf("process %d", m.pid)))
	fmt.Fprintf(&b, "  %s\n", styleLabel.Render("Steam reads shortcuts.vdf on startup and rewrites it from memory"))
	fmt.Fprintf(&b, "  %s\n", styleLabel.Render("on exit, so anything written into a running client is lost."))
	fmt.Fprintf(&b, "\n  waiting%s\n", styleFocus.Render(spinnerFrames[m.frame%len(spinnerFrames)]))

	b.WriteString("\n")
	b.WriteString(styleHint.Render("  continues on its own · Enter check now · Esc cancel"))
	b.WriteString("\n")
	return tea.NewView(b.String())
}
