// Package installer runs a Windows setup program inside a Steam prefix through
// umu-run, and reads VERSIONINFO to suggest the game's name.
package installer

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Prefix describes the prefix the installer runs in. The layout mirrors what
// Steam itself produces, otherwise Proton will not find the paths it expects.
type Prefix struct {
	// CompatData is <steam>/steamapps/compatdata/<appid>.
	CompatData string
	// SteamRoot is the Steam installation root.
	SteamRoot string
	// ProtonPath is the directory of the chosen Proton build.
	ProtonPath string
	// AppID identifies the game to umu. Its only job here is to keep prefixes
	// apart: umu falls back to ~/Games/umu/<GAMEID> when it cannot place the
	// prefix itself, and a constant id would make every game share one.
	AppID uint32
}

// WinePrefix is the prefix directory itself, inside compatdata.
func (p Prefix) WinePrefix() string { return filepath.Join(p.CompatData, "pfx") }

// Env assembles the environment for umu-run.
//
// WINEPREFIX is the compatdata directory itself, NOT compatdata/pfx. umu passes
// the value straight through to Proton as the compat data path, and Proton then
// creates the prefix in a `pfx` subdirectory of it — which is exactly Steam's
// layout. Both other spellings were tried on a live machine and both are wrong:
//
//   - WINEPREFIX=<compatdata>/pfx puts the prefix in <compatdata>/pfx/pfx, and
//     the bookkeeping files tracked_files, version and config_info in
//     <compatdata>/pfx instead of <compatdata>. The installer runs fine, so
//     nothing looks wrong until Steam launches the game, looks for
//     <compatdata>/tracked_files and dies with FileNotFoundError.
//
//   - Leaving WINEPREFIX unset does not make Proton derive the path from
//     STEAM_COMPAT_DATA_PATH. umu falls back to its own default,
//     ~/Games/umu/<GAMEID>, so the prefix is created in the wrong place
//     entirely — and with a constant GAMEID every game would share it. That
//     shared prefix then accumulates conflicting Proton versions until an
//     install fails with "Prefix has an invalid version?!".
//
// GAMEID carries the appid rather than a constant, so that even if umu ever
// falls back to its own directory again, prefixes stay separate per game. Our
// appids always have the high bit set, so they never collide with a real Steam
// appid and umu finds no title-specific fixes for them — which is what we want
// for a third-party installer.
func (p Prefix) Env() []string {
	return []string{
		"WINEPREFIX=" + p.CompatData,
		"STEAM_COMPAT_DATA_PATH=" + p.CompatData,
		"STEAM_COMPAT_CLIENT_INSTALL_PATH=" + p.SteamRoot,
		"PROTONPATH=" + p.ProtonPath,
		"GAMEID=" + strconv.FormatUint(uint64(p.AppID), 10),
	}
}

// WindowsPath turns a host path into the form a program inside the prefix
// understands.
//
// Z: in wine is the host filesystem's root. It always exists, and it is how the
// installer sees a directory outside the prefix.
func WindowsPath(hostPath string) string {
	return "Z:" + strings.ReplaceAll(hostPath, "/", `\`)
}

// InstallArgs returns arguments that may set the install path — best effort,
// based on the detected installer type.
//
// Silent modes (/SILENT, /VERYSILENT, /NOGUI) are never passed: the installer's
// UI is always shown, because installers do not only come from GOG and silent
// mode often skips the redistributables and gives no chance to accept an EULA.
// /NOCANCEL is not passed either — the user has to be able to abort.
func InstallArgs(kind Kind, targetDir string) []string {
	win := WindowsPath(targetDir)
	switch kind {
	case KindInno:
		// /SP- drops the opening "This will install…" prompt.
		return []string{"/SP-", "/DIR=" + win}
	case KindNSIS:
		// NSIS does not understand quotes at all, so with spaces in the path
		// the argument is useless; let the user type the path instead.
		if strings.ContainsAny(targetDir, " \t") {
			return nil
		}
		// /D= must come last and unquoted.
		return []string{"/D=" + win}
	default:
		return nil
	}
}

// Options configures a run.
type Options struct {
	// SetupPath is the installer exe.
	SetupPath string
	// TargetDir is the install directory on the host.
	TargetDir string
	// Kind is the installer type used to pass the path; KindUnknown is fine.
	Kind Kind
	// Prefix is where everything happens.
	Prefix Prefix
	// Env holds extra variables, for instance the graphical session's when the
	// process is not started from it.
	Env []string
	// Stdout and Stderr receive umu-run's output; nil discards it.
	Stdout, Stderr io.Writer
}

// Result is what became known over the course of the install.
type Result struct {
	// FailedDeps are dependencies the installer tried to place inside the
	// prefix and could not. They are usually why a game does not start later.
	FailedDeps []Dependency
	// Unimplemented lists wine functions the installer called that wine only
	// declares as stubs. Wine aborts on those, so this explains a failure that
	// otherwise reads as a bare "exit status 1".
	Unimplemented []string
}

// Run creates the prefix if needed and runs the installer, waiting for it.
//
// The process's working directory is the installer's own directory. That is
// mandatory and covers the whole class of multi-file distributions: GOG's
// multi-part installers (setup.exe plus setup-1.bin and friends), unpacked
// archives, disc rips with subfolders. Through Z: the installer sees its own
// directory in full.
func Run(ctx context.Context, opts Options) (Result, error) {
	if _, err := exec.LookPath("umu-run"); err != nil {
		return Result{}, fmt.Errorf("installer: umu-run is not in PATH: %w", err)
	}
	if _, err := os.Stat(opts.SetupPath); err != nil {
		return Result{}, fmt.Errorf("installer: the setup program is unreachable: %w", err)
	}
	if _, err := os.Stat(opts.Prefix.ProtonPath); err != nil {
		return Result{}, fmt.Errorf("installer: Proton is unreachable: %w", err)
	}
	if err := os.MkdirAll(opts.Prefix.CompatData, 0o755); err != nil {
		return Result{}, fmt.Errorf("installer: cannot create %s: %w", opts.Prefix.CompatData, err)
	}
	if err := os.MkdirAll(opts.TargetDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("installer: cannot create %s: %w", opts.TargetDir, err)
	}

	args := append([]string{opts.SetupPath}, InstallArgs(opts.Kind, opts.TargetDir)...)

	cmd := exec.CommandContext(ctx, "umu-run", args...)
	// No shell and separate arguments: paths with spaces are safe.
	cmd.Dir = filepath.Dir(opts.SetupPath)
	cmd.Env = append(os.Environ(), opts.Prefix.Env()...)
	cmd.Env = append(cmd.Env, opts.Env...)

	// The installer's output passes straight through while the messages about
	// dependencies that failed to install are picked out of it.
	watcher := newDepWatcher()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, fmt.Errorf("installer: stdout: %w", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Result{}, fmt.Errorf("installer: stderr: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("installer: cannot start umu-run: %w", err)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); watcher.watch(stdout, opts.Stdout) }()
	go func() { defer wg.Done(); watcher.watch(stderr, opts.Stderr) }()
	wg.Wait()

	res := Result{
		FailedDeps:    watcher.result(),
		Unimplemented: watcher.unimplementedCalls(),
	}
	if err := cmd.Wait(); err != nil {
		if len(res.Unimplemented) > 0 {
			return res, fmt.Errorf(
				"installer: this setup program calls %s, which wine does not implement — "+
					"wine aborts on such calls, and no Proton build can help because the "+
					"function is a stub in wine itself. This installer cannot run here",
				strings.Join(res.Unimplemented, ", "))
		}
		return res, fmt.Errorf("installer: umu-run failed: %w", err)
	}
	return res, nil
}

// Program is something to start inside an existing prefix: a game's launcher or
// settings tool, an uninstaller, a mod manager.
type Program struct {
	// Exe is the program on the host.
	Exe string
	// Args go to the program as they are.
	Args []string
	// Prefix is the game's prefix; it must already exist.
	Prefix Prefix
	// Stdin, Stdout and Stderr are the program's; nil means none.
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Launch runs a program in an existing prefix and waits for it.
//
// Unlike Run it creates nothing and watches for nothing: the prefix is the
// game's, already set up, and the program is not installing anything. The
// working directory is the program's own, as Steam does for a game: launchers
// and settings tools open their data files by relative path.
func Launch(ctx context.Context, p Program) error {
	if _, err := exec.LookPath("umu-run"); err != nil {
		return fmt.Errorf("installer: umu-run is not in PATH: %w", err)
	}
	if _, err := os.Stat(p.Exe); err != nil {
		return fmt.Errorf("installer: the program is unreachable: %w", err)
	}
	if _, err := os.Stat(p.Prefix.WinePrefix()); err != nil {
		return fmt.Errorf("installer: the prefix is unreachable: %w", err)
	}
	if _, err := os.Stat(p.Prefix.ProtonPath); err != nil {
		return fmt.Errorf("installer: Proton is unreachable: %w", err)
	}

	cmd := exec.CommandContext(ctx, "umu-run", append([]string{p.Exe}, p.Args...)...)
	cmd.Dir = filepath.Dir(p.Exe)
	cmd.Env = append(os.Environ(), p.Prefix.Env()...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.Stdin, p.Stdout, p.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("installer: umu-run failed: %w", err)
	}
	return nil
}
