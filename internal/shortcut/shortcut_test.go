package shortcut

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// The same real shortcuts.vdf the vdf package uses: four shortcuts taken off a
// working machine.
const fixture = "../vdf/testdata/shortcuts.vdf"

func loadFixture(t *testing.T) *vdf.Map {
	t.Helper()
	root, err := Load(fixture)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return root
}

// The placeholder's format is frozen: it feeds crc32, so any change to it moves
// every game's appid at once.
func TestPlaceholderExeIsFrozen(t *testing.T) {
	t.Parallel()

	const dir = "/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii"
	const want = `"/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii/"`

	// The trailing slash is normalised: with or without it, the same appid.
	for _, in := range []string{dir, dir + "/", dir + "///"} {
		if got := PlaceholderExe(in); got != want {
			t.Errorf("PlaceholderExe(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComputeAppID(t *testing.T) {
	t.Parallel()

	// Pinned on purpose: if this value moves, every prefix path moves with it.
	const dir = "/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii"
	got := AppIDForInstall(dir, "Torchlight II")
	if got != 3980212092 {
		t.Errorf("appid = %d, want 3980212092", got)
	}
	if got&0x80000000 == 0 {
		t.Error("high bit is not set: Steam will not treat this as a non-Steam game")
	}
	// Signed in the file, unsigned outside it.
	if Signed(got) != -314755204 {
		t.Errorf("signed form %d, want -314755204", Signed(got))
	}
}

func TestComputeAppIDIsStableAndDistinct(t *testing.T) {
	t.Parallel()

	const dir = "/lib/steamapps/common/game"
	a := AppIDForInstall(dir, "Game")
	if b := AppIDForInstall(dir, "Game"); a != b {
		t.Errorf("identical input produced different appids: %d and %d", a, b)
	}
	if b := AppIDForInstall(dir, "Game 2"); a == b {
		t.Error("different names produced the same appid")
	}
	if b := AppIDForInstall("/lib/steamapps/common/game2", "Game"); a == b {
		t.Error("different directories produced the same appid")
	}
}

func TestEnsureUnique(t *testing.T) {
	t.Parallel()

	base := uint32(0x80000005)
	taken := map[uint32]bool{0x80000005: true, 0x80000006: true}

	got, err := EnsureUnique(base, func(id uint32) bool { return taken[id] })
	if err != nil {
		t.Fatalf("EnsureUnique: %v", err)
	}
	if got != 0x80000007 {
		t.Errorf("appid %#x, want 0x80000007", got)
	}
	if got&0x80000000 == 0 {
		t.Error("the high bit was lost while searching")
	}

	if _, err := EnsureUnique(base, func(uint32) bool { return true }); err == nil {
		t.Error("expected an error when the whole range is taken")
	}
}

// A new entry has to have exactly the shape Steam writes: Exe quoted, StartDir
// unquoted and slash-terminated, plus the FlatpakAppID and sortas fields.
func TestUpsertCreatesSteamShapedEntry(t *testing.T) {
	t.Parallel()

	root := loadFixture(t)
	before := len(List(root))

	s := Shortcut{
		AppID:    3980212092,
		Name:     "Torchlight II",
		ExePath:  "/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii/Torchlight2.exe",
		StartDir: "/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii",
	}
	created, err := Upsert(root, s)
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if !created {
		t.Fatal("a new entry was reported as an update")
	}

	list, _ := root.Path("shortcuts")
	if got := len(list.Entries); got != before+1 {
		t.Fatalf("%d entries, want %d", got, before+1)
	}
	entry := list.Entries[len(list.Entries)-1]
	if entry.Key != "4" {
		t.Errorf("new entry is keyed %q, want \"4\"", entry.Key)
	}

	want := map[string]string{
		"Exe":          `"` + s.ExePath + `"`,
		"StartDir":     s.StartDir + "/",
		"AppName":      "Torchlight II",
		"icon":         "",
		"FlatpakAppID": "",
		"sortas":       "",
	}
	for key, w := range want {
		e, ok := entry.Map.Lookup(key)
		if !ok {
			t.Errorf("entry has no %s field", key)
			continue
		}
		if e.Str != w {
			t.Errorf("%s = %q, want %q", key, e.Str, w)
		}
	}
	if e, ok := entry.Map.Lookup("appid"); !ok || e.Int != -314755204 {
		t.Errorf("appid in the entry is %v, want -314755204", e)
	}
	if e, ok := entry.Map.Lookup("AllowOverlay"); !ok || e.Int != 1 {
		t.Error("AllowOverlay must be 1: without it there is no overlay, which is the whole point")
	}
	if e, ok := entry.Map.Lookup("tags"); !ok || e.Kind != vdf.KindMap {
		t.Error("entry has no tags map")
	}

	// The entry has to survive a trip to the file and back.
	data, err := root.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}
	if _, err := vdf.ReadBinary(data); err != nil {
		t.Fatalf("the assembled file does not read back: %v", err)
	}
}

// Idempotence: a second run for the same game updates the entry instead of
// adding another, and leaves the fields Steam filled in alone.
func TestUpsertUpdatesInPlace(t *testing.T) {
	t.Parallel()

	root := loadFixture(t)
	list, _ := root.Path("shortcuts")

	first := list.Entries[0].Map
	appid, _ := first.Lookup("appid")
	id := uint32(appid.Int)
	icon, _ := first.Lookup("icon")
	iconBefore := icon.Str
	lastPlay, _ := first.Lookup("LastPlayTime")
	lastPlayBefore := lastPlay.Int
	countBefore := len(list.Entries)

	created, err := Upsert(root, Shortcut{
		AppID:    id,
		Name:     "Dark Souls III",
		ExePath:  "/new/path/DarkSoulsIII.exe",
		StartDir: "/new/path",
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if created {
		t.Error("an existing entry was reported as created")
	}
	if len(list.Entries) != countBefore {
		t.Errorf("%d entries now, was %d — a duplicate appeared", len(list.Entries), countBefore)
	}

	if e, _ := first.Lookup("Exe"); e.Str != `"/new/path/DarkSoulsIII.exe"` {
		t.Errorf("Exe was not updated: %q", e.Str)
	}
	if e, _ := first.Lookup("StartDir"); e.Str != "/new/path/" {
		t.Errorf("StartDir was not updated: %q", e.Str)
	}

	// These are not ours — Steam set them.
	if e, _ := first.Lookup("icon"); e.Str != iconBefore {
		t.Errorf("icon was clobbered: %q became %q", iconBefore, e.Str)
	}
	if e, _ := first.Lookup("LastPlayTime"); e.Int != lastPlayBefore {
		t.Errorf("LastPlayTime was clobbered: %d became %d", lastPlayBefore, e.Int)
	}
}

func TestRemoveRenumbers(t *testing.T) {
	t.Parallel()

	root := loadFixture(t)
	list, _ := root.Path("shortcuts")
	second := list.Entries[1].Map
	appid, _ := second.Lookup("appid")

	if !Remove(root, uint32(appid.Int)) {
		t.Fatal("Remove did not find the entry")
	}
	if len(list.Entries) != 3 {
		t.Fatalf("%d entries left, want 3", len(list.Entries))
	}
	for i, e := range list.Entries {
		if e.Key != strconv.Itoa(i) {
			t.Errorf("entry %d is keyed %q — Steam expects consecutive numbering", i, e.Key)
		}
	}
	if Remove(root, 0xDEADBEEF) {
		t.Error("Remove claimed to delete an entry that does not exist")
	}
}

// A new entry takes the lowest free number: the file may arrive with a gap left
// by somebody else's deletion.
func TestNextKeyFillsGap(t *testing.T) {
	t.Parallel()

	root := &vdf.Map{}
	list, _ := root.EnsurePath("shortcuts")
	for _, k := range []string{"0", "2"} {
		list.Entries = append(list.Entries, vdf.Entry{Key: k, Kind: vdf.KindMap, Map: &vdf.Map{}})
	}
	if got := nextKey(list); got != "1" {
		t.Errorf("nextKey = %q, want \"1\"", got)
	}
}

func TestList(t *testing.T) {
	t.Parallel()

	got := List(loadFixture(t))
	if len(got) != 4 {
		t.Fatalf("%d shortcuts, want 4", len(got))
	}
	if got[0].Name != "Dark Souls III" {
		t.Errorf("first shortcut is %q", got[0].Name)
	}
	// The quotes around Exe come off on read.
	if strings.HasPrefix(got[0].ExePath, `"`) {
		t.Errorf("ExePath came back quoted: %q", got[0].ExePath)
	}
	if got[0].AppID != 2157762690 {
		t.Errorf("appid %d, want 2157762690", got[0].AppID)
	}
}

func TestLoadMissingFileGivesEmptyTree(t *testing.T) {
	t.Parallel()

	root, err := Load(filepath.Join(t.TempDir(), "shortcuts.vdf"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := root.Path("shortcuts"); !ok {
		t.Error("the empty tree has no shortcuts key")
	}
	if n := len(List(root)); n != 0 {
		t.Errorf("the empty tree holds %d shortcuts", n)
	}
}

func TestSaveMakesBackupAndWritesAtomically(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "shortcuts.vdf")

	orig, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := Upsert(root, Shortcut{
		AppID: 3980212092, Name: "Torchlight II",
		ExePath: "/games/tl2/Torchlight2.exe", StartDir: "/games/tl2",
	}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	backup, err := Save(path, root, atomicfile.Backups{Dir: t.TempDir(), Keep: 1})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	// The backup holds exactly what was there before the write.
	saved, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved, orig) {
		t.Error("the backup does not match the original file")
	}

	// No temporary files are left behind.
	tmps, _ := filepath.Glob(filepath.Join(dir, ".*.tmp"))
	if len(tmps) != 0 {
		t.Errorf("temporary files left behind: %v", tmps)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reading back what was written: %v", err)
	}
	if n := len(List(reloaded)); n != 5 {
		t.Errorf("%d shortcuts after the write, want 5", n)
	}
}

func TestSetIcon(t *testing.T) {
	t.Parallel()

	root := loadFixture(t)
	target := List(root)[0]
	if !SetIcon(root, target.AppID, "/grid/1_icon.png") {
		t.Fatal("the shortcut was not found")
	}
	if got := IconPath(root, target.AppID); got != "/grid/1_icon.png" {
		t.Errorf("icon = %q", got)
	}
	if got := List(root)[0]; got != target {
		t.Errorf("the rest of the shortcut changed: %+v, was %+v", got, target)
	}
	if SetIcon(root, 1, "x") {
		t.Error("an icon was set on a shortcut that does not exist")
	}
}

// Saving without changes must produce a byte-identical file, otherwise every
// run of the tool would touch shortcuts.vdf for nothing.
func TestSaveWithoutChangesIsByteIdentical(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "shortcuts.vdf")
	orig, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, orig, 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Save(path, root, atomicfile.Backups{Dir: t.TempDir(), Keep: 1}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(orig, got) {
		t.Errorf("the file changed with no changes in the tree: %d bytes in, %d out", len(orig), len(got))
	}
}
