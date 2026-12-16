package main

import (
	"strings"
	"testing"
)

// Every command that acts on an existing game takes it the same way, through
// -game, and the old positional spelling gets told so instead of misreading.
func TestGameFlagEverywhere(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"info", "remove", "set-exe", "patch"} {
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
