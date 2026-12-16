package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

var sample = []shortcut.Shortcut{
	{AppID: 3776912264, Name: "Hotline Miami", ExePath: "/steam/common/hotline_miami/HotlineMiami_Original.exe"},
	{AppID: 2157762690, Name: "Dark Souls III", ExePath: "/games/DARK SOULS III/Game/DarkSoulsIII.exe"},
}

// Without a terminal the game has to be named: silently picking one for the
// user would repoint a shortcut they never meant to touch.
func TestChooseGameNeedsAnArgumentWithoutTerminal(t *testing.T) {
	t.Parallel()

	_, err := chooseGame(sample, "", opts{yes: true})
	if err == nil {
		t.Fatal("a game was chosen with no argument and no terminal")
	}
	if !strings.Contains(err.Error(), "appid") {
		t.Errorf("the error does not say how to name the game: %v", err)
	}
	if !strings.Contains(err.Error(), "-game") {
		t.Errorf("the error does not point at -game: %v", err)
	}
}

// Every command that acts on an existing game takes it the same way, through
// -game, and the old positional spelling gets told so instead of misreading.
func TestGameFlagEverywhere(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"remove", "set-exe", "patch"} {
		c, ok := lookupCommand(name)
		if !ok {
			t.Fatalf("no command %q", name)
		}
		fs := newFlagSet(name)
		c.bind(fs)
		if fs.Lookup("game") == nil {
			t.Errorf("%s has no -game flag", name)
		}
		if strings.Contains(c.usage, "<appid|name>") {
			t.Errorf("%s usage still takes the game positionally: %s", name, c.usage)
		}
	}

	for _, args := range [][]string{{"Hotline Miami"}, {"-prefix", "3776912264"}} {
		fs := newFlagSet("remove")
		new(removeOpts).bind(fs)
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		err := noArgs(fs)
		if err == nil || !strings.Contains(err.Error(), "-game") {
			t.Errorf("args %q: err = %v, want a pointer to -game", args, err)
		}
	}

	fs := newFlagSet("remove")
	var ro removeOpts
	ro.bind(fs)
	if err := fs.Parse([]string{"-all", "-game", "Torchlight II"}); err != nil {
		t.Fatal(err)
	}
	if err := noArgs(fs); err != nil || ro.game != "Torchlight II" {
		t.Errorf("game = %q, err = %v", ro.game, err)
	}
}

func TestChooseGameByArgument(t *testing.T) {
	t.Parallel()

	got, err := chooseGame(sample, "3776912264", opts{yes: true})
	if err != nil {
		t.Fatalf("by appid: %v", err)
	}
	if got.Name != "Hotline Miami" {
		t.Errorf("chose %q", got.Name)
	}

	got, err = chooseGame(sample, "dark souls", opts{yes: true})
	if err != nil {
		t.Fatalf("by name: %v", err)
	}
	if got.AppID != 2157762690 {
		t.Errorf("chose appid %d", got.AppID)
	}
}

// -exe wins over any listing, which is what makes the command scriptable.
func TestChooseExeHonoursFlag(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	want := filepath.Join(dir, "Game.exe")
	if err := writeFile(t, want); err != nil {
		t.Fatal(err)
	}

	got, err := chooseExe("/nowhere", want, opts{yes: true})
	if err != nil {
		t.Fatalf("chooseExe: %v", err)
	}
	if !samePath(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Pointing a shortcut at a file that is not there helps nobody; the flag is
// checked rather than trusted.
func TestChooseExeRejectsMissingFile(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "not-here.exe")
	if _, err := chooseExe("/nowhere", missing, opts{yes: true}); err == nil {
		t.Error("a nonexistent executable was accepted")
	}
}

// Without a terminal and without -exe there is nothing to choose with.
func TestChooseExeNeedsFlagWithoutTerminal(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := writeFile(t, filepath.Join(dir, "Game.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := chooseExe(dir, "", opts{yes: true}); err == nil {
		t.Error("an executable was chosen with no terminal and no -exe")
	}
}

func writeFile(t *testing.T, path string) error {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// On Fedora Atomic /home is a symlink to /var/home, so the same file reaches us
// spelled two ways: Steam stores the resolved form in shortcuts.vdf, while a
// path typed on the command line keeps whatever the shell expanded. Comparing
// the strings made set-exe rewrite the entry to the value it already held and
// warn about a directory change that never happened.
func TestSamePathSeesThroughSymlinks(t *testing.T) {
	t.Parallel()

	base := t.TempDir()
	real := filepath.Join(base, "var", "home", "user")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "home")
	if err := os.Symlink(filepath.Join(base, "var", "home"), link); err != nil {
		t.Fatal(err)
	}

	exe := filepath.Join(real, "Game.exe")
	if err := writeFile(t, exe); err != nil {
		t.Fatal(err)
	}
	viaLink := filepath.Join(link, "user", "Game.exe")

	if !samePath(exe, viaLink) {
		t.Errorf("samePath(%q, %q) = false; the two spell the same file", exe, viaLink)
	}
	if !samePath(exe, exe) {
		t.Error("a path is not equal to itself")
	}
	if samePath(exe, filepath.Join(real, "Other.exe")) {
		t.Error("two different files compared equal")
	}
	// Paths that do not exist fall back to a textual comparison rather than
	// reporting everything as equal.
	if samePath(filepath.Join(base, "nope-a"), filepath.Join(base, "nope-b")) {
		t.Error("two missing paths compared equal")
	}
}

// Under a Steam library the game's root is exact: one directory per game
// directly below steamapps/common. Starting from the executable's own directory
// would only ever show the contents of Binaries/ for a game like Borderlands.
func TestGameRootUnderSteamLibrary(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	common := filepath.Join(root, "steamapps", "common")
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}

	mk := func(rel string) string {
		p := filepath.Join(common, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := writeFile(t, p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	tests := []struct {
		name string
		exe  string
		want string
	}{
		{
			"executable at the game's root",
			mk("hotline_miami/HotlineGL.exe"),
			filepath.Join(common, "hotline_miami"),
		},
		{
			"executable one level down",
			mk("Borderlands GOTY/Binaries/Borderlands.exe"),
			filepath.Join(common, "Borderlands GOTY"),
		},
		{
			"executable several levels down",
			mk("Some Game/Bin/Win64/Shipping/game.exe"),
			filepath.Join(common, "Some Game"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := gameRoot(inst, tt.exe); !samePath(got, tt.want) {
				t.Errorf("gameRoot = %q, want %q", got, tt.want)
			}
		})
	}
}

// Outside a library there is no layout to lean on, so the executable's own
// directory is the answer. Walking up on a hunch could offer up a whole home
// directory.
func TestGameRootOutsideLibraryStaysPut(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	inst := &steam.Install{
		Root:      filepath.Join(root, "Steam"),
		Libraries: []steam.Library{{Path: filepath.Join(root, "Steam")}},
	}
	if err := os.MkdirAll(filepath.Join(root, "Steam", "steamapps", "common"), 0o755); err != nil {
		t.Fatal(err)
	}

	exeDir := filepath.Join(root, "Games", "Portable Game", "bin")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(exeDir, "game.exe")
	if err := writeFile(t, exe); err != nil {
		t.Fatal(err)
	}

	if got := gameRoot(inst, exe); !samePath(got, exeDir) {
		t.Errorf("gameRoot = %q, want the executable's own directory %q", got, exeDir)
	}
}

// Re-adding a game whose shortcut went missing has to land on the appid it
// already had. Without consulting the marker, the leftover prefix looks like a
// stranger's, a fresh identifier gets picked, and the prefix is stranded along
// with everything installed into it.
func TestChooseAppIDReusesTheMarkersID(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	common := filepath.Join(root, "steamapps", "common")
	gameDir := filepath.Join(common, "hotline_miami")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}

	const name = "Hotline Miami"
	want := shortcut.AppIDForInstall(gameDir, name)

	// The prefix is still there; the shortcut is not.
	if err := os.MkdirAll(inst.CompatDataPath(want), 0o755); err != nil {
		t.Fatal(err)
	}

	// Without a marker the prefix reads as somebody else's and the id moves on.
	got, err := chooseAppID(inst, nil, gameDir, name)
	if err != nil {
		t.Fatal(err)
	}
	if got == want {
		t.Fatal("an unclaimed prefix was reused; that would hijack a stranger's")
	}

	// With the marker the same prefix is recognised as this game's own.
	if err := marker.Write(gameDir, marker.Marker{AppID: want, Name: name, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}
	got, err = chooseAppID(inst, nil, gameDir, name)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("appid = %d, want %d — the game's own prefix was abandoned", got, want)
	}
}

// A prefix that belongs to a different game is still off limits, marker or not.
func TestChooseAppIDStillAvoidsForeignPrefixes(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	common := filepath.Join(root, "steamapps", "common")
	gameDir := filepath.Join(common, "some_game")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}

	const name = "Some Game"
	computed := shortcut.AppIDForInstall(gameDir, name)
	if err := os.MkdirAll(inst.CompatDataPath(computed), 0o755); err != nil {
		t.Fatal(err)
	}
	// The marker claims a different id, so the prefix is not this game's.
	if err := marker.Write(gameDir, marker.Marker{AppID: computed + 100, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}

	got, err := chooseAppID(inst, nil, gameDir, name)
	if err != nil {
		t.Fatal(err)
	}
	if got == computed {
		t.Error("a prefix the marker does not claim was reused")
	}
}

// Source records how the directory came to be, not which command ran last.
func TestBuildMarkerSource(t *testing.T) {
	t.Parallel()

	const appID = 3776912264
	const setup = "/home/user/Downloads/setup.exe"

	t.Run("install records itself and the installer", func(t *testing.T) {
		t.Parallel()
		m := buildMarker(t.TempDir(), false, appID, "Game", "game", "proton_11", setup)
		if !m.CreatedByInstall() {
			t.Error("an install was not recorded as one")
		}
		if m.Installer != setup {
			t.Errorf("Installer = %q, want the setup program", m.Installer)
		}
	})

	t.Run("add on a fresh directory records add", func(t *testing.T) {
		t.Parallel()
		m := buildMarker(t.TempDir(), true, appID, "Game", "game", "proton_11", setup)
		if m.CreatedByInstall() {
			t.Error("add claimed to have created the directory")
		}
		if m.Installer != "" {
			t.Errorf("Installer = %q; add ran no installer", m.Installer)
		}
	})

	// Restoring a lost shortcut with `add` must not erase the fact that
	// gamedrop installed these files, or `remove -files` is locked out for good.
	t.Run("add over an install keeps the install on record", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := marker.Write(dir, marker.Marker{
			AppID: appID, Source: marker.SourceInstall, Installer: setup,
		}); err != nil {
			t.Fatal(err)
		}

		m := buildMarker(dir, true, appID, "Game", "game", "proton_11", "")
		if !m.CreatedByInstall() {
			t.Error("the earlier install was downgraded to an add")
		}
		if m.Installer != setup {
			t.Errorf("Installer = %q, want the remembered %q", m.Installer, setup)
		}
	})

	// A marker left by a different game says nothing about this one.
	t.Run("add ignores a marker of another game", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := marker.Write(dir, marker.Marker{AppID: appID + 1, Source: marker.SourceInstall}); err != nil {
			t.Fatal(err)
		}
		if buildMarker(dir, true, appID, "Game", "game", "proton_11", "").CreatedByInstall() {
			t.Error("another game's marker was taken as proof")
		}
	})

	// The DLC went into this directory and this prefix; reinstalling the base
	// game or restoring its shortcut does not take them out.
	t.Run("install and add keep the patches of the same game", func(t *testing.T) {
		t.Parallel()

		for _, addOnly := range []bool{false, true} {
			dir := t.TempDir()
			prev := marker.Marker{AppID: appID, Source: marker.SourceInstall}
			prev.AddPatch("/dl/dlc.exe", time.Now())
			if err := marker.Write(dir, prev); err != nil {
				t.Fatal(err)
			}

			m := buildMarker(dir, addOnly, appID, "Game", "game", "proton_11", setup)
			if len(m.Patches) != 1 || m.Patches[0].Installer != "/dl/dlc.exe" {
				t.Errorf("addOnly=%v: patches = %+v, want the recorded DLC", addOnly, m.Patches)
			}
		}
	})

	t.Run("patches of another game are not inherited", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		prev := marker.Marker{AppID: appID + 1, Source: marker.SourceInstall}
		prev.AddPatch("/dl/other.exe", time.Now())
		if err := marker.Write(dir, prev); err != nil {
			t.Fatal(err)
		}
		if m := buildMarker(dir, false, appID, "Game", "game", "proton_11", setup); len(m.Patches) != 0 {
			t.Errorf("patches = %+v, want none", m.Patches)
		}
	})
}
