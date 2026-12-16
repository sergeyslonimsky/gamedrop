package main

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/scan"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// setExeOpts holds the flags of `set-exe`.
type setExeOpts struct {
	game string
	exe  string
	yes  bool
}

func (o *setExeOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
	fs.StringVar(&o.exe, "exe", "", "`path` to the executable, skipping the picker")
	fs.BoolVar(&o.yes, "yes", false, "ask nothing; needs -game and -exe")
}

// cmdSetExe repoints an existing shortcut at a different executable.
//
// Games often ship several: a launcher, a renderer variant, a crash reporter.
// The ranking in `install` picks the largest non-junk one, which is usually
// right and sometimes is not — Hotline Miami's working binary is HotlineGL.exe
// at 7.5 MB, while HotlineMiami_Original.exe is 20.6 MB and goes first.
//
// The appid is deliberately left alone. Steam does not recompute it when the
// executable is edited by hand, and neither do we: it names the prefix
// directory, so changing it would strand the prefix and lose everything
// installed into it.
func cmdSetExe(args []string) error {
	var so setExeOpts
	fs := newFlagSet("set-exe")
	so.bind(fs)
	if err := fs.Parse(args); err != nil {
		return flagError("set-exe", err)
	}
	exePath, yes := so.exe, so.yes
	if err := noArgs(fs); err != nil {
		return err
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	target, err := ses.pickGame(so.game, yes)
	if err != nil {
		return err
	}

	gameDir := target.dir
	fmt.Printf("%s (appid %d)\n", target.Name, target.AppID)
	fmt.Printf("current: %s\n", target.ExePath)
	if !pathutil.Same(gameDir, filepath.Dir(target.ExePath)) {
		fmt.Printf("looking through: %s\n", gameDir)
	}
	fmt.Println()

	newExe, err := chooseExe(gameDir, exePath, yes)
	if err != nil {
		return err
	}
	// Compare resolved paths: on Fedora Atomic /home is a symlink to /var/home,
	// so the same file reaches us spelled two ways depending on whether it came
	// from the shortcut (which Steam stores resolved) or from a flag.
	if pathutil.Same(newExe, target.ExePath) {
		fmt.Println("That is already the executable in use; nothing to do.")
		return nil
	}

	// A different directory means the prefix, the marker and the game files no
	// longer belong together. Allowed, because the user may be fixing a move,
	// but never silently.
	if newDir := filepath.Dir(newExe); !pathutil.Same(newDir, gameDir) {
		fmt.Printf("note: the new executable is in another directory\n")
		fmt.Printf("      %s\n", newDir)
		if target.markerAt != "" {
			fmt.Printf("      the %s marker stays with %s\n", marker.FileName, target.markerAt)
		}
	}

	if err := ses.waitSteamClosed(yes); err != nil {
		return err
	}

	// Upsert with the same appid updates the entry in place, leaving the icon,
	// play time and tags Steam has set.
	created, err := shortcut.Upsert(ses.tree, shortcut.Shortcut{
		AppID:    target.AppID,
		Name:     target.Name,
		ExePath:  newExe,
		StartDir: filepath.Dir(newExe),
	})
	if err != nil {
		return err
	}
	if created {
		// Upsert only creates when the appid is absent. The file was re-read
		// after Steam closed, so the shortcut was deleted in Steam meanwhile;
		// bringing it back is not what was asked. Nothing has been saved.
		return fmt.Errorf("shortcut with appid %d is gone from shortcuts.vdf — removed in Steam meanwhile?", target.AppID)
	}

	backup, err := ses.saveShortcuts()
	if err != nil {
		return err
	}

	fmt.Printf("\nshortcuts.vdf: executable updated (backup %s)\n", filepath.Base(backup))
	fmt.Printf("new: %s\n", newExe)
	fmt.Printf("\n✓ Done. appid %d is unchanged, so the prefix stays with the game.\n", target.AppID)
	return nil
}

// chooseExe picks the executable inside the game's directory.
func chooseExe(gameDir, flagValue string, yes bool) (string, error) {
	if flagValue != "" {
		return resolveExe(flagValue)
	}

	found, err := scan.Executables(gameDir)
	if err != nil {
		return "", fmt.Errorf("cannot look through %s: %w", gameDir, err)
	}
	if len(found) == 0 {
		fmt.Printf("No executable found under %s.\n", gameDir)
		return askForExe()
	}
	if !interactive(yes) {
		return "", errors.New("no terminal to choose in: pass -exe")
	}

	chosen, err := tui.PickExecutable(found)
	if err != nil {
		if errors.Is(err, tui.ErrCanceled) {
			return askForExe()
		}
		return "", err
	}
	return chosen.Path, nil
}
