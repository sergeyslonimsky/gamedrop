package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/sergeyslonimsky/gamedrop/internal/scan"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// bubbletea models are pure functions of messages, so they are exercised
// without a terminal: tea.KeyPressMsg values go straight into Update.
func send(m tea.Model, msgs ...tea.Msg) tea.Model {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

func key(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

var ctrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}

func runes(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: []rune(s)[0], Text: s}
}

func testInput() FormInput {
	return FormInput{
		Name:      "Torchlight II",
		Libraries: []steam.Library{{Path: "/steam"}},
		Protons: []steam.Proton{
			{Name: "proton_11", Display: "Proton 11.0"},
			{Name: "proton_9", Display: "Proton 9.0 (Beta)"},
		},
	}
}

func TestFormPrefillsFromVersionInfo(t *testing.T) {
	t.Parallel()

	m := newFormModel(testInput())
	if got := m.name.Value(); got != "Torchlight II" {
		t.Errorf("name %q", got)
	}
	// The directory is a slug of the name.
	if got := m.dir.Value(); got != "torchlight_ii" {
		t.Errorf("directory %q, want torchlight_ii", got)
	}
	if got := m.result().InstallDir; got != "/steam/steamapps/common/torchlight_ii" {
		t.Errorf("full path %q", got)
	}
}

// The directory follows the name until the user touches it.
func TestFormDirFollowsName(t *testing.T) {
	t.Parallel()

	m := send(newFormModel(FormInput{
		Libraries: []steam.Library{{Path: "/steam"}},
		Protons:   []steam.Proton{{Name: "proton_11"}},
	}), runes("Deus Ex"))

	if got := m.(formModel).dir.Value(); got != "deus_ex" {
		t.Errorf("directory %q, want deus_ex", got)
	}
}

// …and once the user has edited the directory by hand, the name stops
// overwriting it: losing typed input is worse than showing an inconsistent pair.
func TestFormDirStopsFollowingAfterManualEdit(t *testing.T) {
	t.Parallel()

	m := send(newFormModel(testInput()),
		key(tea.KeyDown),   // to the directory
		runes("_gog"),      // edit it by hand
		key(tea.KeyUp),     // back to the name
		runes(" Remaster"), // change the name
	)

	fm := m.(formModel)
	if !fm.dirEdited {
		t.Fatal("the manual edit was not recorded")
	}
	if got := fm.dir.Value(); got != "torchlight_ii_gog" {
		t.Errorf("directory %q — the typed value was overwritten by the name", got)
	}
}

func TestFormSelectProton(t *testing.T) {
	t.Parallel()

	m := newFormModel(testInput())
	// Down to the Proton row: there is one library, so its row is skipped.
	m = send(m, key(tea.KeyDown), key(tea.KeyDown)).(formModel)
	if m.focus != fieldProton {
		t.Fatalf("focus is on field %d, want Proton", m.focus)
	}

	if got := m.result().Proton.Name; got != "proton_11" {
		t.Errorf("default is %q, want proton_11", got)
	}
	m = send(m, key(tea.KeyRight)).(formModel)
	if got := m.result().Proton.Name; got != "proton_9" {
		t.Errorf("after → it is %q, want proton_9", got)
	}
	// The list wraps around.
	m = send(m, key(tea.KeyRight)).(formModel)
	if got := m.result().Proton.Name; got != "proton_11" {
		t.Errorf("the list does not wrap: %q", got)
	}
}

// The library row is hidden when there is one library: a question with one
// answer is not a question.
func TestFormHidesLibraryRowWhenSingle(t *testing.T) {
	t.Parallel()

	m := newFormModel(testInput())
	if m.visible(fieldLibrary) {
		t.Error("the library row is shown with a single library")
	}
	if strings.Contains(m.View().Content, "Steam library") {
		t.Error("the output contains the library row")
	}

	in := testInput()
	in.Libraries = append(in.Libraries, steam.Library{Path: "/sd", Label: "SD"})
	if !newFormModel(in).visible(fieldLibrary) {
		t.Error("the library row is hidden with two libraries")
	}
}

// The add flow: the directory is fixed, so neither it nor the library is asked
// about.
func TestFormFixedDir(t *testing.T) {
	t.Parallel()

	in := testInput()
	in.FixedDir = "/games/portable/Quake"
	m := newFormModel(in)

	if m.visible(fieldDir) || m.visible(fieldLibrary) {
		t.Error("the add flow shows the directory or library rows")
	}
	if got := m.result().InstallDir; got != "/games/portable/Quake" {
		t.Errorf("directory %q, want the fixed one", got)
	}
	if !strings.Contains(m.View().Content, "Add a game") {
		t.Error("the title did not switch to the add flow")
	}
	// An empty directory field must not block confirmation.
	if problem := m.validate(); problem != "" {
		t.Errorf("validation complains in the add flow: %s", problem)
	}
}

func TestFormValidation(t *testing.T) {
	t.Parallel()

	empty := newFormModel(FormInput{
		Libraries: []steam.Library{{Path: "/steam"}},
		Protons:   []steam.Proton{{Name: "proton_11"}},
	})
	if problem := empty.validate(); problem == "" {
		t.Error("an empty name was accepted")
	}

	// Enter on an invalid form shows the problem instead of closing.
	after := send(empty, key(tea.KeyEnter)).(formModel)
	if after.err == "" {
		t.Error("the error was not shown")
	}
	if after.canceled {
		t.Error("the form cancelled itself instead of showing the error")
	}

	// The directory is a name inside common, not a path.
	withSlash := newFormModel(testInput())
	withSlash.dir.SetValue("sub/dir")
	if problem := withSlash.validate(); problem == "" {
		t.Error("a directory with a slash was accepted")
	}
}

func TestFormCancel(t *testing.T) {
	t.Parallel()

	for _, k := range []tea.KeyPressMsg{key(tea.KeyEscape), ctrlC} {
		m := send(newFormModel(testInput()), k).(formModel)
		if !m.canceled {
			t.Errorf("key %v did not cancel the form", k)
		}
	}
}

func TestPickerNavigation(t *testing.T) {
	t.Parallel()

	items := []scan.Executable{
		{Rel: "Torchlight2.exe", Size: 46 << 20},
		{Rel: "ModLauncher.exe", Size: 1 << 20},
		{Rel: "unins000.exe", Size: 1 << 20, Junk: true},
	}
	m := pickerModel{items: items}

	if got := send(m, key(tea.KeyDown)).(pickerModel).idx; got != 1 {
		t.Errorf("after ↓ the index is %d", got)
	}
	// The list wraps both ways.
	if got := send(m, key(tea.KeyUp)).(pickerModel).idx; got != 2 {
		t.Errorf("after ↑ from the first row the index is %d, want 2", got)
	}
	// The vim keys work too.
	if got := send(m, runes("j"), runes("j")).(pickerModel).idx; got != 2 {
		t.Errorf("after jj the index is %d", got)
	}
	if got := send(m, key(tea.KeyEnd)).(pickerModel).idx; got != 2 {
		t.Errorf("after End the index is %d", got)
	}

	if m := send(m, key(tea.KeyEscape)).(pickerModel); !m.canceled {
		t.Error("Esc did not cancel the choice")
	}
	if m := send(m, key(tea.KeyEnter)).(pickerModel); m.canceled {
		t.Error("Enter cancelled the choice")
	}
}

// Junk is marked but stays selectable: hiding it is not an option, in case the
// launcher happens to be called setup.exe.
func TestPickerShowsJunkButKeepsItSelectable(t *testing.T) {
	t.Parallel()

	m := pickerModel{items: []scan.Executable{
		{Rel: "Game.exe", Size: 10 << 20},
		{Rel: "unins000.exe", Size: 1 << 20, Junk: true},
	}}
	if !strings.Contains(m.View().Content, "unins000.exe") {
		t.Error("a support program is hidden from the list")
	}
	if got := send(m, key(tea.KeyDown)).(pickerModel).idx; got != 1 {
		t.Error("a support program cannot be selected")
	}
}

// The scroll window keeps the selected row visible.
func TestPickerScrolls(t *testing.T) {
	t.Parallel()

	var items []scan.Executable
	for i := 0; i < maxRows+5; i++ {
		items = append(items, scan.Executable{Rel: "game.exe"})
	}
	m := pickerModel{items: items}
	for i := 0; i < maxRows+2; i++ {
		m = send(m, key(tea.KeyDown)).(pickerModel)
	}
	if m.idx < m.offset || m.idx >= m.offset+maxRows {
		t.Errorf("the selected row %d is outside the window [%d, %d)", m.idx, m.offset, m.offset+maxRows)
	}
}

func TestConfirm(t *testing.T) {
	t.Parallel()

	if m := send(confirmModel{}, key(tea.KeyEnter)).(confirmModel); !m.yes {
		t.Error("Enter did not confirm")
	}
	if m := send(confirmModel{}, runes("y")).(confirmModel); !m.yes {
		t.Error("y did not confirm")
	}
	if m := send(confirmModel{}, key(tea.KeyEscape)).(confirmModel); m.yes {
		t.Error("Esc confirmed")
	}
	if m := send(confirmModel{}, runes("n")).(confirmModel); m.yes {
		t.Error("n confirmed")
	}
}

// The waiting screen notices Steam closing on its own — the user has nothing to
// press.
func TestWaitScreenClosesWhenSteamExits(t *testing.T) {
	t.Parallel()

	running := true
	m := waitModel{running: func() (bool, int) { return running, 7515 }}

	// While Steam is alive a tick redraws the screen rather than ending it.
	next, cmd := m.Update(tickMsg{})
	if cmd == nil {
		t.Error("the screen stopped polling")
	}
	if next.(waitModel).frame == 0 {
		t.Error("the animation frame did not advance — the user will think it hung")
	}

	// Steam is gone, so the next tick ends the wait by itself.
	running = false
	if _, cmd = next.Update(tickMsg{}); cmd == nil {
		t.Fatal("the screen did not finish once Steam had closed")
	}
}

func TestWaitScreenEnterRechecksImmediately(t *testing.T) {
	t.Parallel()

	running := true
	m := waitModel{running: func() (bool, int) { return running, 7515 }}

	// Enter while Steam is alive does not end the wait: there is still waiting
	// to do.
	next, cmd := m.Update(key(tea.KeyEnter))
	if cmd != nil {
		t.Error("Enter ended the wait while Steam was still running")
	}
	if next.(waitModel).canceled {
		t.Error("Enter cancelled the operation")
	}

	running = false
	if _, cmd := next.Update(key(tea.KeyEnter)); cmd == nil {
		t.Error("Enter did not pick up that Steam had already closed")
	}
}

func TestWaitScreenCancel(t *testing.T) {
	t.Parallel()

	m := waitModel{running: func() (bool, int) { return true, 1 }}
	if next, _ := m.Update(key(tea.KeyEscape)); !next.(waitModel).canceled {
		t.Error("Esc did not cancel the wait")
	}
}

// When Steam is already closed the screen never appears.
func TestWaitReturnsImmediatelyWhenClosed(t *testing.T) {
	t.Parallel()

	if err := WaitForSteamClosed(func() (bool, int) { return false, 0 }); err != nil {
		t.Errorf("a closed Steam returned an error: %v", err)
	}
}
