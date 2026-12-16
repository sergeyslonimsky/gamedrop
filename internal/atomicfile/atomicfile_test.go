package atomicfile

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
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

func TestBackupsSave(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "shortcuts.vdf")
	orig := []byte("original contents")
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	b := Backups{Dir: filepath.Join(t.TempDir(), "backups"), Keep: DefaultKeep}

	dst, err := b.Save(path)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if dst == "" {
		t.Fatal("backup path is empty")
	}
	// Into gamedrop's directory, under the original's path — not next to it.
	if want := filepath.Join(b.Dir, path); filepath.Dir(dst) != want {
		t.Errorf("backup in %s, want %s", filepath.Dir(dst), want)
	}
	if leftovers, _ := filepath.Glob(path + ".*"); len(leftovers) != 0 {
		t.Errorf("copies left next to the original: %v", leftovers)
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

// Old copies go, the newest Keep stay, and nothing that is not a copy of this
// file is touched.
func TestBackupsPrune(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.vdf")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := Backups{Dir: t.TempDir(), Keep: 3}
	dir, err := b.dirFor(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Five older copies, plus files that only look related.
	for _, name := range []string{
		"config.vdf.20260101-100000.000",
		"config.vdf.20260102-100000.000",
		"config.vdf.20260103-100000.000",
		"config.vdf.20260104-100000.000",
		"config.vdf.20260105-100000.000",
		"config.vdf.notes",
		"README",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	newest, err := b.Save(path)
	if err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	want := []string{
		"README",
		"config.vdf.20260104-100000.000",
		"config.vdf.20260105-100000.000",
		filepath.Base(newest),
		"config.vdf.notes",
	}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Errorf("left %v, want %v", names, want)
	}
}

func TestDefaultBackups(t *testing.T) {
	// Not parallel: it sets an environment variable.
	t.Setenv("XDG_DATA_HOME", "")
	if got := DefaultBackups("/home/u").Dir; got != "/home/u/.local/share/gamedrop/backups" {
		t.Errorf("default = %s", got)
	}
	t.Setenv("XDG_DATA_HOME", "/data")
	if got := DefaultBackups("/home/u").Dir; got != "/data/gamedrop/backups" {
		t.Errorf("with XDG_DATA_HOME = %s", got)
	}
	// A relative XDG_DATA_HOME is invalid by the spec and ignored.
	t.Setenv("XDG_DATA_HOME", "relative/dir")
	if got := DefaultBackups("/home/u").Dir; got != "/home/u/.local/share/gamedrop/backups" {
		t.Errorf("with a relative XDG_DATA_HOME = %s", got)
	}
}

// On a first write there is nothing to copy, and that is not an error: the user
// may have no non-Steam games and therefore no shortcuts.vdf.
func TestBackupMissingFileIsNotAnError(t *testing.T) {
	t.Parallel()

	b := Backups{Dir: t.TempDir(), Keep: DefaultKeep}
	dst, err := b.Save(filepath.Join(t.TempDir(), "no-such-file.vdf"))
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

	b := Backups{Dir: t.TempDir(), Keep: DefaultKeep}
	backup, err := WriteWithBackup(path, []byte("after"), b)
	if err != nil {
		t.Fatalf("WriteWithBackup: %v", err)
	}

	if got, _ := os.ReadFile(path); string(got) != "after" {
		t.Errorf("main file = %q", got)
	}
	if got, _ := os.ReadFile(backup); string(got) != "before" {
		t.Errorf("backup = %q, want \"before\"", got)
	}
}

// No copy, no write: a backup that cannot be taken stops the write.
func TestWriteWithBackupNeedsTheBackup(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.vdf")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A file where the backup directory should be.
	blocker := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := WriteWithBackup(path, []byte("after"), Backups{Dir: blocker, Keep: 1}); err == nil {
		t.Fatal("the write went ahead without a backup")
	}
	if got, _ := os.ReadFile(path); string(got) != "before" {
		t.Errorf("file = %q, want it untouched", got)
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
