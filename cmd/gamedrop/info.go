package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

// infoOpts holds the flags of `info`.
type infoOpts struct {
	game string
}

func (o *infoOpts) bind(fs *flag.FlagSet) {
	bindGame(fs, &o.game)
}

// cmdInfo shows everything known about one game, gathered from where it
// already lives: the shortcut and the Proton assignment in Steam's files, the
// directories on disk, and the game's marker. Nothing is written, so Steam may
// stay open.
func cmdInfo(args []string) error {
	var opt infoOpts
	fs := newFlagSet("info")
	opt.bind(fs)
	if err := fs.Parse(args); err != nil {
		return flagError("info", err)
	}
	if err := noArgs(fs); err != nil {
		return err
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	g, err := ses.pickGame(opt.game, false)
	if err != nil {
		return err
	}
	collectInfo(ses.inst, g).render(os.Stdout)
	return nil
}

// gameInfo is what info prints, gathered apart from the printing so the
// layout can be tested without a Steam installation.
type gameInfo struct {
	game

	exeMissing bool
	dirSize    string // "(2.1 GB)", empty when unknown
	hasPrefix  bool
	prefixSize string
	runningPID int // a process in the prefix, 0 for none

	// assigned is the Proton build in config.vdf: what Steam will start the
	// game with. Empty means none, so the game starts without Proton.
	assigned string
	// assignedDisplay is its human name, empty when the build is not
	// installed — Steam then silently starts the game without it.
	assignedDisplay string

	marker    marker.Marker
	markerErr error // marker.ErrNotFound for a game gamedrop does not manage
}

func collectInfo(inst *steam.Install, g game) gameInfo {
	i := gameInfo{game: g, exeMissing: !fileExists(g.ExePath)}
	if dirExists(g.dir) {
		i.dirSize = dirSize(g.dir)
	}
	if dirExists(filepath.Join(g.compatData, "pfx")) {
		i.hasPrefix = true
		i.prefixSize = dirSize(g.compatData)
		i.runningPID, _ = steam.PrefixUser(g.compatData)
	}

	if cfg, err := compat.Load(inst.ConfigPath()); err == nil {
		if m, ok := compat.Get(cfg, g.AppID); ok {
			i.assigned = m.Name
		}
	}
	if i.assigned != "" {
		if protons, err := inst.ProtonTools(); err == nil {
			if p, err := findProton(protons, i.assigned); err == nil {
				i.assignedDisplay = p.Display
			}
		}
	}

	i.marker, i.markerErr = g.marker()
	return i
}

func (i gameInfo) render(w io.Writer) {
	var b strings.Builder
	row := func(label, value string) { fmt.Fprintf(&b, "  %-11s %s\n", label, value) }
	more := func(value string) { fmt.Fprintf(&b, "  %-11s %s\n", "", value) }

	fmt.Fprintf(&b, "%s  (appid %d)\n\n", i.Name, i.AppID)

	exe := i.ExePath
	if i.exeMissing {
		exe += "  ! missing — `gamedrop set-exe` points the shortcut elsewhere"
	}
	row("executable", exe)
	row("directory", strings.TrimSpace(i.dir+" "+i.dirSize))

	switch {
	case !i.hasPrefix:
		row("prefix", i.compatData+"  not created yet: Proton makes it on the first start")
	case i.runningPID != 0:
		row("prefix", strings.TrimSpace(i.compatData+" "+i.prefixSize))
		more(fmt.Sprintf("in use by pid %d — the game is running", i.runningPID))
	default:
		row("prefix", strings.TrimSpace(i.compatData+" "+i.prefixSize))
	}

	switch {
	case i.assigned == "":
		row("proton", "none assigned — Steam starts the game without Proton")
	case i.assignedDisplay == "":
		row("proton", i.assigned+"  ! not installed — Steam ignores the assignment")
	default:
		row("proton", fmt.Sprintf("%s (%s)", i.assigned, i.assignedDisplay))
	}

	switch {
	case errors.Is(i.markerErr, marker.ErrNotFound):
		row("source", "not managed by gamedrop: no "+marker.FileName)
	case i.markerErr != nil:
		row("source", fmt.Sprintf("%s is unreadable: %v", marker.FileName, i.markerErr))
	default:
		m := i.marker
		date := m.InstalledAt.Local().Format("2006-01-02")
		if m.CreatedByInstall() {
			row("source", "installed by gamedrop on "+date)
		} else {
			row("source", "added with `add` on "+date+"; the directory is not gamedrop's")
		}
		if m.Installer != "" {
			more("from " + m.Installer)
		}
		// The build recorded at install time only matters once it differs from
		// the one Steam now uses: then the prefix was made by another Proton.
		if m.Proton != "" && m.Proton != i.assigned {
			more("the prefix was created with " + m.Proton)
		}
		row("marker", marker.Path(i.markerAt))

		if len(m.Patches) == 0 {
			row("patches", "none")
		}
		for n, p := range m.Patches {
			line := p.InstalledAt.Local().Format("2006-01-02") + "  " + filepath.Base(p.Installer)
			if n == 0 {
				row("patches", line)
			} else {
				more(line)
			}
		}
	}

	_, _ = io.WriteString(w, b.String())
}
