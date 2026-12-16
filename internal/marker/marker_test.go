package marker

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWriteThenRead(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	want := Marker{
		AppID:     3980212092,
		Name:      "Torchlight II",
		Slug:      "torchlight_ii",
		Proton:    "proton_11",
		Installer: "/home/user/Downloads/setup.exe",
	}
	if err := Write(dir, want); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := Read(dir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.AppID != want.AppID || got.Name != want.Name || got.Slug != want.Slug {
		t.Errorf("round trip lost data: %+v", got)
	}
	if got.Version != Version {
		t.Errorf("version = %d, want %d", got.Version, Version)
	}
	if got.InstalledAt.IsZero() {
		t.Error("InstalledAt was not filled in")
	}
	if time.Since(got.InstalledAt) > time.Minute {
		t.Errorf("InstalledAt looks wrong: %v", got.InstalledAt)
	}
}

// A directory without a marker is the normal case for games added with `add`
// or installed before gamedrop existed.
func TestReadMissingIsNotFound(t *testing.T) {
	t.Parallel()

	if _, err := Read(t.TempDir()); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if Exists(t.TempDir()) {
		t.Error("Exists reported a marker in an empty directory")
	}
}

// A corrupt marker must not read as "missing": that would make remove refuse
// to clean up a directory that is provably ours.
func TestReadCorruptIsAnError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Read(dir)
	if err == nil {
		t.Fatal("corrupt marker parsed without error")
	}
	if errors.Is(err, ErrNotFound) {
		t.Error("corrupt marker reported as missing")
	}
	if Exists(dir) {
		t.Error("Exists accepted a corrupt marker")
	}
}

func TestWritePreservesExplicitTime(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	when := time.Date(2026, 9, 16, 20, 32, 0, 0, time.UTC)
	if err := Write(dir, Marker{AppID: 1, InstalledAt: when}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.InstalledAt.Equal(when) {
		t.Errorf("InstalledAt = %v, want %v", got.InstalledAt, when)
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := Write(dir, Marker{AppID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if Exists(dir) {
		t.Error("marker still present after Remove")
	}
	// Removing a missing marker is fine: the caller is about to delete the
	// whole directory anyway.
	if err := Remove(dir); err != nil {
		t.Errorf("Remove on missing marker: %v", err)
	}
}

func TestPath(t *testing.T) {
	t.Parallel()

	if got, want := Path("/games/x"), filepath.Join("/games/x", FileName); got != want {
		t.Errorf("Path = %q, want %q", got, want)
	}
}

// `add` finds a game already on disk, so its directory was never ours to
// delete. Without this distinction, adding a game that happens to sit in
// steamapps/common would hand `remove -files` permission over somebody else's
// files.
func TestCreatedByInstall(t *testing.T) {
	t.Parallel()

	if !(Marker{Source: SourceInstall}).CreatedByInstall() {
		t.Error("an installed game was not recognised as ours")
	}
	if (Marker{Source: SourceAdd}).CreatedByInstall() {
		t.Error("an added game was treated as ours to delete")
	}
	// Markers written before Source existed only ever came from `install`.
	if !(Marker{}).CreatedByInstall() {
		t.Error("a marker without Source should be treated as an install")
	}
}

func TestSourceSurvivesRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := Write(dir, Marker{AppID: 1, Source: SourceAdd}); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Source != SourceAdd {
		t.Errorf("Source = %q, want %q", got.Source, SourceAdd)
	}
	if got.CreatedByInstall() {
		t.Error("an added game came back as ours to delete")
	}
}

// Scan is what lets `list` find games whose shortcut went missing.
func TestScan(t *testing.T) {
	t.Parallel()

	common := t.TempDir()
	mk := func(name string, m Marker) string {
		dir := filepath.Join(common, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := Write(dir, m); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	ours := mk("hotline_miami", Marker{AppID: 3776912264, Name: "Hotline Miami", Source: SourceInstall})
	mk("torchlight_ii", Marker{AppID: 3980212092, Name: "Torchlight II", Source: SourceInstall})

	// A game Steam installed: a directory with no marker.
	if err := os.MkdirAll(filepath.Join(common, "Rocksmith2014"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A stray file at the top level is not a game directory.
	if err := os.WriteFile(filepath.Join(common, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A marker nested deeper belongs to the game that carries it, not to common.
	nested := filepath.Join(common, "Rocksmith2014", "Bin")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(nested, Marker{AppID: 999}); err != nil {
		t.Fatal(err)
	}

	found, err := Scan(common)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(found) != 2 {
		t.Fatalf("found %d markers, want 2: %+v", len(found), found)
	}

	byID := map[uint32]Found{}
	for _, f := range found {
		byID[f.AppID] = f
	}
	if got, ok := byID[3776912264]; !ok || got.Dir != ours {
		t.Errorf("Hotline Miami: %+v (ok=%v), want dir %q", got, ok, ours)
	}
	if _, ok := byID[999]; ok {
		t.Error("a marker nested inside a game was picked up")
	}
}

// A corrupt marker must not make `list` fail: it is somebody's stray file, not
// a reason to stop printing the library.
func TestScanSkipsUnreadable(t *testing.T) {
	t.Parallel()

	common := t.TempDir()
	bad := filepath.Join(common, "broken")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(bad), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	found, err := Scan(common)
	if err != nil {
		t.Errorf("Scan failed over a corrupt marker: %v", err)
	}
	if len(found) != 0 {
		t.Errorf("a corrupt marker was returned: %+v", found)
	}
}

// A library with no common directory yet is not an error.
func TestScanMissingDir(t *testing.T) {
	t.Parallel()

	found, err := Scan(filepath.Join(t.TempDir(), "no-such-common"))
	if err != nil {
		t.Errorf("Scan of a missing directory: %v", err)
	}
	if found != nil {
		t.Errorf("got %+v, want nothing", found)
	}
}

func TestAddPatch(t *testing.T) {
	t.Parallel()

	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var m Marker
	m.AddPatch("/dl/dlc_1.exe", t0)
	m.AddPatch("/dl/dlc_2.exe", t0.Add(time.Minute))
	// The same setup program again: moved to the end, not listed twice.
	m.AddPatch("/dl/dlc_1.exe", t0.Add(time.Hour))

	want := []Patch{
		{Installer: "/dl/dlc_2.exe", InstalledAt: t0.Add(time.Minute)},
		{Installer: "/dl/dlc_1.exe", InstalledAt: t0.Add(time.Hour)},
	}
	if len(m.Patches) != len(want) {
		t.Fatalf("patches = %+v, want %+v", m.Patches, want)
	}
	for i := range want {
		if m.Patches[i].Installer != want[i].Installer || !m.Patches[i].InstalledAt.Equal(want[i].InstalledAt) {
			t.Errorf("patches[%d] = %+v, want %+v", i, m.Patches[i], want[i])
		}
	}
}

func TestPatchesSurviveRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	m := Marker{AppID: 1, Source: SourceInstall}
	m.AddPatch("/dl/dlc.exe", time.Now())
	if err := Write(dir, m); err != nil {
		t.Fatal(err)
	}

	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Patches) != 1 || got.Patches[0].Installer != "/dl/dlc.exe" || got.Patches[0].InstalledAt.IsZero() {
		t.Errorf("patches after a round trip = %+v", got.Patches)
	}
}

// A marker written before patches existed has no such key and must read as an
// empty list, not fail.
func TestReadMarkerWithoutPatches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	old := `{"version":1,"appid":1,"name":"G","slug":"g","source":"install","installed_at":"2026-01-01T00:00:00Z"}`
	if err := os.WriteFile(Path(dir), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatalf("an old marker no longer reads: %v", err)
	}
	if len(got.Patches) != 0 {
		t.Errorf("patches = %+v, want none", got.Patches)
	}
}
