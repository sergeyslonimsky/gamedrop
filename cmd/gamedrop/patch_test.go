package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParsePatchArgs(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dlc1 := filepath.Join(dir, "setup_dlc_1.exe")
	dlc2 := filepath.Join(dir, "setup_dlc_2.exe")
	writeTestFile(t, dlc1, "MZ")
	writeTestFile(t, dlc2, "MZ")

	t.Run("game flag and several setups", func(t *testing.T) {
		t.Parallel()

		po, setups, err := parsePatchArgs([]string{"-game", "Torchlight II", dlc1, dlc2})
		if err != nil {
			t.Fatal(err)
		}
		if po.game != "Torchlight II" {
			t.Errorf("game = %q", po.game)
		}
		if len(setups) != 2 || !pathutil.Same(setups[0], dlc1) || !pathutil.Same(setups[1], dlc2) {
			t.Errorf("setups = %v, want the two files in order", setups)
		}
	})

	t.Run("no game is fine: the picker takes over", func(t *testing.T) {
		t.Parallel()

		po, setups, err := parsePatchArgs([]string{dlc1})
		if err != nil {
			t.Fatal(err)
		}
		if po.game != "" || len(setups) != 1 {
			t.Errorf("got game %q, setups %v", po.game, setups)
		}
	})

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no setup program", []string{"-game", "x"}, "at least one argument"},
		{"flag after the paths", []string{dlc1, "-game", "x"}, "flags go first"},
		{"missing file", []string{filepath.Join(dir, "nope.exe")}, "cannot find"},
		{"missing file stops before the rest", []string{dlc1, filepath.Join(dir, "typo.exe"), dlc2}, "typo.exe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := parsePatchArgs(tt.args)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestPatchProton(t *testing.T) {
	t.Parallel()

	protons := []steam.Proton{
		{Name: "proton_11", Display: "Proton 11.0", Path: "/p/11"},
		{Name: "proton_10", Display: "Proton 10.0", Path: "/p/10"},
		{Name: "GE-Proton11-6", Display: "GE-Proton11-6", Path: "/p/ge"},
	}

	tests := []struct {
		name        string
		flag        string
		assigned    string
		recorded    string
		want        string
		wantWarning bool
		wantErr     string
	}{
		{name: "config.vdf wins over the marker", assigned: "proton_10", recorded: "proton_11", want: "proton_10"},
		{name: "marker when nothing is assigned", recorded: "GE-Proton11-6", want: "GE-Proton11-6"},
		{name: "flag matching the assignment", flag: "proton_10", assigned: "proton_10", want: "proton_10"},
		{name: "flag by display name", flag: "Proton 11.0", want: "proton_11"},
		{name: "flag against the assignment warns", flag: "proton_11", assigned: "proton_10", want: "proton_11", wantWarning: true},
		{name: "unknown flag", flag: "proton_9", wantErr: "no Proton build named"},
		{name: "assigned build not installed", assigned: "proton_8", recorded: "proton_11", wantErr: "assigned to the game in Steam"},
		{name: "recorded build not installed", recorded: "proton_8", wantErr: "recorded when the game was installed"},
		{name: "nothing known", wantErr: "pass -proton"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, warning, err := patchProton(protons, tt.flag, tt.assigned, tt.recorded)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.Name != tt.want {
				t.Errorf("proton = %s, want %s", p.Name, tt.want)
			}
			if (warning != "") != tt.wantWarning {
				t.Errorf("warning = %q, want one: %v", warning, tt.wantWarning)
			}
		})
	}
}

func TestSnapshotDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	exe := filepath.Join(dir, "game.exe")
	writeTestFile(t, exe, "base")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(exe, old, old); err != nil {
		t.Fatal(err)
	}

	before := snapshotDir(dir)
	if !snapshotDir(dir).equal(before) {
		t.Fatal("an untouched directory reads as changed")
	}

	t.Run("a file rewritten in place, same size", func(t *testing.T) {
		// Not parallel: it changes the shared directory.
		writeTestFile(t, exe, "BASE")
		if snapshotDir(dir).equal(before) {
			t.Error("an in-place patch went unnoticed")
		}
	})

	t.Run("a new file in a subdirectory", func(t *testing.T) {
		t.Parallel()

		sub := t.TempDir()
		writeTestFile(t, filepath.Join(sub, "game.exe"), "base")
		base := snapshotDir(sub)
		writeTestFile(t, filepath.Join(sub, "DLC", "pack.pak"), "data")
		if snapshotDir(sub).equal(base) {
			t.Error("a DLC file went unnoticed")
		}
	})
}

func TestRecordPatch(t *testing.T) {
	t.Parallel()

	const appID = 3776912264

	t.Run("appended to the game's marker", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := marker.Write(dir, marker.Marker{AppID: appID, Source: marker.SourceInstall}); err != nil {
			t.Fatal(err)
		}
		recordPatch(dir, appID, "/dl/dlc_1.exe")
		recordPatch(dir, appID, "/dl/dlc_2.exe")

		m, err := marker.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Patches) != 2 || m.Patches[0].Installer != "/dl/dlc_1.exe" || m.Patches[1].Installer != "/dl/dlc_2.exe" {
			t.Errorf("patches = %+v, want both in order", m.Patches)
		}
		if !m.CreatedByInstall() {
			t.Error("recording a patch changed the marker's source")
		}
	})

	// Writing a marker would hand the directory to `remove -files`.
	t.Run("no marker is not created", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		recordPatch(dir, appID, "/dl/dlc.exe")
		if marker.Exists(dir) {
			t.Error("a patch created a marker")
		}
	})

	t.Run("another game's marker is left alone", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		if err := marker.Write(dir, marker.Marker{AppID: appID + 1}); err != nil {
			t.Fatal(err)
		}
		recordPatch(dir, appID, "/dl/dlc.exe")
		m, err := marker.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(m.Patches) != 0 {
			t.Errorf("patches = %+v, want none", m.Patches)
		}
	})
}

// install writes the marker next to the chosen executable, which may sit below
// the game's root; patch and list both have to find it there.
func TestMarkerDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}
	game := filepath.Join(root, "steamapps", "common", "borderlands")
	exe := filepath.Join(game, "Binaries", "Borderlands.exe")
	writeTestFile(t, exe, "MZ")

	if _, ok := markerDir(inst, exe); ok {
		t.Fatal("a marker was found where there is none")
	}

	t.Run("next to the executable", func(t *testing.T) {
		dir := filepath.Dir(exe)
		writeTestFile(t, marker.Path(dir), "{}")
		t.Cleanup(func() { _ = os.Remove(marker.Path(dir)) })

		if got, ok := markerDir(inst, exe); !ok || !pathutil.Same(got, dir) {
			t.Errorf("markerDir = %q, %v; want %q", got, ok, dir)
		}
	})

	t.Run("at the game's root", func(t *testing.T) {
		writeTestFile(t, marker.Path(game), "{}")
		t.Cleanup(func() { _ = os.Remove(marker.Path(game)) })

		if got, ok := markerDir(inst, exe); !ok || !pathutil.Same(got, game) {
			t.Errorf("markerDir = %q, %v; want %q", got, ok, game)
		}
	})

	// After a re-install moved it, a stale copy below must not win.
	t.Run("both: the root is the newer", func(t *testing.T) {
		writeTestFile(t, marker.Path(game), "{}")
		writeTestFile(t, marker.Path(filepath.Dir(exe)), "{}")
		t.Cleanup(func() {
			_ = os.Remove(marker.Path(game))
			_ = os.Remove(marker.Path(filepath.Dir(exe)))
		})

		if got, ok := markerDir(inst, exe); !ok || !pathutil.Same(got, game) {
			t.Errorf("markerDir = %q, %v; want the root %q", got, ok, game)
		}
	})
}

func TestMarkerHome(t *testing.T) {
	t.Parallel()

	install := filepath.Join(t.TempDir(), "common", "borderlands")
	deep := filepath.Join(install, "Binaries", "Win32", "Borderlands.exe")
	writeTestFile(t, deep, "MZ")
	elsewhere := filepath.Join(t.TempDir(), "drive_c", "Games", "Borderlands", "Borderlands.exe")
	writeTestFile(t, elsewhere, "MZ")
	// A sibling whose name merely starts the same is not inside.
	sibling := filepath.Join(filepath.Dir(install), "borderlands2", "game.exe")
	writeTestFile(t, sibling, "MZ")

	tests := []struct {
		name, exe, want string
	}{
		{"exe at the root", filepath.Join(install, "game.exe"), install},
		{"exe deep inside", deep, install},
		{"exe outside the install", elsewhere, filepath.Dir(elsewhere)},
		{"exe in a sibling with a longer name", sibling, filepath.Dir(sibling)},
	}
	for _, tt := range tests {
		if got := markerHome(install, tt.exe); !pathutil.Same(got, tt.want) {
			t.Errorf("%s: markerHome = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestListName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		patches int
		width   int
		want    string
	}{
		{"Torchlight II", 0, 28, "Torchlight II"},
		{"Torchlight II", 3, 28, "Torchlight II +3"},
		// The count survives; the name gives way.
		{"The Witcher 3: Wild Hunt GOTY", 12, 20, "The Witcher 3: … +12"},
		{"A very long game name indeed", 0, 10, "A very lo…"},
	}
	for _, tt := range tests {
		if got := listName(tt.name, tt.patches, tt.width); got != tt.want {
			t.Errorf("listName(%q, %d, %d) = %q, want %q", tt.name, tt.patches, tt.width, got, tt.want)
		}
		if n := len([]rune(listName(tt.name, tt.patches, tt.width))); n > tt.width {
			t.Errorf("listName(%q, %d, %d) is %d runes wide, over the column", tt.name, tt.patches, tt.width, n)
		}
	}
}

// Go's flag parsing stops at the first argument, so the help has to show flags
// first, and a flag written after the path has to be explained, not miscounted.
func TestFlagsBeforeArguments(t *testing.T) {
	t.Parallel()

	for _, c := range commands() {
		flagsAt := strings.Index(c.usage, "[flags]")
		argAt := strings.Index(c.usage, "<")
		if flagsAt >= 0 && argAt >= 0 && argAt < flagsAt {
			t.Errorf("%s: usage shows an argument before the flags: %s", c.name, c.usage)
		}
	}

	parse := func(args ...string) error {
		fs := newFlagSet("install")
		new(opts).bind(fs, false)
		if err := fs.Parse(args); err != nil {
			t.Fatal(err)
		}
		return oneArg(fs, "install")
	}
	if err := parse("-name", "X", "setup.exe"); err != nil {
		t.Errorf("flags first: %v", err)
	}
	if err := parse("setup.exe", "-name", "X"); err == nil || !strings.Contains(err.Error(), "flags go first") {
		t.Errorf("flag after the path: err = %v", err)
	}
	if err := parse("My", "Game.exe"); err == nil || !strings.Contains(err.Error(), "quote") {
		t.Errorf("unquoted path with a space: err = %v", err)
	}
	if err := parse(); err == nil {
		t.Error("no path accepted")
	}
}

// add takes the executable as its argument; -exe would only compete with it.
func TestExeFlagOnlyForInstall(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		addOnly bool
		want    bool
	}{{false, true}, {true, false}} {
		fs := newFlagSet("x")
		new(opts).bind(fs, tc.addOnly)
		if got := fs.Lookup("exe") != nil; got != tc.want {
			t.Errorf("addOnly=%v: -exe defined = %v, want %v", tc.addOnly, got, tc.want)
		}
	}
}

func TestFindProtonListsInstalled(t *testing.T) {
	t.Parallel()

	_, err := findProton([]steam.Proton{{Name: "proton_11"}, {Name: "GE-Proton11-6"}}, "proton_9")
	if err == nil || !strings.Contains(err.Error(), "proton_11, GE-Proton11-6") {
		t.Errorf("err = %v, want the installed builds listed", err)
	}
}
