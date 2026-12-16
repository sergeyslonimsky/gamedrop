package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// Deleting someone else's directory is the one mistake here that costs real
// data, so every case that is not provably ours must come back false.
func TestCanRemoveGameDir(t *testing.T) {
	t.Parallel()

	const appID = 3980212092

	root := t.TempDir()
	common := filepath.Join(root, "steamapps", "common")
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}

	mkdir := func(path string) string {
		t.Helper()
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}

	// Installed by gamedrop: marker present and matching.
	ours := mkdir(filepath.Join(common, "torchlight_ii"))
	if err := marker.Write(ours, marker.Marker{AppID: appID, Name: "Torchlight II", Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}

	// Added with `add`: the directory was there before gamedrop was, so its
	// files are not ours to delete even though a marker sits in it.
	added := mkdir(filepath.Join(common, "added_game"))
	if err := marker.Write(added, marker.Marker{AppID: appID, Name: "Added", Source: marker.SourceAdd}); err != nil {
		t.Fatal(err)
	}

	// Same place, no marker — someone dropped a folder into common by hand.
	noMarker := mkdir(filepath.Join(common, "some_game"))

	// Marker from a different game: a copied directory, or a stale leftover.
	wrongID := mkdir(filepath.Join(common, "other_game"))
	if err := marker.Write(wrongID, marker.Marker{AppID: 12345, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}

	// Marker outside a Steam library: a marker alone must not authorise
	// deleting an arbitrary directory.
	outside := mkdir(filepath.Join(root, "Games", "portable"))
	if err := marker.Write(outside, marker.Marker{AppID: appID, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}

	// A subdirectory of a game, not a game directory.
	nested := mkdir(filepath.Join(common, "big_game", "Binaries"))
	if err := marker.Write(nested, marker.Marker{AppID: appID, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}

	// Written by an older gamedrop next to the executable, below the root. It
	// vouches for the root because it names it.
	legacy := mkdir(filepath.Join(common, "borderlands"))
	legacyMarker := mkdir(filepath.Join(legacy, "Binaries"))
	if err := marker.Write(legacyMarker, marker.Marker{
		AppID: appID, Slug: "borderlands", Source: marker.SourceInstall,
	}); err != nil {
		t.Fatal(err)
	}

	// A marker inside somebody else's game, left by an install whose exe the
	// user typed by hand: it names a different directory and must not hand
	// this one over.
	foreign := mkdir(filepath.Join(common, "witcher3"))
	foreignMarker := mkdir(filepath.Join(foreign, "bin", "x64"))
	if err := marker.Write(foreignMarker, marker.Marker{
		AppID: appID, Slug: "my_mod_install", Source: marker.SourceInstall,
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		dir      string
		markerAt string
		want     bool
	}{
		{"installed by gamedrop", ours, "", true},
		{"installed by gamedrop, marker found at the root", ours, ours, true},
		{"added, not installed", added, "", false},
		{"no marker", noMarker, "", false},
		{"marker of another game", wrongID, "", false},
		{"marker outside the library", outside, "", false},
		{"nested inside another game", nested, "", false},
		{"common itself", common, "", false},
		{"legacy marker next to the exe", legacy, legacyMarker, true},
		{"marker below naming another directory", foreign, foreignMarker, false},
		{"marker outside the directory", ours, legacyMarker, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, why := canRemoveGameDir(inst, tt.dir, tt.markerAt, appID)
			if got != tt.want {
				t.Errorf("canRemoveGameDir(%s) = %v (%s), want %v", tt.name, got, why, tt.want)
			}
			if !got && why == "" {
				t.Error("refusal without a reason: the user is left guessing")
			}
		})
	}
}

// A directory claimed by a real Steam game must be refused even with a marker:
// the user may have installed the same game from Steam afterwards.
func TestCanRemoveGameDirRefusesSteamOwnedDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	common := filepath.Join(root, "steamapps", "common")
	dir := filepath.Join(common, "Rocksmith2014")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := marker.Write(dir, marker.Marker{AppID: 42, Source: marker.SourceInstall}); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "steamapps", "appmanifest_221680.acf")
	if err := os.WriteFile(manifest, []byte("\"AppState\"\n{\n\t\"appid\"\t\t\"221680\"\n\t\"installdir\"\t\t\"Rocksmith2014\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}
	ok, why := canRemoveGameDir(inst, dir, "", 42)
	if ok {
		t.Fatal("agreed to delete a directory owned by a Steam game")
	}
	if !strings.Contains(why, "221680") {
		t.Errorf("reason does not name the owner: %s", why)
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

// The size is what the user weighs before agreeing to delete something, so it
// has to be legible: a shader cache shown as "0.0 GB" says nothing.
func TestDirSizePicksAReadableUnit(t *testing.T) {
	t.Parallel()

	write := func(dir string, bytes int) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "blob"), make([]byte, bytes), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	base := t.TempDir()
	tests := []struct {
		name  string
		bytes int
		want  string
	}{
		{"kilobytes", 4 << 10, "KB"},
		{"megabytes", 11 << 20, "MB"},
		{"gigabytes", 2 << 30, "GB"},
	}
	for _, tt := range tests {
		got := dirSize(write(filepath.Join(base, tt.name), tt.bytes))
		if !strings.Contains(got, tt.want) {
			t.Errorf("%d bytes rendered as %q, want %s", tt.bytes, got, tt.want)
		}
		if strings.HasPrefix(got, "(0 ") || got == "(0.0 GB)" {
			t.Errorf("%d bytes rendered as %q, which reads as nothing", tt.bytes, got)
		}
	}

	if got := dirSize(filepath.Join(base, "no-such-dir")); got != "" {
		t.Errorf("a missing directory rendered as %q", got)
	}
}

// -all is shorthand, and shorthand that silently misses one of the three would
// leave the user believing everything is gone.
func TestRemoveOptsAll(t *testing.T) {
	t.Parallel()

	got := removeOpts{all: true}.resolve()
	if !got.prefix || !got.files || !got.userdata {
		t.Errorf("-all resolved to %+v; it has to turn on all three", got)
	}

	// Without -all nothing is implied: the default run touches neither the
	// prefix, nor the files, nor userdata.
	none := removeOpts{}.resolve()
	if none.prefix || none.files || none.userdata {
		t.Errorf("a plain remove resolved to %+v", none)
	}

	// A single flag stays single.
	one := removeOpts{prefix: true}.resolve()
	if one.files || one.userdata {
		t.Errorf("-prefix pulled in more than itself: %+v", one)
	}
}
