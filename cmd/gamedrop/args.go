package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// newFlagSet builds a flag set that stays quiet on its own: -h and parse errors
// are turned into our own help rather than Go's default dump.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// flagError turns a parse failure into either the command's help (for -h) or a
// message that says which flag was wrong and where to read about it.
func flagError(name string, err error) error {
	if errors.Is(err, flag.ErrHelp) {
		if c, ok := lookupCommand(name); ok {
			fmt.Print(commandHelpText(c))
			return errSilent
		}
	}
	return fmt.Errorf("%w\nrun `gamedrop help %s` for the flags this command takes", err, name)
}

// errSilent ends the process with success and no further output: help was
// already printed.
var errSilent = errors.New("")

// bindGame defines -game, the one way every command that acts on an existing
// game is told which. A flag rather than a positional argument: it reads the
// same in every command, and leaving it out is unambiguous — the picker opens.
func bindGame(fs *flag.FlagSet, game *string) {
	fs.StringVar(game, "game", "", "the game, by `appid or name`; default: choose from a list")
}

// noArgs rejects positional arguments in commands that take none. The likely
// cause is the game written the old way, so the message says how to write it.
func noArgs(fs *flag.FlagSet) error {
	if fs.NArg() == 0 {
		return nil
	}
	return fmt.Errorf("unexpected argument %q: name the game with -game, and put flags before it", fs.Arg(0))
}

// oneArg checks for the single path install and add take.
func oneArg(fs *flag.FlagSet, name string) error {
	switch {
	case fs.NArg() == 1:
		return nil
	case fs.NArg() == 0:
		return errors.New("expected the path to an exe")
	}
	if err := flagAmongArgs(fs.Args(), "the path", name+" [flags] <exe>"); err != nil {
		return err
	}
	return fmt.Errorf("expected one path to an exe, got %d; quote a path that has spaces in it", fs.NArg())
}

// flagAmongArgs catches a flag written after the arguments. Go's flag parsing
// stops at the first argument, so such a flag lands among the arguments and
// would otherwise surface as a miscount or as "cannot find …/-name".
func flagAmongArgs(args []string, what, usage string) error {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			return fmt.Errorf("%q comes after %s: flags go first — gamedrop %s", a, what, usage)
		}
	}
	return nil
}
