package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// removeOpts holds the flags of `remove`.
type removeOpts struct {
	game     string
	prefix   bool
	files    bool
	userdata bool
	all      bool
	yes      bool
}

func (o *removeOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
	fs.BoolVar(&o.prefix, "prefix", false, "also delete the prefix in compatdata and the shader cache")
	fs.BoolVar(&o.files, "files", false, "also delete the game files; refused unless gamedrop installed them")
	fs.BoolVar(&o.userdata, "userdata", false, "also delete this game's artwork and metadata under userdata")
	fs.BoolVar(&o.all, "all", false, "shorthand for -prefix -files -userdata")
	fs.BoolVar(&o.yes, "yes", false, "do not ask for confirmation; needs -game")
}

// resolve expands -all. Kept apart from bind so the flags stay exactly what the
// user typed until they are read.
func (o removeOpts) resolve() removeOpts {
	if o.all {
		o.prefix, o.files, o.userdata = true, true, true
	}
	return o
}

func cmdRemove(args []string) error {
	var parsed removeOpts
	fs := newFlagSet("remove")
	parsed.bind(fs)
	if err := fs.Parse(args); err != nil {
		return flagError("remove", err)
	}
	ro := parsed.resolve()
	withPrefix, withFiles, yes := ro.prefix, ro.files, ro.yes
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
		return errors.New("there are no non-Steam shortcuts to remove")
	}
	// -yes does not reach the picker: chooseGame then wants the game named,
	// so nothing is deleted without confirmation unless it was named outright.
	target, err := chooseGame(list, ro.game, opts{yes: yes})
	if err != nil {
		return err
	}

	// The directory to delete is the game's root, however deep the executable
	// sits; the marker that vouches for it may be at the root or, written by an
	// older gamedrop, next to the executable.
	gameDir := gameRoot(inst, target.ExePath)
	mdir, _ := markerDir(inst, target.ExePath)
	prefixDir := inst.CompatDataPath(target.AppID)
	shaderDir := inst.ShaderCachePath(target.AppID)
	removable, why := canRemoveGameDir(inst, gameDir, mdir, target.AppID)

	fmt.Printf("Removing %s (appid %d)\n\n", target.Name, target.AppID)
	fmt.Println("  shortcut in shortcuts.vdf")
	fmt.Println("  entry in CompatToolMapping")
	if withPrefix {
		fmt.Printf("  prefix  %s %s\n", prefixDir, dirSize(prefixDir))
		if dirExists(shaderDir) {
			fmt.Printf("  shaders %s %s\n", shaderDir, dirSize(shaderDir))
		}
	}
	if withFiles {
		if !removable {
			return fmt.Errorf("cannot delete the game files: %s\n  directory: %s", why, gameDir)
		}
		fmt.Printf("  files   %s %s\n", gameDir, dirSize(gameDir))
	}

	userFiles := inst.UserDataPaths(account, target.AppID)
	if ro.userdata && len(userFiles) > 0 {
		fmt.Printf("  userdata %d file(s) under %s\n", len(userFiles),
			filepath.Join(inst.UserDataDir(account), "config"))
	}

	if withPrefix {
		// Saves live in the prefix, not in userdata: a Windows game writes them
		// under drive_c/users/steamuser. Deleting the prefix takes them along,
		// and that is worth saying before the question rather than after.
		fmt.Println()
		fmt.Println("  note: the prefix holds the game's saves and settings")
		fmt.Println("        (drive_c/users/steamuser), so those go too")
	}
	fmt.Println()

	if !yes {
		ok, err := confirmRemoval()
		if err != nil {
			return err
		}
		if !ok {
			fmt.Println("cancelled")
			return nil
		}
	}

	if err := ensureSteamClosed(home, opts{yes: yes}); err != nil {
		return err
	}

	if !shortcut.Remove(tree, target.AppID) {
		return fmt.Errorf("shortcut with appid %d vanished before it could be written", target.AppID)
	}
	backup, err := shortcut.Save(shortcutsPath, tree)
	if err != nil {
		return err
	}
	fmt.Printf("shortcuts.vdf: shortcut removed (backup %s)\n", filepath.Base(backup))

	cfg, err := compat.Load(inst.ConfigPath())
	if err != nil {
		return err
	}
	if compat.Remove(cfg, target.AppID) {
		cfgBackup, err := compat.Save(inst.ConfigPath(), cfg)
		if err != nil {
			return err
		}
		fmt.Printf("config.vdf:    entry removed (backup %s)\n", filepath.Base(cfgBackup))
	}

	// Directories go last: if anything above fails, the files are still there
	// and restoring from the backups brings back a working state.
	if withPrefix {
		if err := os.RemoveAll(prefixDir); err != nil {
			return fmt.Errorf("could not delete the prefix: %w", err)
		}
		fmt.Println("prefix:        deleted")

		// The shader cache is runtime state for the same appid, and useless
		// once the prefix is gone. Steam rebuilds it if the game returns.
		if dirExists(shaderDir) {
			if err := os.RemoveAll(shaderDir); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not delete the shader cache: %v\n", err)
			} else {
				fmt.Println("shader cache:  deleted")
			}
		}
	}
	if withFiles {
		if err := os.RemoveAll(gameDir); err != nil {
			return fmt.Errorf("could not delete the game files: %w", err)
		}
		fmt.Println("game files:    deleted")
	}
	if ro.userdata {
		var failed int
		for _, p := range userFiles {
			if err := os.RemoveAll(p); err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not delete %s: %v\n", p, err)
				failed++
			}
		}
		if n := len(userFiles) - failed; n > 0 {
			fmt.Printf("userdata:      %d file(s) deleted\n", n)
		}
	}

	fmt.Println("\n✓ Done.")

	// Artwork and metadata are left alone unless asked for: covers may have
	// been chosen by hand, and Steam picks them up again on its own if the game
	// comes back under the same appid.
	if !ro.userdata && len(userFiles) > 0 {
		fmt.Printf("Artwork kept:    %d file(s) under %s\n",
			len(userFiles), filepath.Join(inst.UserDataDir(account), "config"))
		fmt.Println("                 (pass -userdata or -all to remove them too)")
	}
	if !withPrefix && dirExists(prefixDir) {
		fmt.Printf("Prefix kept:     %s\n", prefixDir)
	}
	if !withFiles && dirExists(gameDir) {
		fmt.Printf("Game files kept: %s\n", gameDir)
		if !removable {
			fmt.Printf("                 (%s)\n", why)
		}
	}
	return nil
}

// findShortcut looks a shortcut up by appid or by name. Names are matched
// case-insensitively and by substring: typing "Torchlight II" in full is a
// chore, and an exact match always wins over partial ones.
func findShortcut(list []shortcut.Shortcut, query string) (shortcut.Shortcut, error) {
	if id, err := strconv.ParseUint(query, 10, 32); err == nil {
		for _, s := range list {
			if s.AppID == uint32(id) {
				return s, nil
			}
		}
		return shortcut.Shortcut{}, fmt.Errorf("no shortcut with appid %s", query)
	}

	var matches []shortcut.Shortcut
	lower := strings.ToLower(query)
	for _, s := range list {
		if strings.EqualFold(s.Name, query) {
			return s, nil
		}
		if strings.Contains(strings.ToLower(s.Name), lower) {
			matches = append(matches, s)
		}
	}

	switch len(matches) {
	case 0:
		return shortcut.Shortcut{}, fmt.Errorf("no shortcut matching %q", query)
	case 1:
		return matches[0], nil
	default:
		var names []string
		for _, s := range matches {
			names = append(names, fmt.Sprintf("%s (%d)", s.Name, s.AppID))
		}
		return shortcut.Shortcut{}, fmt.Errorf("%q matches several shortcuts, use the appid:\n  %s",
			query, strings.Join(names, "\n  "))
	}
}

// canRemoveGameDir decides whether the directory is ours to delete.
//
// Deleting a directory somebody else created is the one mistake here that
// costs real data, so the answer has to be positive evidence, not the absence
// of evidence against. The marker is that evidence: gamedrop writes it on a
// successful install and nothing else does.
//
// Location under steamapps/common is checked as well, because the marker alone
// would let a stray file in an arbitrary directory authorise its deletion.
//
// markerAt is where the marker was found, empty for none. Below dir is allowed
// — older versions wrote it next to the executable — but then it has to name
// dir as the directory it was installed into. Otherwise a marker inside some
// other game's subdirectory, left by an install whose executable the user typed
// by hand, would hand over that whole game.
func canRemoveGameDir(inst *steam.Install, dir, markerAt string, appID uint32) (bool, string) {
	if markerAt == "" {
		markerAt = dir
	}
	m, err := marker.Read(markerAt)
	if err != nil {
		if errors.Is(err, marker.ErrNotFound) {
			return false, "no " + marker.FileName + " — gamedrop did not create this directory"
		}
		return false, fmt.Sprintf("%s is unreadable: %v", marker.FileName, err)
	}
	if m.AppID != appID {
		return false, fmt.Sprintf("%s belongs to appid %d, not %d", marker.FileName, m.AppID, appID)
	}
	if !m.CreatedByInstall() {
		// The game was added, not installed: the directory was there first and
		// holds files gamedrop never put anywhere.
		return false, "the game was added with `add`, so gamedrop did not create this directory"
	}
	if !pathutil.Same(markerAt, dir) {
		if !pathutil.Within(dir, markerAt) {
			return false, fmt.Sprintf("%s is in %s, outside the directory", marker.FileName, markerAt)
		}
		if m.Slug != filepath.Base(dir) {
			return false, fmt.Sprintf("%s in %s was written for directory %q, not %q",
				marker.FileName, markerAt, m.Slug, filepath.Base(dir))
		}
	}

	// Both sides resolved: gameRoot hands over a resolved path, while the
	// library may be recorded through the /home → /var/home symlink.
	clean := pathutil.Canonical(dir)
	for _, lib := range inst.Libraries {
		rel, err := filepath.Rel(pathutil.Canonical(lib.Common()), clean)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		if strings.Contains(rel, string(filepath.Separator)) {
			return false, "directory sits inside another game rather than beside it"
		}
		if owner, err := lib.InstallDirOwner(rel); err == nil && owner != "" {
			return false, fmt.Sprintf("directory belongs to Steam app %s", owner)
		}
		return true, ""
	}
	return false, "directory is not under steamapps/common"
}

// dirSize reports a directory's size in whichever unit keeps it readable. A
// shader cache measured in gigabytes reads as "0.0 GB", which tells the user
// nothing about what they are agreeing to delete.
func dirSize(dir string) string {
	var total int64
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	if err != nil || total == 0 {
		return ""
	}

	switch {
	case total >= 1<<30:
		return fmt.Sprintf("(%.1f GB)", float64(total)/(1<<30))
	case total >= 1<<20:
		return fmt.Sprintf("(%.0f MB)", float64(total)/(1<<20))
	default:
		return fmt.Sprintf("(%.0f KB)", float64(total)/(1<<10))
	}
}
