// Package atomicfile rewrites Steam's files safely.
//
// Both files this tool edits — shortcuts.vdf and config.vdf — are replaced
// whole. An interrupted write would cost the user not our game but the entire
// file: every non-Steam shortcut in one case, the client's settings in the
// other. So a write always goes through a temporary file next to the target
// followed by a rename, and a timestamped copy is taken first, into gamedrop's
// own backup directory.
package atomicfile

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// DefaultKeep is how many copies of each file are kept. Enough to step back
// through a long evening of installs; few enough that nobody has to clean up.
const DefaultKeep = 20

// Backups is where copies go before a file is overwritten, and how many stay.
//
// The copies used to sit next to the originals, as shortcuts.vdf.bak.<time> in
// Steam's own directories, and piled up there without end. They now go to a
// directory of gamedrop's own, which mirrors the original's path — so copies of
// two accounts' shortcuts.vdf never mix, and each says where it came from.
type Backups struct {
	// Dir is the root; a file's copies go to Dir/<its absolute path>/.
	Dir string
	// Keep is how many copies of each file are kept; older ones are deleted.
	// Zero or less keeps them all.
	Keep int
}

// DefaultBackups is $XDG_DATA_HOME/gamedrop/backups, which is
// ~/.local/share/gamedrop/backups unless set otherwise.
func DefaultBackups(home string) Backups {
	base := os.Getenv("XDG_DATA_HOME")
	// The spec says a relative value is invalid and must be ignored.
	if base == "" || !filepath.IsAbs(base) {
		base = filepath.Join(home, ".local", "share")
	}
	return Backups{Dir: filepath.Join(base, "gamedrop", "backups"), Keep: DefaultKeep}
}

// stamp orders copies by name: sortable, and fine enough that two writes of one
// file within a second do not overwrite each other's copy.
const stamp = "20060102-150405.000"

// Save copies the file into the backup directory, prunes the old copies, and
// returns the new copy's path. A missing source is not an error and yields an
// empty path: there is nothing to copy, which is normal on a first write.
func (b Backups) Save(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("atomicfile: cannot read %s: %w", path, err)
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}

	dir, err := b.dirFor(path)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("atomicfile: cannot create the backup directory %s: %w", dir, err)
	}
	dst := filepath.Join(dir, filepath.Base(path)+"."+time.Now().Format(stamp))
	if err := os.WriteFile(dst, data, mode); err != nil {
		return "", fmt.Errorf("atomicfile: cannot write the backup %s: %w", dst, err)
	}

	// Pruning is housekeeping: the copy that matters is already on disk, so a
	// failure here is no reason to stop the write it protects.
	b.prune(dir, filepath.Base(path))
	return dst, nil
}

// dirFor is the directory a file's copies go to: its absolute path, mirrored
// below Dir.
func (b Backups) dirFor(path string) (string, error) {
	if b.Dir == "" {
		return "", fmt.Errorf("atomicfile: no backup directory for %s", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("atomicfile: %w", err)
	}
	return filepath.Join(b.Dir, abs), nil
}

// prune deletes all but the newest Keep copies of one file. Only names of the
// form <base>.<stamp> count, so nothing else that ends up there is touched.
func (b Backups) prune(dir, base string) {
	if b.Keep <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var copies []string
	for _, e := range entries {
		if e.Type().IsRegular() && isCopy(e.Name(), base) {
			copies = append(copies, e.Name())
		}
	}
	if len(copies) <= b.Keep {
		return
	}
	slices.Sort(copies) // the stamp sorts by time
	for _, name := range copies[:len(copies)-b.Keep] {
		_ = os.Remove(filepath.Join(dir, name)) // best effort, see Save
	}
}

func isCopy(name, base string) bool {
	ts, ok := strings.CutPrefix(name, base+".")
	if !ok {
		return false
	}
	_, err := time.Parse(stamp, ts)
	return err == nil
}

// Write replaces the file's contents: a temporary file in the same directory,
// fsync, then rename. The existing file's permissions are preserved.
//
// The temporary file goes next to the target rather than into /tmp on purpose:
// rename is only atomic within one filesystem, and a Steam library may well sit
// on a separate disk.
func Write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("atomicfile: cannot create %s: %w", dir, err)
	}

	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}

	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("atomicfile: cannot create a temporary file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	// After a successful rename the file is gone and Remove does nothing; on
	// any error below it cleans up. Its own error is moot: either the file is
	// already gone or the real error is being returned.
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close() // the write error is the one worth reporting
		return fmt.Errorf("atomicfile: writing the temporary file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close() // the sync error is the one worth reporting
		return fmt.Errorf("atomicfile: flushing to disk: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("atomicfile: closing the temporary file: %w", err)
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return fmt.Errorf("atomicfile: setting permissions on the temporary file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("atomicfile: replacing %s: %w", path, err)
	}
	return nil
}

// WriteWithBackup saves a copy of the file into b and then writes it. It
// returns the copy's path, empty if the file did not exist yet. No copy, no
// write: a failed backup stops the write.
func WriteWithBackup(path string, data []byte, b Backups) (string, error) {
	backup, err := b.Save(path)
	if err != nil {
		return "", err
	}
	if err := Write(path, data); err != nil {
		return backup, err
	}
	return backup, nil
}
