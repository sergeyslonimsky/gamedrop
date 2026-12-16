package main

import (
	"fmt"
	"os"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

func cmdList(args []string) error {
	fs := newFlagSet("list")
	if err := fs.Parse(args); err != nil {
		return flagError("list", err)
	}

	ses, err := openSession()
	if err != nil {
		return err
	}
	// A missing or unreadable config.vdf only blanks the tool column.
	cfg, cfgErr := compat.Load(ses.inst.ConfigPath())

	list := ses.shortcuts()
	for _, s := range list {
		tool := "—"
		if cfgErr == nil {
			if m, ok := compat.Get(cfg, s.AppID); ok {
				tool = m.Name
			}
		}
		state := "✓"
		if !fileExists(s.ExePath) {
			state = "!"
		}
		// A dot marks the games gamedrop manages: those are the ones it knows
		// how to clean up. Their marker also counts the patches and DLC.
		ours := " "
		patches := 0
		if m, err := ses.game(s).marker(); err == nil {
			ours = "•"
			patches = len(m.Patches)
		}
		fmt.Printf("%s%s %-11d %-28s %-22s %s\n",
			state, ours, s.AppID, listName(s.Name, patches, 28), tool, s.ExePath)
	}
	if len(list) == 0 {
		fmt.Println("no non-Steam shortcuts")
	}

	reportOrphans(ses.inst, list)
	return nil
}

// listName fits a game's name into its column, with "+N" for the patches and
// DLC installed on top. The count is kept whole and the name gives way: "+3"
// cut to "+" would say nothing.
func listName(name string, patches, width int) string {
	if patches == 0 {
		return tui.Truncate(name, width)
	}
	suffix := fmt.Sprintf(" +%d", patches)
	return tui.Truncate(name, width-len(suffix)) + suffix
}

// reportOrphans lists games gamedrop installed that no longer have a shortcut.
//
// This is the marker's second job. A shortcut can go missing without the game
// going anywhere: Steam rewrites shortcuts.vdf from memory on exit, so a write
// into a running client is lost; restoring an older backup drops whatever came
// after it; and removing a shortcut without -files leaves the game on disk on
// purpose. In every case gigabytes sit there with nothing pointing at them, and
// nothing else on the system knows they are a game.
func reportOrphans(inst *steam.Install, list []shortcut.Shortcut) {
	haveShortcut := make(map[uint32]bool, len(list))
	for _, s := range list {
		haveShortcut[s.AppID] = true
	}

	var orphans []marker.Found
	for _, lib := range inst.Libraries {
		found, err := marker.Scan(lib.Common())
		if err != nil {
			// A library that cannot be read is worth a word, but not a failure:
			// the shortcuts above printed fine.
			fmt.Fprintf(os.Stderr, "warning: %v\n", err)
			continue
		}
		for _, f := range found {
			if !haveShortcut[f.AppID] {
				orphans = append(orphans, f)
			}
		}
	}
	if len(orphans) == 0 {
		return
	}

	fmt.Printf("\n%d game(s) gamedrop installed have no shortcut:\n", len(orphans))
	for _, o := range orphans {
		fmt.Printf("  %-11d %-28s %s\n", o.AppID, tui.Truncate(o.Name, 28), o.Dir)
	}
	fmt.Println("\nTo put one back in the library without reinstalling:")
	fmt.Printf("  gamedrop add -name %q <the game's exe>\n", orphans[0].Name)
}
