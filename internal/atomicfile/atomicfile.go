// Package atomicfile rewrites Steam's files safely.
//
// Both files this tool edits — shortcuts.vdf and config.vdf — are replaced
// whole. An interrupted write would cost the user not our game but the entire
// file: every non-Steam shortcut in one case, the client's settings in the
// other. So a write always goes through a temporary file next to the target
// followed by a rename, and a timestamped copy is taken first.
package atomicfile

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Backup copies the file next to itself with a `.bak.<timestamp>` suffix and
// returns the copy's path. A missing source is not an error and yields an empty
// path: there is nothing to copy, which is normal on a first write.
func Backup(path string) (string, error) {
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

	dst := fmt.Sprintf("%s.bak.%s", path, time.Now().Format("20060102-150405"))
	if err := os.WriteFile(dst, data, mode); err != nil {
		return "", fmt.Errorf("atomicfile: cannot write the backup %s: %w", dst, err)
	}
	return dst, nil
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

// WriteWithBackup is Backup followed by Write. It returns the backup's path,
// empty if the file did not exist yet.
func WriteWithBackup(path string, data []byte) (string, error) {
	backup, err := Backup(path)
	if err != nil {
		return "", err
	}
	if err := Write(path, data); err != nil {
		return backup, err
	}
	return backup, nil
}
