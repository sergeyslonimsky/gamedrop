package main

import (
	"path/filepath"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
)

// -exe wins over any listing, which is what makes the command scriptable.
func TestChooseExeHonoursFlag(t *testing.T) {
	t.Parallel()

	want := filepath.Join(t.TempDir(), "Game.exe")
	writeTestFile(t, want, "")

	got, err := chooseExe("/nowhere", want, true)
	if err != nil {
		t.Fatalf("chooseExe: %v", err)
	}
	if !pathutil.Same(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Pointing a shortcut at a file that is not there helps nobody; the flag is
// checked rather than trusted.
func TestChooseExeRejectsMissingFile(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "not-here.exe")
	if _, err := chooseExe("/nowhere", missing, true); err == nil {
		t.Error("a nonexistent executable was accepted")
	}
}

// Without a terminal and without -exe there is nothing to choose with.
func TestChooseExeNeedsFlagWithoutTerminal(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "Game.exe"), "")
	if _, err := chooseExe(dir, "", true); err == nil {
		t.Error("an executable was chosen with no terminal and no -exe")
	}
}
