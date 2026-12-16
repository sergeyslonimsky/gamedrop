package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Status is the state of the Steam client.
type Status struct {
	Running bool
	PID     int
	// Reason is what the conclusion rests on, so the message to the user can
	// say something specific.
	Reason string
}

// processComm reads a process's name. Kept in a variable so tests can replace
// it: /proc exists only on Linux, and development also happens on macOS.
var processComm = func(pid int) (string, bool) {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(data)), true
}

// CheckRunning reports whether the Steam client is running.
//
// Deliberately not `pgrep -x steam`: that matches on process name and catches
// the /usr/lib/steam/bin_steam.sh wrapper along with any unrelated script of
// the same name. The source of truth is the pid file Steam writes itself. The
// file survives a crash, so the pid is checked for life.
//
// This has to be verified before every write, not only at the start: Steam
// reads shortcuts.vdf on startup and rewrites it from memory on exit, so a
// write into a running client is thrown away.
func CheckRunning(home string) Status {
	steamDir := filepath.Join(home, ".steam")

	pidPath := filepath.Join(steamDir, "steam.pid")
	if data, err := os.ReadFile(pidPath); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && pid > 0 {
			switch comm, ok := processComm(pid); {
			case ok && strings.Contains(comm, "steam"):
				return Status{Running: true, PID: pid,
					Reason: fmt.Sprintf("process %d (%s) from %s", pid, comm, pidPath)}
			case ok:
				// The pid was recycled by another process — the file is stale.
				return Status{Reason: fmt.Sprintf("%s holds the stale pid %d (now %s)", pidPath, pid, comm)}
			}
		}
	}

	// Secondary sign: the named pipe exists while the client runs. It cannot
	// be trusted on its own — it survives a crash — but together with a live
	// pid it confirms the picture.
	if st, err := os.Stat(filepath.Join(steamDir, "steam.pipe")); err == nil {
		if st.Mode()&os.ModeNamedPipe != 0 {
			return Status{Reason: "steam.pid does not confirm a running client (steam.pipe is there, but it outlives a crash)"}
		}
	}

	return Status{Reason: "steam.pid does not point at a live process"}
}
