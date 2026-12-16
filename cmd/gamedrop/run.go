package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/sergeyslonimsky/gamedrop/internal/installer"
	"github.com/sergeyslonimsky/gamedrop/internal/scan"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// runOpts holds the flags of `run`.
type runOpts struct {
	game   string
	proton string
	dryRun bool
}

func (o *runOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
	fs.StringVar(&o.proton, "proton", "", "Proton internal `name`; default: the build assigned to the game")
	fs.BoolVar(&o.dryRun, "dry-run", false, "work out what would run, print it, run nothing")
}

// runArgs is what `run` was told on the command line, before the game is
// known: the program may be named relative to the game's directory, so it can
// only be resolved once the game is picked.
type runArgs struct {
	runOpts
	// program is the exe as written; "" opens the picker.
	program string
	// args go to the program, everything after --.
	args []string
}

const runUsage = "run [flags] [<program.exe> [-- <arguments>...]]"

// parseRunArgs splits the command line into gamedrop's flags, the program and
// the program's own arguments.
//
// The program's arguments have to come after --. Without that rule a flag of
// ours written after the program, `run Launcher.exe -proton x`, would be
// handed to the game without a word — the same mistake every other command
// reports.
func parseRunArgs(args []string) (runArgs, error) {
	var ra runArgs
	fs := newFlagSet("run")
	ra.bind(fs)
	if err := fs.Parse(args); err != nil {
		return ra, flagError("run", err)
	}

	rest := fs.Args()
	if len(rest) == 0 {
		return ra, nil
	}
	// The flag package swallows the first -- itself, so `run -- -windowed`
	// arrives as a program called -windowed.
	if strings.HasPrefix(rest[0], "-") {
		return ra, fmt.Errorf("%q is not a program: name the program before its arguments — gamedrop %s",
			rest[0], runUsage)
	}
	ra.program, rest = rest[0], rest[1:]

	switch {
	case len(rest) == 0:
	case rest[0] == "--":
		ra.args = rest[1:]
	default:
		return ra, fmt.Errorf("%q comes after the program: arguments for the program go after --, "+
			"flags for gamedrop before the program — gamedrop %s", rest[0], runUsage)
	}
	return ra, nil
}

// cmdRun starts a program inside a game's prefix, with the Proton build the
// game runs on: a launcher that holds the settings (The Witcher 2's), a
// configuration tool, an uninstaller, a mod manager.
//
// The shortcut keeps pointing at the game itself, so Steam starts the game
// straight away, and whatever the launcher saved — into the prefix or into
// the game's directory — is what the game finds there.
func cmdRun(args []string) error {
	ra, err := parseRunArgs(args)
	if err != nil {
		return err
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	target, err := ses.pickGame(ra.game, false)
	if err != nil {
		return err
	}

	// Before the picker: there is no point choosing a program that cannot run.
	if err := checkPrefixFree(target, "run"); err != nil {
		return err
	}
	proton, warning, err := ses.gameProton(target, ra.proton)
	if err != nil {
		return err
	}

	exe, err := chooseProgram(target.dir, ra.program)
	if err != nil {
		return err
	}

	fmt.Printf("game:    %s (appid %d)\n", target.Name, target.AppID)
	fmt.Printf("prefix:  %s\n", target.compatData)
	fmt.Printf("proton:  %s\n", proton.Name)
	fmt.Printf("program: %s\n", exe)
	if len(ra.args) > 0 {
		fmt.Printf("args:    %s\n", strings.Join(ra.args, " "))
	}
	if warning != "" {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}

	if ra.dryRun {
		fmt.Println("── dry run: nothing was started ──")
		return nil
	}
	fmt.Println()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = installer.Launch(ctx, installer.Program{
		Exe:  exe,
		Args: ra.args,
		Prefix: installer.Prefix{
			CompatData: target.compatData,
			SteamRoot:  ses.inst.Root,
			ProtonPath: proton.Path,
			AppID:      target.AppID,
		},
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("interrupted")
		}
		return fmt.Errorf("%s: %w", filepath.Base(exe), err)
	}
	return nil
}

// chooseProgram resolves the program to run. A relative path is looked up in
// the game's directory first, so `run Launcher.exe` works from anywhere, and
// then in the current one. Without a program the game's executables are listed.
func chooseProgram(gameDir, program string) (string, error) {
	if program != "" {
		return resolveProgram(gameDir, program)
	}

	found, err := scan.Executables(gameDir)
	if err != nil {
		return "", fmt.Errorf("cannot look through %s: %w", gameDir, err)
	}
	if len(found) == 0 {
		return "", fmt.Errorf("no executable found under %s — name the program to run", gameDir)
	}
	if !interactive(false) {
		return "", errors.New("no terminal to choose in: name the program to run")
	}

	chosen, err := tui.PickExecutable(found)
	if err != nil {
		if errors.Is(err, tui.ErrCanceled) {
			return "", errors.New("cancelled")
		}
		return "", err
	}
	return chosen.Path, nil
}

func resolveProgram(gameDir, program string) (string, error) {
	path := program
	if inGame := filepath.Join(gameDir, program); !filepath.IsAbs(program) && fileExists(inGame) {
		path = inGame
	}
	p, err := resolveExe(path)
	if err != nil {
		return "", fmt.Errorf("%w (looked in %s and in the current directory)", err, gameDir)
	}
	if dirExists(p) {
		return "", fmt.Errorf("%s is a directory, not a program", p)
	}
	return p, nil
}
