package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/mattn/go-isatty"

	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
)

// interactive reports whether screens can be shown: a real terminal is needed,
// otherwise the tool has to work from flags (scripts, CI, ssh without a tty).
// yes is the -yes flag, which turns every screen off on purpose.
//
// This checks isatty and opens /dev/tty rather than testing ModeCharDevice:
// /dev/null is a character device too, so `cmd < /dev/null` would pass that
// test and bubbletea would then fail with "could not open a new TTY".
func interactive(yes bool) bool {
	if yes {
		return false
	}
	if !isatty.IsTerminal(os.Stdin.Fd()) && !isatty.IsCygwinTerminal(os.Stdin.Fd()) {
		return false
	}
	f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	// Only the open was the test; a failing close of a probe changes nothing.
	_ = f.Close()
	return true
}

// ensureSteamClosed waits until the user closes Steam.
//
// Called before every write rather than once at the start: Steam may have been
// started while an installer was running, and it reads shortcuts.vdf on
// startup and rewrites it from memory on exit, so a write into a running
// client is thrown away. Callers go through session.waitSteamClosed, which
// also re-reads the file Steam may just have rewritten.
func ensureSteamClosed(home string, yes bool) error {
	st := steam.CheckRunning(home)
	if !st.Running {
		return nil
	}

	if !interactive(yes) {
		return fmt.Errorf("cannot continue while Steam is running (pid %d) — close it and run the command again:\n  %s",
			st.PID, st.Reason)
	}

	err := tui.WaitForSteamClosed(func() (bool, int) {
		s := steam.CheckRunning(home)
		return s.Running, s.PID
	})
	if errors.Is(err, tui.ErrCanceled) {
		return errors.New("cancelled: Steam has to be closed")
	}
	return err
}

// confirmRemoval asks before deleting. Without a terminal there is no silent
// yes: scripts have -yes for that.
func confirmRemoval() (bool, error) {
	if !interactive(false) {
		return false, errors.New("no terminal to confirm with: pass -yes if you are sure")
	}
	return tui.Confirm("Remove the above?")
}

func ask(prompt, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", prompt, def)
	} else {
		fmt.Printf("%s: ", prompt)
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return def
	}
	if line = strings.TrimSpace(line); line != "" {
		return line
	}
	return def
}

func askForExe() (string, error) {
	manual := ask("Path to the game exe", "")
	if manual == "" {
		return "", errors.New("no game exe chosen")
	}
	return resolveExe(manual)
}

// copyToClipboard is best effort: a missing wl-copy is no reason to stop an
// install, the path is printed on screen anyway.
func copyToClipboard(s string) {
	for _, tool := range [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}} {
		if _, err := exec.LookPath(tool[0]); err != nil {
			continue
		}
		cmd := exec.Command(tool[0], tool[1:]...)
		cmd.Stdin = strings.NewReader(s)
		if err := cmd.Run(); err == nil {
			return
		}
	}
}
