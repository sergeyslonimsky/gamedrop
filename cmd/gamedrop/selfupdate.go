package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/selfupdate"
)

// selfUpdateOpts holds the flags of `self-update`.
type selfUpdateOpts struct {
	check bool
	force bool
}

func (o *selfUpdateOpts) bind(fs *flag.FlagSet) {
	fs.BoolVar(&o.check, "check", false, "only say whether a newer release exists")
	fs.BoolVar(&o.force, "force", false, "install the latest release even if it is not newer")
}

// cmdSelfUpdate replaces the gamedrop binary that is running with the newest
// release, in place: the same path, whatever directory it was put in.
func cmdSelfUpdate(args []string) error {
	var o selfUpdateOpts
	fs := newFlagSet("self-update")
	o.bind(fs)
	if err := fs.Parse(args); err != nil {
		return flagError("self-update", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q: self-update takes only flags", fs.Arg(0))
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("releases are built for Linux only, and this is %s", runtime.GOOS)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	src := selfupdate.New()
	latest, err := src.Latest(ctx)
	if err != nil {
		return err
	}
	current := versionString()
	// The tag is v0.2.0, a release build calls itself 0.2.0: one spelling.
	shown := strings.TrimPrefix(latest, "v")
	fmt.Printf("current: %s\n", strings.TrimPrefix(current, "v"))
	fmt.Printf("latest:  %s\n", shown)

	update, err := needsUpdate(current, latest, o.force)
	if err != nil {
		return err
	}
	if !update {
		fmt.Println("✓ Up to date.")
		return nil
	}
	if o.check {
		fmt.Println("A newer release is out: run `gamedrop self-update`.")
		return nil
	}

	self, err := executablePath()
	if err != nil {
		return err
	}

	asset := selfupdate.AssetName(runtime.GOARCH)
	fmt.Printf("\nDownloading %s…\n", asset)
	bin, err := src.Download(ctx, latest, runtime.GOARCH)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(bin, []byte("\x7fELF")) {
		return fmt.Errorf("the gamedrop in %s is not a Linux executable — nothing was replaced", asset)
	}

	// Atomic: a temporary file beside the binary, then a rename. The running
	// process keeps its old inode, and an interrupted update leaves the old
	// binary whole. The file's mode is kept.
	if err := atomicfile.Write(self, bin); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("cannot replace %s: no write access to %s — if a package manager "+
				"installed it, update it the same way: %w", self, filepath.Dir(self), err)
		}
		return err
	}
	fmt.Printf("\n✓ Updated %s: %s → %s\n", self, strings.TrimPrefix(current, "v"), shown)
	return nil
}

// needsUpdate decides whether to install latest over current.
//
// A development build ("dev") has no release to compare with; it is replaced
// only when asked, so a build someone made on purpose is not swapped for a
// release behind their back. A `go install` of a commit carries a
// pseudo-version, which orders before the release it leads up to.
func needsUpdate(current, latest string, force bool) (bool, error) {
	if force {
		return true, nil
	}
	if current == "dev" {
		return false, fmt.Errorf("this is a development build, which has no release to compare with — "+
			"pass -force to replace it with %s", latest)
	}
	newer, err := selfupdate.Newer(current, latest)
	if err != nil {
		return false, fmt.Errorf("%w — pass -force to install %s anyway", err, latest)
	}
	return newer, nil
}

// executablePath is the file to replace: the binary itself, not a symlink to
// it, so a link in ~/.local/bin pointing elsewhere keeps working.
func executablePath() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot tell where gamedrop is installed: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	return self, nil
}
