package pathutil

import (
	"os"
	"path/filepath"
	"testing"
)

// link builds root/real/game and root/alias → real, the shape of /home and
// /var/home on Fedora Atomic.
func link(t *testing.T) (real, alias string) {
	t.Helper()

	root := t.TempDir()
	real = filepath.Join(root, "real")
	if err := os.MkdirAll(filepath.Join(real, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	alias = filepath.Join(root, "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Fatal(err)
	}
	return real, alias
}

func TestSame(t *testing.T) {
	t.Parallel()

	real, alias := link(t)

	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{"identical strings", "/x/y", "/x/y", true},
		{"through a symlink", filepath.Join(real, "game"), filepath.Join(alias, "game"), true},
		{"trailing slash", filepath.Join(real, "game") + "/", filepath.Join(real, "game"), true},
		{"missing file through a symlink", filepath.Join(real, "game", "new.exe"), filepath.Join(alias, "game", "new.exe"), true},
		{"different places", filepath.Join(real, "game"), real, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Same(tt.a, tt.b); got != tt.want {
				t.Errorf("Same(%q, %q) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()

	real, alias := link(t)
	game := filepath.Join(real, "game")

	tests := []struct {
		name      string
		dir, path string
		want      bool
	}{
		{"itself", game, game, true},
		{"below", game, filepath.Join(game, "Binaries", "x.exe"), true},
		{"below, through a symlink", game, filepath.Join(alias, "game", "x.exe"), true},
		{"parent", game, real, false},
		{"sibling with a longer name", game, filepath.Join(real, "game2", "x.exe"), false},
		{"elsewhere", game, "/usr/bin/env", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Within(tt.dir, tt.path); got != tt.want {
				t.Errorf("Within(%q, %q) = %v, want %v", tt.dir, tt.path, got, tt.want)
			}
		})
	}
}
