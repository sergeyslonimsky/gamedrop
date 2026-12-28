package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/artwork"
)

// Covers chosen by hand survive unless -force says otherwise.
func TestPlanArtwork(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "42_hero.jpg"), "x")
	writeTestFile(t, filepath.Join(dir, "42.json"), "logo position, not a picture")
	icon := filepath.Join(dir, "42_icon.png")
	writeTestFile(t, icon, "x")

	plan := planArtwork(dir, 42, icon, artwork.Kinds(), false)
	if want := []artwork.Kind{artwork.Capsule, artwork.Wide, artwork.Logo}; !slices.Equal(plan.fetch, want) {
		t.Errorf("fetch = %v, want %v", plan.fetch, want)
	}
	if want := []artwork.Kind{artwork.Hero, artwork.Icon}; !slices.Equal(plan.kept, want) {
		t.Errorf("kept = %v, want %v", plan.kept, want)
	}

	// The file is there but the shortcut does not know: only point at it.
	for _, field := range []string{"", "/gone/icon.png"} {
		if plan := planArtwork(dir, 42, field, []artwork.Kind{artwork.Icon}, false); plan.icon != icon || len(plan.fetch) != 0 {
			t.Errorf("icon field %q: plan = %+v", field, plan)
		}
	}

	if plan := planArtwork(dir, 42, icon, artwork.Kinds(), true); len(plan.fetch) != 5 || len(plan.kept) != 0 || plan.icon != "" {
		t.Errorf("-force: plan = %+v", plan)
	}
}

func TestArtworkKey(t *testing.T) {
	t.Setenv(artworkKeyEnv, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	_, err := artworkKey()
	if err == nil || !strings.Contains(err.Error(), artwork.KeyURL) {
		t.Errorf("without a key the error does not say where to get one: %v", err)
	}

	builtinArtworkKey = "built-in"
	t.Cleanup(func() { builtinArtworkKey = "" })
	if key, err := artworkKey(); err != nil || key != "built-in" {
		t.Errorf("key = %q, %v; want the built-in one", key, err)
	}

	path, err := artworkKeyFile()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, "from-file\n")
	if key, err := artworkKey(); err != nil || key != "from-file" {
		t.Errorf("key = %q, %v", key, err)
	}
	writeTestFile(t, path, "two words")
	if _, err := artworkKey(); err == nil {
		t.Error("a file that is not a key was accepted")
	}
	t.Setenv(artworkKeyEnv, "from-env")
	if key, err := artworkKey(); err != nil || key != "from-env" {
		t.Errorf("key = %q, %v; the environment goes first", key, err)
	}
}
