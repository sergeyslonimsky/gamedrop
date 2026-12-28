package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/installer"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/rollback"
	"github.com/sergeyslonimsky/gamedrop/internal/scan"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/slug"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// opts holds the flags of install and add.
type opts struct {
	name    string
	proton  string
	exePath string
	artwork bool
	yes     bool
	dryRun  bool
}

// bind defines the flags. Help renders from the same definitions, so the two
// cannot drift apart.
//
// -exe exists for install only: it skips the picker that runs after the
// installer. add takes the executable as its argument and has no picker, so
// offering the flag there would only invite the question which one wins.
func (o *opts) bind(fs *flag.FlagSet, addOnly bool) {
	fs.StringVar(&o.name, "name", "", "game `name`; default: read from the exe's resources")
	fs.StringVar(&o.proton, "proton", "", "Proton build by internal `name`, e.g. proton_11; default: newest stable")
	if !addOnly {
		fs.StringVar(&o.exePath, "exe", "", "`path` to the game exe once installed, skipping the picker")
	}
	fs.BoolVar(&o.artwork, "artwork", false, "download the covers and the icon without asking")
	fs.BoolVar(&o.yes, "yes", false, "take defaults and ask nothing")
	fs.BoolVar(&o.dryRun, "dry-run", false, "work out the plan, print it, change nothing")
}

func cmdInstall(args []string, addOnly bool) error {
	name := "install"
	if addOnly {
		name = "add"
	}
	var o opts
	fs := newFlagSet(name)
	o.bind(fs, addOnly)
	if err := fs.Parse(args); err != nil {
		return flagError(name, err)
	}
	if err := oneArg(fs, name); err != nil {
		return err
	}

	exeArg, err := resolveExe(fs.Arg(0))
	if err != nil {
		return err
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	inst := ses.inst

	// ── Phase 1: gather ──────────────────────────────────────────────────
	fmt.Println("── gather ──")

	protons, err := inst.ProtonTools()
	if err != nil {
		return err
	}
	if len(protons) == 0 {
		return errors.New("no Proton builds found")
	}

	suggested := o.name
	if suggested == "" {
		if vi, err := installer.ReadVersionInfo(exeArg); err == nil {
			suggested = vi.GameName()
		}
	}

	fixedDir := ""
	if addOnly {
		// The game already lives where it lives; take the directory from the exe.
		fixedDir = filepath.Dir(exeArg)
	}

	choice, err := gather(o, tui.FormInput{
		Name:      suggested,
		Libraries: inst.Libraries,
		Protons:   protons,
		FixedDir:  fixedDir,
	})
	if err != nil {
		return err
	}
	name, lib, installDir, proton := choice.Name, choice.Library, choice.InstallDir, choice.Proton
	dirName := filepath.Base(installDir)

	fmt.Printf("name:    %s\n", name)
	fmt.Printf("dir:     %s\n", installDir)
	fmt.Printf("proton:  %s\n", proton.Name)

	// ── Phase 2: verify ──────────────────────────────────────────────────
	fmt.Println("── verify ──")

	// Everything that could get in the way is checked before the install:
	// failing after twenty minutes of setup is the worst thing this tool
	// could do to someone.
	if !addOnly {
		if _, err := exec.LookPath("umu-run"); err != nil {
			return errors.New("umu-run is not in PATH — there is nothing to run the installer with")
		}
		owner, err := lib.InstallDirOwner(dirName)
		if err != nil {
			return err
		}
		if owner != "" {
			return fmt.Errorf("directory %q belongs to Steam app %s — pick another name", dirName, owner)
		}
	}
	// Waiting re-reads shortcuts.vdf: Steam rewrites it on exit.
	if err := ses.waitSteamClosed(o.yes); err != nil {
		return err
	}
	existing := ses.shortcuts()

	appID, err := chooseAppID(inst, existing, installDir, name)
	if err != nil {
		return err
	}

	prefix := installer.Prefix{
		CompatData: inst.CompatDataPath(appID),
		SteamRoot:  inst.Root,
		ProtonPath: proton.Path,
		AppID:      appID,
	}
	fmt.Printf("appid:   %d\n", appID)
	fmt.Printf("prefix:  %s\n", prefix.CompatData)

	if o.dryRun {
		fmt.Println("── dry run: nothing was changed ──")
		return nil
	}

	// Anything created from here on is undone if the install does not finish.
	// Directories that already existed are left alone: they are not ours.
	var plan rollback.Plan
	plan.AddRemoveDir(prefix.CompatData, !dirExists(prefix.CompatData))
	if !addOnly {
		plan.AddRemoveDir(installDir, !dirExists(installDir))
	}

	gameExe, failedDeps, err := doInstall(o, addOnly, exeArg, installDir, prefix, &plan)
	if err != nil {
		return finishFailed(o.yes, &plan, err)
	}

	// ── Phase 4: write to Steam ──────────────────────────────────────────
	fmt.Println("── write to Steam ──")

	// Again: the user may have started Steam while the installer was running.
	if err := ses.waitSteamClosed(o.yes); err != nil {
		return finishFailed(o.yes, &plan, err)
	}

	entry := shortcut.Shortcut{
		AppID:    appID,
		Name:     name,
		ExePath:  gameExe,
		StartDir: filepath.Dir(gameExe),
	}
	created, err := shortcut.Upsert(ses.tree, entry)
	if err != nil {
		return finishFailed(o.yes, &plan, err)
	}
	backup, err := ses.saveShortcuts()
	if err != nil {
		return finishFailed(o.yes, &plan, err)
	}
	fmt.Printf("shortcuts.vdf: %s%s\n", upsertVerb(created), backupNote(backup))

	cfg, err := compat.Load(inst.ConfigPath())
	if err != nil {
		return finishFailed(o.yes, &plan, err)
	}
	if err := compat.Set(cfg, appID, compat.Mapping{Name: proton.Name}); err != nil {
		return finishFailed(o.yes, &plan, err)
	}
	cfgBackup, err := ses.saveConfig(cfg)
	if err != nil {
		return finishFailed(o.yes, &plan, err)
	}
	fmt.Printf("config.vdf:    %s assigned%s\n", proton.Name, backupNote(cfgBackup))

	// The marker is what later tells our directories from everyone else's.
	// Without it `remove -files` refuses to delete anything, so a failure here
	// is worth reporting even though the install itself succeeded.
	gameDir := markerHome(installDir, gameExe)
	prevDir := gameDir
	if !marker.Exists(prevDir) {
		// A marker from before it moved to the root sits next to the executable.
		prevDir = filepath.Dir(gameExe)
	}
	if err := marker.Write(gameDir, buildMarker(prevDir, addOnly, appID, name, dirName, proton.Name, exeArg)); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
		fmt.Fprintln(os.Stderr, "         gamedrop will not recognise this directory as its own")
	} else if prevDir != gameDir {
		// Its content was carried over; leaving it would give the game two
		// markers that drift apart.
		if err := marker.Remove(prevDir); err != nil {
			fmt.Fprintf(os.Stderr, "warning: the old marker stays in %s: %v\n", prevDir, err)
		}
	}

	// Past this point there is nothing to undo: the install is complete.
	plan.Commit()

	reportDeps(appID, gameDir, failedDeps)

	// Before the closing line, which tells the user to start Steam.
	ses.offerArtwork(entry, o.artwork, o.yes)

	fmt.Println()
	fmt.Printf("✓ Done. Start Steam — %q is in your library.\n", name)
	return nil
}

// doInstall runs phase 3: create the prefix, run the installer, pick the exe.
func doInstall(o opts, addOnly bool, exeArg, installDir string, prefix installer.Prefix, plan *rollback.Plan) (string, []installer.Dependency, error) {
	if addOnly {
		return exeArg, nil, nil
	}

	fmt.Println("── install ──")

	vi, _ := installer.ReadVersionInfo(exeArg)
	kind := vi.Detect()
	fmt.Printf("installer type: %s\n", kind)

	winPath := installer.WindowsPath(installDir)
	copyToClipboard(winPath)
	fmt.Println()
	fmt.Println("→ The install path must be this one (already on the clipboard):")
	fmt.Printf("      %s\n", winPath)
	fmt.Println("  Make sure the installer's dialog shows exactly that.")
	fmt.Println()
	fmt.Println("→ Running the installer, waiting for it to finish...")

	// Ctrl+C reaches the installer through the context, so an interrupted
	// install lands on the rollback path instead of leaving debris behind.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	result, err := installer.Run(ctx, installer.Options{
		SetupPath: exeArg,
		TargetDir: installDir,
		Kind:      kind,
		Prefix:    prefix,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", result.FailedDeps, errors.New("interrupted")
		}
		if len(result.Unimplemented) > 0 {
			explainWineStub()
		}
		return "", result.FailedDeps, err
	}

	gameExe, err := pickExe(installDir, o.exePath, o.yes)
	if err != nil {
		return "", result.FailedDeps, err
	}
	return gameExe, result.FailedDeps, nil
}

// explainWineStub follows an installer that died on an unimplemented wine
// function. Not something this tool can work around: wine declares the function
// as a stub, so no Proton build implements it either. Say so, rather than let
// the user go digging through the log.
func explainWineStub() {
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "This is a wine limitation, not a problem with the game or this tool.")
	fmt.Fprintln(os.Stderr, "Trying another Proton build will not help.")
}

// finishFailed offers to undo whatever the failed install created.
//
// The user is asked rather than told: they may want to keep a half-finished
// install to retry by hand, and deleting gigabytes on their behalf right after
// something already went wrong is the wrong default.
func finishFailed(yes bool, plan *rollback.Plan, cause error) error {
	if plan.Empty() {
		return cause
	}

	fmt.Fprintf(os.Stderr, "\nInstall did not finish: %v\n", cause)
	fmt.Fprintln(os.Stderr, "\nThese were created and can be removed:")
	for _, step := range plan.Describe() {
		fmt.Fprintf(os.Stderr, "  %s\n", step)
	}

	if !interactive(yes) {
		fmt.Fprintln(os.Stderr, "\nNothing was removed — no terminal to confirm with.")
		return cause
	}

	ok, err := tui.Confirm("Remove them?")
	if err != nil || !ok {
		fmt.Fprintln(os.Stderr, "\nLeft in place.")
		return cause
	}

	if err := plan.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return cause
	}
	fmt.Fprintln(os.Stderr, "Rolled back.")
	return cause
}

// chooseAppID works out the identifier, avoiding collisions with other
// shortcuts and with prefixes that belong to someone else.
func chooseAppID(inst *steam.Install, existing []shortcut.Shortcut, installDir, name string) (uint32, error) {
	appID := shortcut.AppIDForInstall(installDir, name)

	taken := map[uint32]bool{}
	for _, s := range existing {
		if s.AppID != appID {
			taken[s.AppID] = true
		}
	}

	// The marker in the target directory names the appid this game already has.
	// Without consulting it, re-adding a game whose shortcut went missing would
	// see its own leftover prefix, mistake it for a stranger's, and pick a new
	// identifier — stranding the prefix and everything installed into it.
	var ownedByMarker uint32
	if m, err := marker.Read(installDir); err == nil {
		ownedByMarker = m.AppID
	}

	return shortcut.EnsureUnique(appID, func(id uint32) bool {
		if taken[id] {
			return true
		}
		if !dirExists(inst.CompatDataPath(id)) {
			return false
		}
		// A prefix exists. It is ours to reuse when one of our shortcuts points
		// at it, or when the game's own marker claims it.
		if id == ownedByMarker {
			return false
		}
		for _, s := range existing {
			if s.AppID == id {
				return false
			}
		}
		return true
	})
}

// gather collects the settings: through the form when there is a terminal and
// -yes was not given, otherwise from flags and defaults.
func gather(o opts, in tui.FormInput) (tui.FormResult, error) {
	if interactive(o.yes) {
		res, err := tui.RunForm(in)
		if err != nil {
			return tui.FormResult{}, err
		}
		// Flags override the form, which is handy for repeated runs.
		if o.name != "" {
			res.Name = o.name
		}
		if o.proton != "" {
			p, err := findProton(in.Protons, o.proton)
			if err != nil {
				return tui.FormResult{}, err
			}
			res.Proton = p
		}
		return res, nil
	}

	name := in.Name
	if o.name != "" {
		name = o.name
	}
	if name == "" {
		return tui.FormResult{}, errors.New("no game name: pass -name")
	}

	proton := in.Protons[0]
	if o.proton != "" {
		p, err := findProton(in.Protons, o.proton)
		if err != nil {
			return tui.FormResult{}, err
		}
		proton = p
	}

	lib := in.Libraries[0]
	installDir := in.FixedDir
	if installDir == "" {
		dirName, err := slug.Make(name)
		if err != nil {
			return tui.FormResult{}, err
		}
		installDir = lib.InstallDir(dirName)
	}
	return tui.FormResult{Name: name, Library: lib, InstallDir: installDir, Proton: proton}, nil
}

func findProton(protons []steam.Proton, want string) (steam.Proton, error) {
	for _, p := range protons {
		if p.Name == want || p.Display == want {
			return p, nil
		}
	}
	// The names are nowhere else to be seen from the command line, so the
	// refusal is where they get listed.
	names := make([]string, len(protons))
	for i, p := range protons {
		names[i] = p.Name
	}
	return steam.Proton{}, fmt.Errorf("no Proton build named %q; installed: %s", want, strings.Join(names, ", "))
}

// pickExe picks the game's executable among what the installer left in dir.
func pickExe(dir, exeFlag string, yes bool) (string, error) {
	if exeFlag != "" {
		return resolveExe(exeFlag)
	}

	found, err := scan.Executables(dir)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		fmt.Printf("No exe found under %s.\n", dir)
		fmt.Println("The installer was probably pointed somewhere else.")
		return askForExe()
	}

	if !interactive(yes) {
		// Without a terminal, take the best ranked: not junk, largest.
		return found[0].Path, nil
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

// reportDeps prints the dependency hint.
//
// The installer's own output is the primary source: InnoSetup deletes the
// redistributables it unpacked as soon as it is done with them, so looking for
// them in the directory afterwards is almost always too late (seen on
// Torchlight II, whose __redist directory was gone by the end of the install).
func reportDeps(appID uint32, gameDir string, failed []installer.Dependency) {
	if len(failed) > 0 {
		fmt.Println()
		fmt.Println("The installer could not install these dependencies into the prefix:")
		for _, d := range failed {
			if d.Verb != "" {
				fmt.Printf("  %-28s → protontricks %d %s\n", d.Exe, appID, d.Verb)
			} else {
				fmt.Printf("  %-28s → pick a protontricks verb by hand\n", d.Exe)
			}
		}
		fmt.Println("Try these only if the game does not start. Some verbs — dotnet35 above all —")
		fmt.Println("break a Proton prefix more often than they fix it. The prefix is disposable:")
		fmt.Println("delete compatdata/<appid> and Proton builds a fresh one on the next launch.")
		return
	}

	if redists, err := scan.RedistDirs(gameDir); err == nil && len(redists) > 0 {
		fmt.Println()
		fmt.Println("Dependency folders were left next to the game:")
		for _, r := range redists {
			fmt.Printf("  %s\n", r)
		}
		fmt.Printf("If the game does not start, try: protontricks %d <verb>\n", appID)
	}
}

// buildMarker assembles the marker to write.
//
// prevDir is where an earlier marker for this game may be; the new one is
// written by the caller, possibly somewhere else.
//
// Source records how the directory came to be, not which command ran last. So
// `add` over a directory gamedrop installed keeps the install on record: the
// shortcut may have gone missing and been restored with `add`, but gamedrop
// still created those files and can still clean them up. Downgrading the marker
// would lock `remove -files` out of the game for good.
//
// The patches recorded for the same appid are carried over too: they went into
// this directory and this prefix, and a repeated install or add does not undo
// them.
func buildMarker(prevDir string, addOnly bool, appID uint32, name, slug, proton, setupExe string) marker.Marker {
	m := marker.Marker{
		AppID:     appID,
		Name:      name,
		Slug:      slug,
		Source:    marker.SourceInstall,
		Proton:    proton,
		Installer: setupExe,
	}
	prev, err := marker.Read(prevDir)
	samePrev := err == nil && prev.AppID == appID
	if samePrev {
		m.Patches = prev.Patches
	}
	if !addOnly {
		return m
	}

	// `add` did not create the directory, unless a previous install did.
	m.Source = marker.SourceAdd
	m.Installer = ""
	if samePrev && prev.CreatedByInstall() {
		m.Source = marker.SourceInstall
		m.Installer = prev.Installer
	}
	return m
}

// markerHome is the directory the marker goes into: the root of the install,
// whatever depth the executable sits at.
//
// It used to go next to the executable. For games that keep it in Binaries/ or
// bin/x64 that put the marker below the root, where `remove` would not accept
// it as proof for the directory and `list` would not find a game that lost its
// shortcut — both look one level under steamapps/common.
//
// An executable outside the install directory — the installer went elsewhere
// and the user typed the real path — keeps the marker next to it: the install
// directory is then not where the game is.
func markerHome(installDir, gameExe string) string {
	if pathutil.Within(installDir, gameExe) {
		return installDir
	}
	return filepath.Dir(gameExe)
}

func upsertVerb(created bool) string {
	if created {
		return "entry added"
	}
	return "entry updated"
}
