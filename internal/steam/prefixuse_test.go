package steam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeProc lays out /proc-like entries: pid → environment variables.
func fakeProc(t *testing.T, procs map[string][]string) string {
	t.Helper()

	dir := t.TempDir()
	for pid, env := range procs {
		pdir := filepath.Join(dir, pid)
		if err := os.MkdirAll(pdir, 0o755); err != nil {
			t.Fatal(err)
		}
		block := strings.Join(env, "\x00") + "\x00"
		if err := os.WriteFile(filepath.Join(pdir, "environ"), []byte(block), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPrefixUser(t *testing.T) {
	t.Parallel()

	compat := filepath.Join(t.TempDir(), "compatdata", "3123456789")
	if err := os.MkdirAll(compat, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(compat), "3999999999")

	tests := []struct {
		name    string
		procs   map[string][]string
		wantPID int
		wantOK  bool
	}{
		{
			name: "game running in the prefix",
			procs: map[string][]string{
				"100":  {"HOME=/home/u"},
				"4242": {"HOME=/home/u", "STEAM_COMPAT_DATA_PATH=" + compat, "WINEDEBUG=-all"},
			},
			wantPID: 4242,
			wantOK:  true,
		},
		{
			name: "trailing slash is the same prefix",
			procs: map[string][]string{
				"77": {"STEAM_COMPAT_DATA_PATH=" + compat + "/"},
			},
			wantPID: 77,
			wantOK:  true,
		},
		{
			name: "another game's prefix",
			procs: map[string][]string{
				"4242": {"STEAM_COMPAT_DATA_PATH=" + other},
			},
		},
		{
			name: "a prefix path that only starts the same",
			procs: map[string][]string{
				"4242": {"STEAM_COMPAT_DATA_PATH=" + compat + "0"},
			},
		},
		{
			name: "non-pid entries are ignored",
			procs: map[string][]string{
				"self": {"STEAM_COMPAT_DATA_PATH=" + compat},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pid, ok := prefixUser(fakeProc(t, tt.procs), compat)
			if ok != tt.wantOK || pid != tt.wantPID {
				t.Errorf("prefixUser = (%d, %v), want (%d, %v)", pid, ok, tt.wantPID, tt.wantOK)
			}
		})
	}
}

func TestPrefixUserWithoutProc(t *testing.T) {
	t.Parallel()

	if _, ok := prefixUser(filepath.Join(t.TempDir(), "missing"), "/x"); ok {
		t.Error("a missing /proc reported the prefix as busy")
	}
}
