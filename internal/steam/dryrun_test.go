package steam

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/slug"
)

// TestLiveDryRun works out everything the tool would write for a given game and
// writes none of it. The only way to exercise the end-to-end calculation
// against real data without touching somebody's Steam.
//
//	GAMEDROP_LIVE=1 GAMEDROP_DRYRUN_NAME="Torchlight II" \
//	  go test ./internal/steam/ -run TestLiveDryRun -v
func TestLiveDryRun(t *testing.T) {
	if os.Getenv("GAMEDROP_LIVE") == "" {
		t.Skip("GAMEDROP_LIVE is not set")
	}

	name := os.Getenv("GAMEDROP_DRYRUN_NAME")
	if name == "" {
		name = "Torchlight II"
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	acc, err := inst.ActiveAccount()
	if err != nil {
		t.Fatalf("ActiveAccount: %v", err)
	}

	t.Logf("── phase 1: gather ──")
	t.Logf("name:  %q", name)

	dirName, err := slug.Make(name)
	if err != nil {
		t.Fatalf("slug.Make: %v", err)
	}
	lib := inst.Libraries[0]
	installDir := lib.InstallDir(dirName)
	t.Logf("slug:  %s", dirName)
	t.Logf("dir:   %s", installDir)

	tools, err := inst.ProtonTools()
	if err != nil || len(tools) == 0 {
		t.Fatalf("ProtonTools: %v", err)
	}
	proton := tools[0]
	t.Logf("proton: %s (%s)", proton.Name, proton.Path)

	t.Logf("── phase 2: verify ──")

	st := CheckRunning(home)
	t.Logf("Steam running: %v — %s", st.Running, st.Reason)
	if st.Running {
		t.Logf("  (for real, this is where it would wait for Steam to close)")
	}

	owner, err := lib.InstallDirOwner(dirName)
	if err != nil {
		t.Fatalf("InstallDirOwner: %v", err)
	}
	if owner != "" {
		t.Errorf("directory %q belongs to Steam app %s — the install would be refused", dirName, owner)
	} else {
		t.Logf("directory is free: no appmanifest claims it")
	}
	if _, err := os.Stat(installDir); err == nil {
		t.Logf("  ! the directory already exists on disk (not as a Steam game)")
	}

	t.Logf("── phase 3: appid and prefix ──")

	placeholder := shortcut.PlaceholderExe(installDir)
	appID := shortcut.AppIDForInstall(installDir, name)
	t.Logf("placeholder: %s", placeholder)
	t.Logf("appid:       %d (in the file: %d)", appID, shortcut.Signed(appID))

	shortcutsPath := inst.ShortcutsPath(acc)
	tree, err := shortcut.Load(shortcutsPath)
	if err != nil {
		t.Fatalf("shortcut.Load: %v", err)
	}
	existing := shortcut.List(tree)
	t.Logf("shortcuts now: %d", len(existing))

	taken := map[uint32]bool{}
	for _, s := range existing {
		taken[s.AppID] = true
	}
	unique, err := shortcut.EnsureUnique(appID, func(id uint32) bool {
		if taken[id] {
			return true
		}
		_, err := os.Stat(inst.CompatDataPath(id))
		return err == nil
	})
	if err != nil {
		t.Fatalf("EnsureUnique: %v", err)
	}
	if unique != appID {
		t.Logf("  the computed appid is taken; %d would be used", unique)
	}
	t.Logf("prefix:      %s", inst.CompatDataPath(unique))

	t.Logf("── phase 4: what would be written ──")

	for _, s := range existing {
		if s.AppID == unique {
			t.Logf("a shortcut with this appid already exists (%q) — it would be updated, not added", s.Name)
		}
	}

	cfg, err := compat.Load(inst.ConfigPath())
	if err != nil {
		t.Fatalf("compat.Load: %v", err)
	}
	known := compat.ToolNames(cfg)
	if known[proton.Name] {
		t.Logf("the name %q is confirmed by existing CompatToolMapping entries", proton.Name)
	} else {
		t.Logf("the name %q has not appeared in CompatToolMapping yet — convention unconfirmed", proton.Name)
	}
	if m, ok := compat.Get(cfg, unique); ok {
		t.Logf("appid %d is already assigned %q — it would be replaced with %q", unique, m.Name, proton.Name)
	}

	t.Logf("shortcuts.vdf: %s", shortcutsPath)
	t.Logf("config.vdf:    %s", inst.ConfigPath())

	// Make sure the write would go through — on an in-memory copy.
	if _, err := shortcut.Upsert(tree, shortcut.Shortcut{
		AppID: unique, Name: name,
		ExePath:  filepath.Join(installDir, "Game.exe"),
		StartDir: installDir,
	}); err != nil {
		t.Fatalf("Upsert (in memory): %v", err)
	}
	data, err := tree.MarshalBinary()
	if err != nil {
		t.Fatalf("serialising shortcuts.vdf: %v", err)
	}
	orig, _ := os.ReadFile(shortcutsPath)
	t.Logf("shortcuts.vdf would grow from %d to %d bytes", len(orig), len(data))

	if err := compat.Set(cfg, unique, compat.Mapping{Name: proton.Name}); err != nil {
		t.Fatalf("compat.Set (in memory): %v", err)
	}
	cfgData, err := cfg.MarshalText()
	if err != nil {
		t.Fatalf("serialising config.vdf: %v", err)
	}
	cfgOrig, _ := os.ReadFile(inst.ConfigPath())
	t.Logf("config.vdf would grow from %d to %d bytes", len(cfgOrig), len(cfgData))

	t.Logf("── nothing was written ──")

	t.Logf("the string for the installer's dialog: %s", windowsPath(installDir))
}

// windowsPath turns a host path into the form a program inside the prefix
// understands: Z: in wine is the host filesystem's root. Lives in the test for
// now; it will move to internal/installer once that grows a home for it.
func windowsPath(p string) string {
	return "Z:" + strings.ReplaceAll(p, "/", `\`)
}
