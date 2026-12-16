package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/scan"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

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

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	inst, err := steam.Open(home)
	if err != nil {
		return err
	}
	account, err := inst.ActiveAccount()
	if err != nil {
		return err
	}

	shortcutsPath := inst.ShortcutsPath(account)
	tree, err := shortcut.Load(shortcutsPath)
	if err != nil {
		return err
	}
	list := shortcut.List(tree)
	if len(list) == 0 {
		return errors.New("there are no non-Steam shortcuts to change")
	}

	target, err := chooseGame(list, so.game, opts{yes: yes})
	if err != nil {
		return err
	}

	gameDir := gameRoot(inst, target.ExePath)
	fmt.Printf("%s (appid %d)\n", target.Name, target.AppID)
	fmt.Printf("current: %s\n", target.ExePath)
	if !samePath(gameDir, filepath.Dir(target.ExePath)) {
		fmt.Printf("looking through: %s\n", gameDir)
	}
	fmt.Println()

	newExe, err := chooseExe(gameDir, exePath, opts{yes: yes})
	if err != nil {
		return err
	}
	// Compare resolved paths: on Fedora Atomic /home is a symlink to /var/home,
	// so the same file reaches us spelled two ways depending on whether it came
	// from the shortcut (which Steam stores resolved) or from a flag.
	if samePath(newExe, target.ExePath) {
		fmt.Println("That is already the executable in use; nothing to do.")
		return nil
	}

	// A different directory means the prefix, the marker and the game files no
	// longer belong together. Allowed, because the user may be fixing a move,
	// but never silently.
	if newDir := filepath.Dir(newExe); !samePath(newDir, gameDir) {
		fmt.Printf("note: the new executable is in another directory\n")
		fmt.Printf("      %s\n", newDir)
		if marker.Exists(gameDir) {
			fmt.Printf("      the %s marker stays with %s\n", marker.FileName, gameDir)
		}
	}

	if err := ensureSteamClosed(home, opts{yes: yes}); err != nil {
		return err
	}

	// Upsert with the same appid updates the entry in place, leaving the icon,
	// play time and tags Steam has set.
	created, err := shortcut.Upsert(tree, shortcut.Shortcut{
		AppID:    target.AppID,
		Name:     target.Name,
		ExePath:  newExe,
		StartDir: filepath.Dir(newExe),
	})
	if err != nil {
		return err
	}
	if created {
		// Upsert only creates when the appid is absent, and it cannot be: the
		// entry was just read from this very tree.
		return fmt.Errorf("the shortcut with appid %d vanished mid-operation", target.AppID)
	}

	backup, err := shortcut.Save(shortcutsPath, tree)
	if err != nil {
		return err
	}

	fmt.Printf("\nshortcuts.vdf: executable updated (backup %s)\n", filepath.Base(backup))
	fmt.Printf("new: %s\n", newExe)
	fmt.Printf("\n✓ Done. appid %d is unchanged, so the prefix stays with the game.\n", target.AppID)
	return nil
}

// chooseGame resolves the shortcut to act on, from an argument or from a list.
func chooseGame(list []shortcut.Shortcut, query string, o opts) (shortcut.Shortcut, error) {
	if query != "" {
		return findShortcut(list, query)
	}
	if !interactive(o) {
		return shortcut.Shortcut{}, errors.New("no terminal to choose in: name the game with -game <appid|name>")
	}

	choices := make([]tui.GameChoice, len(list))
	for i, s := range list {
		choices[i] = tui.GameChoice{
			Name:    s.Name,
			AppID:   s.AppID,
			Exe:     filepath.Base(s.ExePath),
			Managed: marker.Exists(filepath.Dir(s.ExePath)),
			Missing: !fileExists(s.ExePath),
		}
	}

	idx, err := tui.PickGame(choices)
	if err != nil {
		if errors.Is(err, tui.ErrCanceled) {
			return shortcut.Shortcut{}, errors.New("cancelled")
		}
		return shortcut.Shortcut{}, err
	}
	return list[idx], nil
}

// gameRoot works out which directory to look through for executables.
//
// Under a Steam library the answer is exact rather than guessed: everything in
// steamapps/common is one directory per game, so the game's root is the first
// level below common no matter how deep the current executable sits. Borderlands
// keeps its binary in Binaries/ and its redistributables in Prerequisites/;
// starting from the current executable's own directory would only ever show the
// contents of Binaries/.
//
// Anywhere else — a game added with `add`, a portable copy brought over from
// Windows — there is no layout to rely on, so the executable's own directory
// stays the answer. Walking up on a hunch could offer up somebody's entire home
// directory.
func gameRoot(inst *steam.Install, exePath string) string {
	dir := filepath.Dir(exePath)

	resolved, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		resolved = exePath
	}
	for _, lib := range inst.Libraries {
		common, err := filepath.EvalSymlinks(lib.Common())
		if err != nil {
			common = filepath.Clean(lib.Common())
		}
		rel, err := filepath.Rel(common, resolved)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		// The first segment names the game's directory; anything after it is
		// the path inside the game.
		first, _, found := strings.Cut(rel, string(filepath.Separator))
		if !found || first == "" {
			continue
		}
		return filepath.Join(common, first)
	}
	return dir
}

// chooseExe picks the executable inside the game's directory.
func chooseExe(gameDir, flagValue string, o opts) (string, error) {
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
	if !interactive(o) {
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
