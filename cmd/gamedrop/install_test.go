package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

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
