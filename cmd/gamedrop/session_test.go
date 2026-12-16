package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// Without a terminal the game has to be named: silently picking one for the
// user would repoint a shortcut they never meant to touch.
func TestChooseGameNeedsAnArgumentWithoutTerminal(t *testing.T) {
	t.Parallel()

	_, err := chooseGame(sample, "", true, nil)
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

func TestChooseGameByArgument(t *testing.T) {
	t.Parallel()

	got, err := chooseGame(sample, "3776912264", true, nil)
	if err != nil {
		t.Fatalf("by appid: %v", err)
	}
	if got.Name != "Hotline Miami" {
		t.Errorf("chose %q", got.Name)
	}

	got, err = chooseGame(sample, "dark souls", true, nil)
	if err != nil {
		t.Fatalf("by name: %v", err)
	}
	if got.AppID != 2157762690 {
		t.Errorf("chose appid %d", got.AppID)
	}
}

func TestFindShortcut(t *testing.T) {
	t.Parallel()

	list := []shortcut.Shortcut{
		{AppID: 3980212092, Name: "Torchlight II"},
		{AppID: 2157762690, Name: "Dark Souls III"},
		{AppID: 111, Name: "Torchlight"},
	}

	if s, err := findShortcut(list, "3980212092"); err != nil || s.Name != "Torchlight II" {
		t.Errorf("by appid: %+v %v", s, err)
	}
	// An exact name wins over partial matches.
	if s, err := findShortcut(list, "Torchlight"); err != nil || s.AppID != 111 {
		t.Errorf("exact name: %+v %v", s, err)
	}
	if s, err := findShortcut(list, "dark souls"); err != nil || s.AppID != 2157762690 {
		t.Errorf("case-insensitive substring: %+v %v", s, err)
	}

	// "torch" is inside both Torchlight entries and exactly equal to neither.
	_, err := findShortcut(list, "torch")
	if err == nil {
		t.Fatal("ambiguous query accepted; it should ask for an appid")
	}
	if !strings.Contains(err.Error(), "3980212092") || !strings.Contains(err.Error(), "111") {
		t.Errorf("error does not list both candidates: %v", err)
	}

	if _, err := findShortcut(list, "no such game"); err == nil {
		t.Error("found a game that does not exist")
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
		writeTestFile(t, p, "")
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
			if got := gameRoot(inst, tt.exe); !pathutil.Same(got, tt.want) {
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
	writeTestFile(t, exe, "")

	if got := gameRoot(inst, exe); !pathutil.Same(got, exeDir) {
		t.Errorf("gameRoot = %q, want the executable's own directory %q", got, exeDir)
	}
}

// install writes the marker to the game's root, older versions next to the
// executable; both have to be found, and the root has to win.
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
