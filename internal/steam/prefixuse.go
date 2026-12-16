package steam

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
)

// PrefixUser reports a live process that runs inside the given compatdata
// directory, and its pid.
//
// Two wine sessions on one prefix do not mix: they fight over the registry
// files and the wineserver, and an installer writing into a prefix the game is
// running from can leave either of them broken. Steam itself refuses to launch
// a second copy for the same reason.
//
// The test is the environment rather than the process name. Proton, umu and
// every wine process they start carry STEAM_COMPAT_DATA_PATH, whatever the
// executable happens to be called — the game's own name, wine64-preloader,
// pressure-vessel. Only our own processes' environments are readable, which is
// exactly the set Steam launches for this user.
func PrefixUser(compatData string) (int, bool) {
	return prefixUser("/proc", compatData)
}

func prefixUser(procDir, compatData string) (int, bool) {
	want := canonical(compatData)

	entries, err := os.ReadDir(procDir)
	if err != nil {
		// No /proc, so no way to tell. Saying "free" is the lesser evil: the
		// check is a guard, not a precondition the work depends on.
		return 0, false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == os.Getpid() {
			continue
		}
		env, err := os.ReadFile(filepath.Join(procDir, e.Name(), "environ"))
		if err != nil {
			continue
		}
		if v, ok := envValue(env, "STEAM_COMPAT_DATA_PATH"); ok && canonical(v) == want {
			return pid, true
		}
	}
	return 0, false
}

// envValue finds a variable in a NUL-separated environ block.
func envValue(environ []byte, name string) (string, bool) {
	prefix := []byte(name + "=")
	for kv := range bytes.SplitSeq(environ, []byte{0}) {
		if v, ok := bytes.CutPrefix(kv, prefix); ok {
			return string(v), true
		}
	}
	return "", false
}

// canonical spells a path one way: Steam stores resolved paths, while ours may
// come through the /home → /var/home symlink of Fedora Atomic.
func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}
