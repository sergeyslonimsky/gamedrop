package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCreatesFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "new.vdf")
	if err := Write(path, []byte("contents")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "contents" {
		t.Errorf("contents = %q", got)
	}
}

func TestWriteLeavesNoTempFiles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.vdf")
	if err := Write(path, []byte("x")); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.vdf" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("leftovers in the directory: %v", names)
	}
}

// An existing file's permissions must survive the replacement: Steam ships
// shortcuts.vdf as 0755, and there is no reason to change that.
func TestWritePreservesMode(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "shortcuts.vdf")
	if err := os.WriteFile(path, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("new")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Errorf("mode %o, want 755", got)
	}
}

func TestBackup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "shortcuts.vdf")
	orig := []byte("original contents")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	dst, err := Backup(path)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if dst == "" {
		t.Fatal("backup path is empty")
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, orig) {
		t.Error("backup does not match the original")
	}
	// The original stays put: Backup copies rather than renames.
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the source file disappeared: %v", err)
	}
}

// On a first write there is nothing to copy, and that is not an error: the user
// may have no non-Steam games and therefore no shortcuts.vdf.
func TestBackupMissingFileIsNotAnError(t *testing.T) {
	t.Parallel()

	dst, err := Backup(filepath.Join(t.TempDir(), "no-such-file.vdf"))
	if err != nil {
		t.Errorf("Backup of a missing file returned an error: %v", err)
	}
	if dst != "" {
		t.Errorf("a missing file produced the backup path %q", dst)
	}
}

func TestWriteWithBackup(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.vdf")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}

	backup, err := WriteWithBackup(path, []byte("after"))
	if err != nil {
		t.Fatalf("WriteWithBackup: %v", err)
	}

	if got, _ := os.ReadFile(path); string(got) != "after" {
		t.Errorf("main file = %q", got)
	}
	if got, _ := os.ReadFile(backup); string(got) != "before" {
		t.Errorf("backup = %q, want \"before\"", got)
	}

	matches, _ := filepath.Glob(path + ".bak.*")
	if len(matches) != 1 {
		t.Errorf("%d backups, want 1", len(matches))
	}
}

// The directory may not exist yet: userdata/<id>/config appears together with
// the first shortcut.
func TestWriteCreatesMissingDir(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "userdata", "115488248", "config", "shortcuts.vdf")
	if err := Write(path, []byte("x")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("file was not created: %v", err)
	}
}
