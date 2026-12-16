package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
)

func TestParseRunArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		args    []string
		game    string
		program string
		progArg []string
		wantErr string
	}{
		{name: "nothing: both pickers", args: nil},
		{name: "game only", args: []string{"-game", "The Witcher 2"}, game: "The Witcher 2"},
		{
			name: "game and program", args: []string{"-game", "The Witcher 2", "Launcher.exe"},
			game: "The Witcher 2", program: "Launcher.exe",
		},
		{
			name: "arguments after --", args: []string{"-game", "x", "game.exe", "--", "-windowed", "-w", "1280"},
			game: "x", program: "game.exe", progArg: []string{"-windowed", "-w", "1280"},
		},
		{
			name: "-- with nothing after it", args: []string{"game.exe", "--"},
			program: "game.exe", progArg: []string{},
		},
		{name: "a flag of ours after the program", args: []string{"game.exe", "-proton", "x"}, wantErr: "after the program"},
		{name: "arguments without --", args: []string{"game.exe", "foo"}, wantErr: "go after --"},
		{name: "arguments but no program", args: []string{"--", "-windowed"}, wantErr: "is not a program"},
		{name: "unknown flag", args: []string{"-exe", "x"}, wantErr: "gamedrop help run"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ra, err := parseRunArgs(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ra.game != tt.game || ra.program != tt.program {
				t.Errorf("game, program = %q, %q; want %q, %q", ra.game, ra.program, tt.game, tt.program)
			}
			if len(ra.args) != len(tt.progArg) || !slices.Equal(ra.args, tt.progArg) {
				t.Errorf("args = %q, want %q", ra.args, tt.progArg)
			}
		})
	}
}

func TestResolveProgram(t *testing.T) {
	t.Parallel()

	gameDir := t.TempDir()
	launcher := filepath.Join(gameDir, "Launcher.exe")
	nested := filepath.Join(gameDir, "bin", "config.exe")
	writeTestFile(t, launcher, "MZ")
	writeTestFile(t, nested, "MZ")
	elsewhere := filepath.Join(t.TempDir(), "fix.exe")
	writeTestFile(t, elsewhere, "MZ")

	t.Run("relative to the game's directory", func(t *testing.T) {
		t.Parallel()

		for program, want := range map[string]string{"Launcher.exe": launcher, "bin/config.exe": nested} {
			got, err := resolveProgram(gameDir, program)
			if err != nil {
				t.Fatal(err)
			}
			if !pathutil.Same(got, want) {
				t.Errorf("%s → %s, want %s", program, got, want)
			}
		}
	})

	t.Run("absolute path outside the game", func(t *testing.T) {
		t.Parallel()

		got, err := resolveProgram(gameDir, elsewhere)
		if err != nil {
			t.Fatal(err)
		}
		if !pathutil.Same(got, elsewhere) {
			t.Errorf("got %s, want %s", got, elsewhere)
		}
	})

	t.Run("missing", func(t *testing.T) {
		t.Parallel()

		_, err := resolveProgram(gameDir, "nope.exe")
		if err == nil || !strings.Contains(err.Error(), gameDir) {
			t.Errorf("err = %v, want it to say where it looked", err)
		}
	})

	t.Run("a directory", func(t *testing.T) {
		t.Parallel()

		_, err := resolveProgram(gameDir, filepath.Join(gameDir, "bin"))
		if err == nil || !strings.Contains(err.Error(), "directory") {
			t.Errorf("err = %v, want a directory to be refused", err)
		}
	})
}

func TestChooseProgramWithoutTerminal(t *testing.T) {
	t.Parallel()

	empty := t.TempDir()
	if _, err := chooseProgram(empty, ""); err == nil || !strings.Contains(err.Error(), "no executable") {
		t.Errorf("empty dir: err = %v", err)
	}

	withGame := t.TempDir()
	writeTestFile(t, filepath.Join(withGame, "game.exe"), "MZ")
	// go test has no terminal on stdin, so the picker cannot open.
	if fi, err := os.Stdin.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
		t.Skip("stdin is a terminal")
	}
	if _, err := chooseProgram(withGame, ""); err == nil || !strings.Contains(err.Error(), "no terminal") {
		t.Errorf("err = %v, want it to ask for the program by name", err)
	}
}
