package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/sergeyslonimsky/gamedrop/internal/slug"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// ErrCanceled reports that the user closed a screen without choosing anything.
var ErrCanceled = errors.New("tui: cancelled by the user")

// FormInput is what the settings form should show.
type FormInput struct {
	// Name is the suggested game name, read from the installer's resources. It
	// may be empty, in which case the user types their own.
	Name string
	// Libraries are the Steam libraries. The selector row only appears when
	// there is more than one.
	Libraries []steam.Library
	// Protons are the available builds; the first counts as a sensible default.
	Protons []steam.Proton
	// FixedDir means the directory is already decided and cannot be changed
	// (the `add` flow: the game lives where it lives). The library and
	// directory rows are then hidden — asking about something that cannot be
	// changed is pointless.
	FixedDir string
}

// FormResult is what the user chose.
type FormResult struct {
	Name       string
	Library    steam.Library
	InstallDir string
	Proton     steam.Proton
}

// RunForm shows the settings form and waits for confirmation.
func RunForm(in FormInput) (FormResult, error) {
	if len(in.Protons) == 0 {
		return FormResult{}, errors.New("tui: no Proton builds")
	}
	if len(in.Libraries) == 0 {
		return FormResult{}, errors.New("tui: no Steam libraries")
	}

	out, err := tea.NewProgram(newFormModel(in)).Run()
	if err != nil {
		return FormResult{}, err
	}
	final := out.(formModel)
	if final.canceled {
		return FormResult{}, ErrCanceled
	}
	return final.result(), nil
}

type formField int

const (
	fieldName formField = iota
	fieldLibrary
	fieldDir
	fieldProton
	fieldCount
)

type formModel struct {
	in FormInput

	focus   formField
	name    textinput.Model
	dir     textinput.Model
	library int
	proton  int

	// dirEdited records that the user has changed the directory by hand. From
	// then on it stops following the name: losing typed input is worse than
	// showing an inconsistent pair.
	dirEdited bool

	err      string
	canceled bool
}

func newFormModel(in FormInput) formModel {
	name := textinput.New()
	name.Prompt = ""
	name.SetValue(in.Name)
	name.CursorEnd()
	name.Focus()

	dir := textinput.New()
	dir.Prompt = ""
	dir.SetValue(suggestDir(in.Name))

	return formModel{in: in, name: name, dir: dir}
}

// suggestDir fills the directory with a slug of the name. The error is
// swallowed: an empty directory field is something the user can fill in, and
// complaining halfway through typing a name would be unhelpful.
func suggestDir(name string) string {
	s, err := slug.Make(name)
	if err != nil {
		return ""
	}
	return s
}

func (m formModel) Init() tea.Cmd { return textinput.Blink }

// visible reports whether a row is shown. The library selector is hidden when
// there is only one library: a question with one answer is not a question.
func (m formModel) visible(f formField) bool {
	if m.in.FixedDir != "" && (f == fieldLibrary || f == fieldDir) {
		return false
	}
	return f != fieldLibrary || len(m.in.Libraries) > 1
}

func (m formModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}

	switch key.String() {
	case "ctrl+c", "esc":
		m.canceled = true
		return m, tea.Quit

	case "enter":
		if problem := m.validate(); problem != "" {
			m.err = problem
			return m, nil
		}
		return m, tea.Quit

	case "tab", "down":
		m.err = ""
		return m.moveFocus(1), nil

	case "shift+tab", "up":
		m.err = ""
		return m.moveFocus(-1), nil

	case "left", "right":
		// Left and right change the value only on selector rows; in text fields
		// they move the cursor, as one would expect.
		step := 1
		if key.Code == tea.KeyLeft {
			step = -1
		}
		switch m.focus {
		case fieldLibrary:
			m.library = wrap(m.library+step, len(m.in.Libraries))
			return m, nil
		case fieldProton:
			m.proton = wrap(m.proton+step, len(m.in.Protons))
			return m, nil
		}
	}

	var cmd tea.Cmd
	switch m.focus {
	case fieldName:
		before := m.name.Value()
		m.name, cmd = m.name.Update(msg)
		// The directory follows the name until the user touches it themselves.
		if !m.dirEdited && m.name.Value() != before {
			m.dir.SetValue(suggestDir(m.name.Value()))
		}
	case fieldDir:
		before := m.dir.Value()
		m.dir, cmd = m.dir.Update(msg)
		if m.dir.Value() != before {
			m.dirEdited = true
		}
	}
	m.err = ""
	return m, cmd
}

func (m formModel) moveFocus(step int) formModel {
	for i := 0; i < int(fieldCount); i++ {
		m.focus = formField(wrap(int(m.focus)+step, int(fieldCount)))
		if m.visible(m.focus) {
			break
		}
	}

	m.name.Blur()
	m.dir.Blur()
	switch m.focus {
	case fieldName:
		m.name.Focus()
	case fieldDir:
		m.dir.Focus()
	}
	return m
}

func (m formModel) validate() string {
	if strings.TrimSpace(m.name.Value()) == "" {
		return "the game name cannot be empty"
	}
	if m.in.FixedDir != "" {
		return ""
	}
	dir := strings.TrimSpace(m.dir.Value())
	if dir == "" {
		return "the install directory cannot be empty"
	}
	if strings.ContainsAny(dir, `/\`) {
		return "the directory is a name inside steamapps/common, without slashes"
	}
	return ""
}

func (m formModel) result() FormResult {
	lib := m.in.Libraries[m.library]
	res := FormResult{
		Name:    strings.TrimSpace(m.name.Value()),
		Library: lib,
		Proton:  m.in.Protons[m.proton],
	}
	if m.in.FixedDir != "" {
		res.InstallDir = m.in.FixedDir
		return res
	}
	res.InstallDir = filepath.Join(lib.Common(), strings.TrimSpace(m.dir.Value()))
	return res
}

func (m formModel) View() tea.View {
	var b strings.Builder

	title := "Install a game into Steam"
	if m.in.FixedDir != "" {
		title = "Add a game to Steam"
	}
	b.WriteString(styleTitle.Render(title))
	b.WriteString("\n\n")

	row := func(f formField, label, value string) {
		if !m.visible(f) {
			return
		}
		fmt.Fprintf(&b, "%s %s %s\n",
			cursor(m.focus == f),
			styleLabel.Render(fmt.Sprintf("%-18s", label)),
			value)
	}

	row(fieldName, "Game name", m.fieldView(fieldName, m.name.View()))

	if len(m.in.Libraries) > 1 {
		lib := m.in.Libraries[m.library]
		label := lib.Path
		if lib.Label != "" {
			label += " " + styleDim.Render("("+lib.Label+")")
		}
		row(fieldLibrary, "Steam library", m.selectView(fieldLibrary, label, m.library, len(m.in.Libraries)))
	}

	row(fieldDir, "Install directory", m.fieldView(fieldDir, m.dir.View()))
	row(fieldProton, "Proton", m.selectView(fieldProton, m.in.Protons[m.proton].Display, m.proton, len(m.in.Protons)))

	// The full path in one piece, so it is obvious where the game will land and
	// that it sits beside the other Steam games rather than somewhere random.
	label := "Full path"
	if m.in.FixedDir != "" {
		label = "Game directory"
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "  %s   %s\n",
		styleLabel.Render(fmt.Sprintf("%-18s", label)),
		styleDim.Render(m.result().InstallDir))

	if m.err != "" {
		fmt.Fprintf(&b, "\n  %s\n", styleError.Render("✗ "+m.err))
	}

	b.WriteString("\n")
	action := "install"
	if m.in.FixedDir != "" {
		action = "add"
	}
	b.WriteString(styleHint.Render("  ↑↓ field · ←→ choose · Enter " + action + " · Esc cancel"))
	b.WriteString("\n")
	return tea.NewView(b.String())
}

// fieldView adds a two-character gutter, the same width the arrows occupy on
// selector rows. Without it the values of text fields and selector rows sit in
// different columns.
func (m formModel) fieldView(f formField, view string) string {
	if m.focus == f {
		return "  " + view
	}
	return "  " + styleValue.Render(view)
}

func (m formModel) selectView(f formField, value string, idx, total int) string {
	if total == 1 {
		return "  " + styleValue.Render(value)
	}
	counter := styleDim.Render(fmt.Sprintf(" [%d/%d]", idx+1, total))
	if m.focus == f {
		return styleFocus.Render("‹ ") + value + styleFocus.Render(" ›") + counter
	}
	return "  " + value + "  " + counter
}

func wrap(i, n int) int {
	if n <= 0 {
		return 0
	}
	return ((i % n) + n) % n
}
