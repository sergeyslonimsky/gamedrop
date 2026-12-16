package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/installer"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// patchOpts holds the flags of `patch`.
//
// The game is a flag rather than a positional argument on purpose. The setup
// programs are a list, and an optional argument in front of a list cannot be
// told apart from the list's first element without guessing from its spelling.
// As a flag it is unambiguous, and leaving it out still gets you the picker.
type patchOpts struct {
	game   string
	proton string
	dryRun bool
}

func (o *patchOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
	fs.StringVar(&o.proton, "proton", "", "Proton internal `name`; default: the build assigned to the game")
	fs.BoolVar(&o.dryRun, "dry-run", false, "work out the plan, print it, change nothing")
}

// parsePatchArgs parses the flags and resolves every setup program up front, so
// a typo in the third path is reported before the first installer has run.
func parsePatchArgs(args []string) (patchOpts, []string, error) {
	var po patchOpts
	fs := newFlagSet("patch")
	po.bind(fs)
	if err := fs.Parse(args); err != nil {
		return po, nil, flagError("patch", err)
	}
	if fs.NArg() == 0 {
		return po, nil, errors.New("expected at least one argument: the setup program of a patch or DLC")
	}

	setups := make([]string, 0, fs.NArg())
	for _, arg := range fs.Args() {
		// Go's flag parsing stops at the first non-flag, so a flag after the
		// paths would otherwise surface as "cannot find …/-game".
		if strings.HasPrefix(arg, "-") {
			return po, nil, fmt.Errorf("%q comes after the setup programs: flags go first", arg)
		}
		p, err := resolveExe(arg)
		if err != nil {
			return po, nil, err
		}
		setups = append(setups, p)
	}
	return po, setups, nil
}

// cmdPatch runs more setup programs — patches, DLC — into a game that is
// already installed: the same prefix, the same directory.
//
// The prefix is what makes this a command of its own. GOG's DLC and patch
// installers find the game through the registry entry the base installer left
// inside the prefix; run anywhere else, they find nothing and offer to install
// into C:\GOG Games.
func cmdPatch(args []string) error {
	po, setups, err := parsePatchArgs(args)
	if err != nil {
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

	tree, err := shortcut.Load(inst.ShortcutsPath(account))
	if err != nil {
		return err
	}
	list := shortcut.List(tree)
	if len(list) == 0 {
		return errors.New("there are no non-Steam shortcuts: install the game first")
	}
	target, err := chooseGame(list, po.game, opts{})
	if err != nil {
		return err
	}

	gameDir := gameRoot(inst, target.ExePath)
	// Where the marker is, which is not always gameDir; without one, gameDir
	// stands in and recordPatch reports there is nothing to record into.
	mdir, ok := markerDir(inst, target.ExePath)
	if !ok {
		mdir = gameDir
	}
	compatData := inst.CompatDataPath(target.AppID)

	// ── verify ──────────────────────────────────────────────────────────
	// As with install: everything that can stop us is checked before the first
	// setup program starts, not halfway through the third.
	if _, err := exec.LookPath("umu-run"); err != nil {
		return errors.New("umu-run is not in PATH — there is nothing to run the setup program with")
	}
	if !dirExists(filepath.Join(compatData, "pfx")) {
		return fmt.Errorf("%s has no prefix yet (%s) — start it from Steam once so Proton "+
			"creates one, then run patch again", target.Name, compatData)
	}
	if pid, busy := steam.PrefixUser(compatData); busy {
		return fmt.Errorf("%s is running in its prefix (pid %d) — quit the game first: "+
			"two wine sessions on one prefix break it", target.Name, pid)
	}

	protons, err := inst.ProtonTools()
	if err != nil {
		return err
	}
	cfg, err := compat.Load(inst.ConfigPath())
	if err != nil {
		return err
	}
	assigned, _ := compat.Get(cfg, target.AppID)
	var recorded string
	if m, err := marker.Read(mdir); err == nil {
		recorded = m.Proton
	}
	proton, warning, err := patchProton(protons, po.proton, assigned.Name, recorded)
	if err != nil {
		return err
	}

	fmt.Printf("game:    %s (appid %d)\n", target.Name, target.AppID)
	fmt.Printf("dir:     %s\n", gameDir)
	fmt.Printf("prefix:  %s\n", compatData)
	fmt.Printf("proton:  %s\n", proton.Name)
	kinds := make([]installer.Kind, len(setups))
	for i, s := range setups {
		vi, _ := installer.ReadVersionInfo(s)
		kinds[i] = vi.Detect()
		fmt.Printf("setup:   %s (%s)\n", s, kinds[i])
	}
	if warning != "" {
		fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
	}

	if po.dryRun {
		fmt.Println("── dry run: nothing was changed ──")
		return nil
	}

	prefix := installer.Prefix{
		CompatData: compatData,
		SteamRoot:  inst.Root,
		ProtonPath: proton.Path,
		AppID:      target.AppID,
	}

	// The same two layers as install: the path goes in as an argument where
	// the installer type allows, and always onto the clipboard and the screen.
	// GOG's add-ons usually take it from the registry and never ask, but the
	// ones that do ask must be pointed at the game, not at C:\GOG Games.
	winPath := installer.WindowsPath(gameDir)
	copyToClipboard(winPath)
	fmt.Println()
	fmt.Println("→ If a setup program asks where the game is, it is here (already on the clipboard):")
	fmt.Printf("      %s\n", winPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var failedDeps []installer.Dependency
	for i, setup := range setups {
		fmt.Printf("\n── %d/%d: %s ──\n", i+1, len(setups), filepath.Base(setup))

		before := snapshotDir(gameDir)
		res, err := installer.Run(ctx, installer.Options{
			SetupPath: setup,
			TargetDir: gameDir,
			Kind:      kinds[i],
			Prefix:    prefix,
			Stdout:    os.Stdout,
			Stderr:    os.Stderr,
		})
		failedDeps = append(failedDeps, res.FailedDeps...)
		if err != nil {
			if ctx.Err() != nil {
				err = errors.New("interrupted")
			}
			if len(res.Unimplemented) > 0 {
				explainWineStub()
			}
			return patchFailed(setups[:i], setup, err)
		}

		// Nothing changed is the one failure the exit status does not show: the
		// setup program found no game and installed next to nothing, or into
		// drive_c.
		if snapshotDir(gameDir).equal(before) {
			fmt.Fprintln(os.Stderr, "warning: the game directory did not change. The setup program may have")
			fmt.Fprintf(os.Stderr, "         installed somewhere else — look in %s —\n", filepath.Join(prefix.WinePrefix(), "drive_c"))
			fmt.Fprintln(os.Stderr, "         or it had nothing to do.")
		}

		// After the comparison, not before: the marker lives in the game
		// directory, and writing it would count as a change.
		recordPatch(mdir, target.AppID, setup)
	}

	// Only what the installers reported: the redistributable folders a base
	// install leaves behind would show up again after every patch otherwise.
	if len(failedDeps) > 0 {
		reportDeps(target.AppID, gameDir, failedDeps)
	}

	fmt.Println()
	fmt.Printf("✓ Done. %s starts from Steam as before.\n", target.Name)
	return nil
}

// patchProton picks the Proton build to run the setup programs with.
//
// It has to be the build the prefix belongs to. Another one either upgrades the
// prefix under the game's feet or refuses it outright with "Prefix has an
// invalid version?!". The authority is config.vdf, which follows whatever the
// user chose in Steam's interface; the marker only remembers the build at
// install time, so it comes second.
func patchProton(protons []steam.Proton, flagValue, assigned, recorded string) (steam.Proton, string, error) {
	if flagValue != "" {
		p, err := findProton(protons, flagValue)
		if err != nil {
			return steam.Proton{}, "", err
		}
		var warning string
		if assigned != "" && p.Name != assigned {
			warning = fmt.Sprintf("the game runs on %s; running the setup program on %s may upgrade "+
				"or break its prefix", assigned, p.Name)
		}
		return p, warning, nil
	}

	for _, src := range []struct{ name, where string }{
		{assigned, "assigned to the game in Steam"},
		{recorded, "recorded when the game was installed"},
	} {
		if src.name == "" {
			continue
		}
		p, err := findProton(protons, src.name)
		if err != nil {
			return steam.Proton{}, "", fmt.Errorf("%s is %s but is not installed — install it, or pass -proton",
				src.name, src.where)
		}
		return p, "", nil
	}
	return steam.Proton{}, "", errors.New("no Proton build is assigned to this game — pass -proton with the build it runs on")
}

// patchFailed reports a failed run, including what had already gone in.
//
// Nothing is rolled back: the game and its prefix were there before, and a
// half-applied patch is undone by the setup program's own uninstaller or by
// reinstalling, not by deleting directories.
func patchFailed(done []string, failed string, cause error) error {
	if len(done) > 0 {
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "Already installed before the failure:")
		for _, d := range done {
			fmt.Fprintf(os.Stderr, "  %s\n", filepath.Base(d))
		}
	}
	return fmt.Errorf("%s: %w", filepath.Base(failed), cause)
}

// recordPatch adds a setup program that finished to the game's marker, right
// after it finished: if the next one fails, the list still says what went in.
//
// A game without a marker is left without one. Writing a marker would declare
// the directory gamedrop's, and that decides what `remove -files` may delete —
// not something a patch gets to settle.
func recordPatch(gameDir string, appID uint32, setup string) {
	m, err := marker.Read(gameDir)
	switch {
	case errors.Is(err, marker.ErrNotFound):
		fmt.Println("note: the game has no gamedrop marker, so the patch is not recorded")
		return
	case err != nil:
		fmt.Fprintf(os.Stderr, "warning: the patch is not recorded: %v\n", err)
		return
	case m.AppID != appID:
		fmt.Fprintf(os.Stderr, "warning: the patch is not recorded: the marker in %s belongs to appid %d\n",
			gameDir, m.AppID)
		return
	}

	m.AddPatch(setup, time.Now())
	if err := marker.Write(gameDir, m); err != nil {
		fmt.Fprintf(os.Stderr, "warning: the patch is not recorded: %v\n", err)
	}
}

// markerDir finds the directory that holds a game's marker.
//
// install writes it to the game's root. Older versions wrote it next to the
// executable, which for games keeping theirs in Binaries/ or bin/x64 is below
// the root, so that is looked at second. The root goes first: if both exist,
// the one at the root is the newer. Presence of the file is enough here: a
// corrupt marker is still the game's, and Read reports it to whoever goes on to
// use it.
func markerDir(inst *steam.Install, exePath string) (string, bool) {
	for _, dir := range []string{gameRoot(inst, exePath), filepath.Dir(exePath)} {
		if _, err := os.Stat(marker.Path(dir)); err == nil {
			return dir, true
		}
	}
	return "", false
}

// dirState is a cheap fingerprint of a directory tree: enough to tell whether a
// setup program wrote anything into it.
type dirState struct {
	files  int
	size   int64
	newest time.Time
}

func (s dirState) equal(o dirState) bool {
	return s.files == o.files && s.size == o.size && s.newest.Equal(o.newest)
}

// snapshotDir fingerprints a tree. A patch may only rewrite files in place, so
// the newest modification time is part of it, not only the count and the size.
// Unreadable entries are skipped: this feeds a warning, not a decision.
func snapshotDir(dir string) dirState {
	var s dirState
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		s.files++
		s.size += info.Size()
		if info.ModTime().After(s.newest) {
			s.newest = info.ModTime()
		}
		return nil
	})
	return s
}
