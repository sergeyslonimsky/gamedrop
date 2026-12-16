// Package tui holds the interactive screens.
//
// Deliberately not one full-screen application but two separate screens, placed
// where interaction is unavoidable: the settings form and the choice of game
// exe. Everything between them is ordinary sequential output.
//
// The reason is that the middle of the flow is an external GUI installer that
// runs for minutes and pours umu's and Proton's output into the terminal. A
// full-screen TUI on the alternate buffer would either hide that output from
// the user or demand juggling tea.ExecProcess. A linear wizard needs neither.
package tui

import "charm.land/lipgloss/v2"

// The palette sticks to ANSI terminal colours rather than specific RGB values:
// the user has a theme, and fitting into it matters more than insisting on ours.
var (
	styleTitle = lipgloss.NewStyle().Bold(true)
	styleLabel = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	styleValue = lipgloss.NewStyle()
	styleFocus = lipgloss.NewStyle().Foreground(lipgloss.Color("6")).Bold(true)
	styleHint  = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Italic(true)
	styleError = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	styleDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

// cursor marks the selected row. A space stands in for it otherwise, so rows do
// not jump sideways as the selection moves.
func cursor(active bool) string {
	if active {
		return styleFocus.Render("›")
	}
	return " "
}
