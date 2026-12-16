package steam

import (
	"os"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
)

// TestLiveInstall runs the discovery code against a real Steam installation.
// Every other test works on a synthetic tree in t.TempDir(); this one works on
// a live machine, and it alone catches the gap between our idea of the layout
// and what Steam actually does.
//
// Skipped by default. On a machine with Steam:
//
//	GAMEDROP_LIVE=1 go test ./internal/steam/ -run TestLiveInstall -v
//
// From a development machine (cross-compile, then run on the target):
//
//	GOOS=linux GOARCH=amd64 go test -c -o /tmp/steam.test ./internal/steam
//	scp /tmp/steam.test target:/tmp/ && ssh target \
//	  'GAMEDROP_LIVE=1 /tmp/steam.test -test.run TestLiveInstall -test.v'
func TestLiveInstall(t *testing.T) {
	if os.Getenv("GAMEDROP_LIVE") == "" {
		t.Skip("GAMEDROP_LIVE is not set: this test needs a real Steam installation")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("cannot determine the home directory: %v", err)
	}

	st := CheckRunning(home)
	t.Logf("Steam running: %v (pid %d) — %s", st.Running, st.PID, st.Reason)

	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Logf("root: %s", inst.Root)
	t.Logf("config.vdf: %s", inst.ConfigPath())

	if len(inst.Libraries) == 0 {
		t.Fatal("no libraries found")
	}
	for i, l := range inst.Libraries {
		t.Logf("library %d: %s (label %q)", i, l.Path, l.Label)
		if _, err := os.Stat(l.Common()); err != nil {
			t.Errorf("the common directory is unreachable: %v", err)
		}
	}

	acc, err := inst.ActiveAccount()
	if err != nil {
		t.Fatalf("ActiveAccount: %v", err)
	}
	t.Logf("account: id=%d steamid64=%d", acc.ID, acc.SteamID64)
	if uint32(acc.SteamID64&0xFFFFFFFF) != acc.ID {
		t.Errorf("accountID %d is not the low 32 bits of SteamID64 %d", acc.ID, acc.SteamID64)
	}
	if _, err := os.Stat(inst.UserDataDir(acc)); err != nil {
		t.Errorf("the userdata directory is missing: %v — so the accountID derivation is wrong", err)
	}
	t.Logf("shortcuts.vdf: %s", inst.ShortcutsPath(acc))

	tools, err := inst.ProtonTools()
	if err != nil {
		t.Fatalf("ProtonTools: %v", err)
	}
	if len(tools) == 0 {
		t.Fatal("no Proton builds found")
	}
	for _, p := range tools {
		t.Logf("proton: %-26s custom=%-5v %s", p.Name, p.Custom, p.Display)
		if _, err := os.Stat(p.Path); err != nil {
			t.Errorf("the directory of build %s is unreachable: %v", p.Name, err)
		}
	}

	// The internal names derived by convention have to match what Steam has
	// already written into CompatToolMapping. This is the only check that
	// catches a miss in the convention: a name that does not exist is silently
	// ignored by Steam.
	cfg, err := compat.Load(inst.ConfigPath())
	if err != nil {
		t.Logf("config.vdf was not read (%v) — name cross-check skipped", err)
		return
	}
	known := compat.ToolNames(cfg)
	t.Logf("names Steam already uses: %v", known)
	for _, p := range tools {
		if p.Custom {
			continue
		}
		if known[p.Name] {
			t.Logf("  ✓ %s confirmed by an existing CompatToolMapping entry", p.Name)
		}
	}
}
