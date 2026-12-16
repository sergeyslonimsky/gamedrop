package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// fakeSteam builds, in t.TempDir(), the layout found on a working machine: the
// same set of Proton builds, the same ~/.steam symlinks, and the same trap in
// UMU-Proton's naming. Returns the home directory and the resolved Steam root.
func fakeSteam(t *testing.T) (home, root string) {
	t.Helper()

	home = t.TempDir()
	root = filepath.Join(home, ".local", "share", "Steam")

	mkdir(t, filepath.Join(root, "steamapps", "common"))
	mkdir(t, filepath.Join(root, "config"))
	mkdir(t, filepath.Join(home, ".steam"))

	// Steam maintains these symlinks itself; ~/.steam/root is the canonical one.
	for _, link := range []string{"root", "steam"} {
		if err := os.Symlink(root, filepath.Join(home, ".steam", link)); err != nil {
			t.Fatalf("symlink %s: %v", link, err)
		}
	}

	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"), fmt.Sprintf(`"libraryfolders"
{
	"0"
	{
		"path"		%q
		"label"		""
	}
}
`, root))

	// Official builds: toolmanifest.vdf present, compatibilitytool.vdf absent.
	for _, name := range []string{"Proton 11.0", "Proton 9.0 (Beta)", "Proton - Experimental", "Proton Hotfix"} {
		dir := filepath.Join(root, "steamapps", "common", name)
		mkdir(t, dir)
		write(t, filepath.Join(dir, "toolmanifest.vdf"), "\"manifest\"\n{\n\t\"version\" \"2\"\n}\n")
	}
	// A directory whose name starts with Proton but has no manifest is not a tool.
	mkdir(t, filepath.Join(root, "steamapps", "common", "Proton EasyAntiCheat Runtime"))

	// Custom builds: the name comes from the manifest, not the directory.
	customs := map[string]string{
		"GE-Proton11-6-x86_64": "GE-Proton11-6-x86_64",
		"UMU-Proton-10.0-4":    "UMU-Proton-10.0-4-proton",
	}
	for dirName, internal := range customs {
		dir := filepath.Join(home, ".steam", "root", "compatibilitytools.d", dirName)
		mkdir(t, dir)
		write(t, filepath.Join(dir, "toolmanifest.vdf"), "\"manifest\"\n{\n}\n")
		write(t, filepath.Join(dir, "compatibilitytool.vdf"), fmt.Sprintf(`"compatibilitytools"
{
  "compat_tools"
  {
    %q // Internal name of this tool
    {
      "install_path" "."
      "display_name" %q
      "from_oslist"  "windows"
      "to_oslist"    "linux"
    }
  }
}
`, internal, dirName))
	}

	write(t, filepath.Join(root, "config", "loginusers.vdf"), `"users"
{
	"76561198075753976"
	{
		"AccountName"		"active"
		"AutoLogin"		"1"
		"Timestamp"		"100"
	}
	"76561198000000001"
	{
		"AccountName"		"stale"
		"AutoLogin"		"0"
		"Timestamp"		"999999"
	}
}
`)

	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return home, resolved
}

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestFindRoot(t *testing.T) {
	t.Parallel()

	home, want := fakeSteam(t)
	got, err := FindRoot(home)
	if err != nil {
		t.Fatalf("FindRoot: %v", err)
	}
	if got != want {
		t.Errorf("root %q, want %q", got, want)
	}
}

// A directory without steamapps is not a Steam root: otherwise an empty
// ~/.steam/root would lead us nowhere.
func TestFindRootSkipsDirWithoutSteamApps(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	mkdir(t, filepath.Join(home, ".steam", "root"))
	if _, err := FindRoot(home); err == nil {
		t.Error("an empty .steam/root was accepted as a Steam installation")
	}
}

// Last resort: no symlinks, the path is derived from SourceModInstallPath,
// whose value carries a Windows separator: <root>/steamapps\sourcemods.
func TestFindRootFallsBackToRegistry(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	root := filepath.Join(home, "mnt", "SteamLibrary", "Steam")
	mkdir(t, filepath.Join(root, "steamapps"))

	write(t, filepath.Join(home, ".steam", "registry.vdf"), fmt.Sprintf(`"Registry"
{
	"HKCU"
	{
		"Software"
		{
			"Valve"
			{
				"Steam"
				{
					"SourceModInstallPath"		"%s\\sourcemods"
				}
			}
		}
	}
}
`, filepath.Join(root, "steamapps")))

	got, err := FindRoot(home)
	if err != nil {
		t.Fatalf("FindRoot: %v", err)
	}
	want, _ := filepath.EvalSymlinks(root)
	if got != want {
		t.Errorf("root %q, want %q", got, want)
	}
}

func TestOpenReadsLibraries(t *testing.T) {
	t.Parallel()

	home, root := fakeSteam(t)

	// A second library on "another disk" — and it is NOT first in the file.
	second := filepath.Join(t.TempDir(), "SteamLibrary")
	mkdir(t, filepath.Join(second, "steamapps", "common"))
	write(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"), fmt.Sprintf(`"libraryfolders"
{
	"0"
	{
		"path"		%q
		"label"		"external"
	}
	"1"
	{
		"path"		%q
		"label"		""
	}
}
`, second, root))

	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(inst.Libraries) != 2 {
		t.Fatalf("%d libraries, want 2", len(inst.Libraries))
	}
	// The library matching the root has to come first: that is the default.
	if !sameDir(inst.Libraries[0].Path, root) {
		t.Errorf("first library %q, want the root %q", inst.Libraries[0].Path, root)
	}
	if inst.Libraries[1].Label != "external" {
		t.Errorf("second library's label is %q", inst.Libraries[1].Label)
	}
}

// With no libraryfolders.vdf there is one library and it is the root.
func TestOpenWithoutLibraryFolders(t *testing.T) {
	t.Parallel()

	home, root := fakeSteam(t)
	if err := os.Remove(filepath.Join(root, "steamapps", "libraryfolders.vdf")); err != nil {
		t.Fatal(err)
	}
	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if len(inst.Libraries) != 1 || !sameDir(inst.Libraries[0].Path, root) {
		t.Errorf("libraries %+v, want just the root", inst.Libraries)
	}
}

func TestInstallDirOwner(t *testing.T) {
	t.Parallel()

	home, root := fakeSteam(t)
	write(t, filepath.Join(root, "steamapps", "appmanifest_221680.acf"), `"AppState"
{
	"appid"		"221680"
	"installdir"		"Rocksmith2014"
}
`)
	// A corrupt manifest must not break the check.
	write(t, filepath.Join(root, "steamapps", "appmanifest_999.acf"), `"AppState" { "installdir"`)

	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	lib := inst.Libraries[0]

	tests := map[string]string{
		"Rocksmith2014": "221680",
		"rocksmith2014": "221680", // ext4 is case-sensitive, Steam is not
		"torchlight_ii": "",
	}
	for slug, want := range tests {
		got, err := lib.InstallDirOwner(slug)
		if err != nil {
			t.Fatalf("InstallDirOwner(%q): %v", slug, err)
		}
		if got != want {
			t.Errorf("InstallDirOwner(%q) = %q, want %q", slug, got, want)
		}
	}
}

// AutoLogin outweighs Timestamp: in the fixture the "stale" account has the
// fresher stamp, but the active one is the account Steam marked.
func TestActiveAccount(t *testing.T) {
	t.Parallel()

	home, _ := fakeSteam(t)
	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	acc, err := inst.ActiveAccount()
	if err != nil {
		t.Fatalf("ActiveAccount: %v", err)
	}
	if acc.Name != "active" {
		t.Errorf("active account %q, want \"active\"", acc.Name)
	}
	// The userdata directory is named after the low 32 bits of SteamID64.
	// Verified on the live machine: 76561198075753976 & 0xFFFFFFFF = 115488248.
	if acc.ID != 115488248 {
		t.Errorf("accountID %d, want 115488248", acc.ID)
	}
	if want := filepath.Join(inst.Root, "userdata", "115488248", "config", "shortcuts.vdf"); inst.ShortcutsPath(acc) != want {
		t.Errorf("ShortcutsPath = %q, want %q", inst.ShortcutsPath(acc), want)
	}
}

func TestProtonTools(t *testing.T) {
	t.Parallel()

	home, _ := fakeSteam(t)
	inst, err := Open(home)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	tools, err := inst.ProtonTools()
	if err != nil {
		t.Fatalf("ProtonTools: %v", err)
	}

	var got []string
	for _, p := range tools {
		got = append(got, p.Name)
	}

	// Order: official stable builds newest first, then the unstable ones (also
	// by version, unversioned last), then custom builds. The first element is
	// the default and should be a recent stable Proton. A directory without a
	// toolmanifest.vdf does not appear at all.
	want := []string{
		"proton_11",            // stable and recent — the default
		"proton_9",             // 9.0 (Beta): unstable but versioned
		"proton_experimental",  // no version
		"proton_hotfix",        // no version
		"GE-Proton11-6-x86_64", // custom builds last
		"UMU-Proton-10.0-4-proton",
	}
	if len(tools) > 0 && tools[0].Name != "proton_11" {
		t.Errorf("the default is %q, want the recent stable proton_11", tools[0].Name)
	}
	if len(got) != len(want) {
		t.Fatalf("%d builds (%v), want %d (%v)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("build %d: %q, want %q (full list: %v)", i, got[i], want[i], got)
		}
	}

	// The main trap: the directory UMU-Proton-10.0-4 calls itself something else.
	for _, p := range tools {
		if p.Name == "UMU-Proton-10.0-4-proton" {
			if filepath.Base(p.Path) != "UMU-Proton-10.0-4" {
				t.Errorf("the build's path %q does not match its directory", p.Path)
			}
			if !p.Custom {
				t.Error("a custom build was not marked Custom")
			}
		}
	}
}

func TestOfficialProtonNaming(t *testing.T) {
	t.Parallel()

	// Cross-checked against the CompatToolMapping entries on the live machine.
	tests := map[string]string{
		"Proton 11.0":           "proton_11",
		"Proton 9.0 (Beta)":     "proton_9",
		"Proton - Experimental": "proton_experimental",
		"Proton Hotfix":         "proton_hotfix",
		"Proton 8.0":            "proton_8",
	}
	for dirName, want := range tests {
		if got := officialProton("/nowhere", dirName).Name; got != want {
			t.Errorf("%q -> %q, want %q", dirName, got, want)
		}
	}
}

// processComm is a package-level variable, so the tests around it are not
// marked t.Parallel(): swapping a global in parallel would be a data race. Go
// does not run sequential tests alongside parallel ones anyway.
func TestCheckRunning(t *testing.T) {
	home, _ := fakeSteam(t)

	orig := processComm
	t.Cleanup(func() { processComm = orig })

	pidPath := filepath.Join(home, ".steam", "steam.pid")

	t.Run("live client", func(t *testing.T) {
		write(t, pidPath, "7515\n")
		processComm = func(pid int) (string, bool) {
			if pid != 7515 {
				t.Errorf("checked pid %d, want 7515", pid)
			}
			return "steam", true
		}
		st := CheckRunning(home)
		if !st.Running {
			t.Errorf("client not detected as running: %s", st.Reason)
		}
		if st.PID != 7515 {
			t.Errorf("pid %d, want 7515", st.PID)
		}
	})

	// The main reason not to trust the file alone: it survives a crash, and the
	// pid gets recycled by something else.
	t.Run("stale pid", func(t *testing.T) {
		write(t, pidPath, "7515\n")
		processComm = func(int) (string, bool) { return "firefox", true }
		if st := CheckRunning(home); st.Running {
			t.Error("a stale pid was taken for a running Steam")
		}
	})

	t.Run("no such process", func(t *testing.T) {
		write(t, pidPath, "7515\n")
		processComm = func(int) (string, bool) { return "", false }
		if st := CheckRunning(home); st.Running {
			t.Error("a dead pid was taken for a running Steam")
		}
	})

	t.Run("no pid file", func(t *testing.T) {
		if err := os.Remove(pidPath); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		processComm = func(int) (string, bool) { return "steam", true }
		if st := CheckRunning(home); st.Running {
			t.Error("without steam.pid the client cannot be considered running")
		}
	})
}

// The shader cache sits beside compatdata under the same unsigned appid. It is
// cache: deleting it costs a recompile, keeping it costs megabytes that nothing
// will ever read once the prefix is gone.
func TestShaderCachePath(t *testing.T) {
	t.Parallel()

	inst := &Install{Root: "/steam"}
	if got, want := inst.ShaderCachePath(3980212092), "/steam/steamapps/shadercache/3980212092"; got != want {
		t.Errorf("ShaderCachePath = %q, want %q", got, want)
	}
	// Named by the same number as the prefix, so the two always travel together.
	if filepath.Base(inst.ShaderCachePath(42)) != filepath.Base(inst.CompatDataPath(42)) {
		t.Error("the shader cache and the prefix are keyed differently")
	}
}

// Everything under userdata that belongs to one shortcut, so `remove -userdata`
// knows what to take and the default run knows what to report.
func TestUserDataPaths(t *testing.T) {
	t.Parallel()

	home, root := fakeSteam(t)
	inst, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	acc := Account{ID: 115488248}

	grid := filepath.Join(root, "userdata", "115488248", "config", "grid")
	mkdir(t, grid)
	for _, name := range []string{
		"3980212092.png", "3980212092p.png", "3980212092_hero.png",
		"3980212092_logo.png", "3980212092_icon.ico", "3980212092.json",
		"111.png", // another game's, must not be swept up
	} {
		write(t, filepath.Join(grid, name), "x")
	}

	// Metadata cache lives beside the artwork and belongs to the same game.
	cache := filepath.Join(root, "userdata", "115488248", "config", "librarycache")
	mkdir(t, cache)
	write(t, filepath.Join(cache, "3980212092.json"), "x")

	// A longer appid that merely starts with the same digits is a different
	// game, and a glob alone would sweep its files up.
	write(t, filepath.Join(grid, "39802120921.png"), "x")

	got := inst.UserDataPaths(acc, 3980212092)
	if len(got) != 7 {
		t.Errorf("found %d files, want 7: %v", len(got), got)
	}
	for _, p := range got {
		switch filepath.Base(p) {
		case "111.png":
			t.Error("another game's artwork was swept up")
		case "39802120921.png":
			t.Error("a longer appid starting with the same digits was swept up")
		}
	}

	if n := len(inst.UserDataPaths(acc, 999999)); n != 0 {
		t.Errorf("a game with nothing stored returned %d files", n)
	}
}

func TestBelongsToAppID(t *testing.T) {
	t.Parallel()

	const id = "3776912264"
	yes := []string{"3776912264", "3776912264.png", "3776912264p.png", "3776912264_hero.png", "3776912264.json"}
	no := []string{"37769122640.png", "37769122649", "377691226.png", "111.png", ""}

	for _, n := range yes {
		if !belongsToAppID(n, id) {
			t.Errorf("%q should belong to %s", n, id)
		}
	}
	for _, n := range no {
		if belongsToAppID(n, id) {
			t.Errorf("%q should not belong to %s", n, id)
		}
	}
}
