package installer

import (
	"bytes"
	"strings"
	"testing"
)

// Taken verbatim from a real Torchlight II install: InnoSetup tried to put
// .NET 3.5 inside the prefix and could not.
const realWineOutput = `INFO: umu-launcher version 1.4.4
INFO: Running 'Proton 11.0' using runtime 'steamrt4'
Proton: Upgrading prefix from None to 11.0-100
ntsync: up and running.
wine: failed to start L"Z:\\var\\home\\hcpc\\.local\\share\\Steam\\steamapps\\common\\torchlight_ii\\__redist\\dotNetFx35setup.exe"
`

func TestDepWatcherFindsFailedRedist(t *testing.T) {
	t.Parallel()

	w := newDepWatcher()
	var passthrough bytes.Buffer
	w.watch(strings.NewReader(realWineOutput), &passthrough)

	got := w.result()
	if len(got) != 1 {
		t.Fatalf("found %d dependencies, want 1: %+v", len(got), got)
	}
	if got[0].Exe != "dotNetFx35setup.exe" {
		t.Errorf("name %q, want dotNetFx35setup.exe", got[0].Exe)
	}
	if got[0].Verb != "dotnet35" {
		t.Errorf("verb %q, want dotnet35", got[0].Verb)
	}

	// The stream has to pass through untouched: the user must see the
	// installer's output as it is.
	if passthrough.String() != realWineOutput {
		t.Errorf("the stream was altered while being watched:\n%q", passthrough.String())
	}
}

func TestDepWatcherDeduplicates(t *testing.T) {
	t.Parallel()

	w := newDepWatcher()
	line := `wine: failed to start L"Z:\\game\\__redist\\vcredist_x64.exe"` + "\n"
	w.watch(strings.NewReader(strings.Repeat(line, 3)), nil)

	if got := w.result(); len(got) != 1 {
		t.Errorf("the same dependency was recorded %d times", len(got))
	}
}

func TestDepWatcherIgnoresNormalOutput(t *testing.T) {
	t.Parallel()

	w := newDepWatcher()
	w.watch(strings.NewReader("INFO: steamrt4 is up to date\nProton: Upgrading prefix\n"), nil)
	if got := w.result(); len(got) != 0 {
		t.Errorf("ordinary output produced %d dependencies: %+v", len(got), got)
	}
}

func TestVerbFor(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"dotNetFx35setup.exe":   "dotnet35",
		"dotNetFx40_Full.exe":   "dotnet40",
		"vcredist_x64.exe":      "vcrun2019",
		"vc_redist.x86.exe":     "vcrun2019",
		"DXSETUP.exe":           "d3dx9",
		"oalinst.exe":           "openal",
		"PhysX-9.13.exe":        "physx",
		"something-unknown.exe": "",
	}
	for exe, want := range tests {
		if got := verbFor(exe); got != want {
			t.Errorf("verbFor(%q) = %q, want %q", exe, got, want)
		}
	}
}

func TestGameNameSkipsEngineNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		vi   VersionInfo
		want string
	}{
		// The real values from the Torchlight II installer: ProductName is the
		// more accurate one.
		{VersionInfo{ProductName: "Torchlight II", FileDescription: "Torchlight II Setup"}, "Torchlight II"},
		// The engine instead of the game: skip it and carry on down the chain.
		{VersionInfo{ProductName: "Inno Setup", FileDescription: "Some Game Setup"}, "Some Game Setup"},
		{VersionInfo{ProductName: "Setup", InternalName: "Game"}, "Game"},
		// GOG pads values with spaces to a fixed width.
		{VersionInfo{ProductName: "Torchlight II          "}, "Torchlight II"},
		// Nothing worth offering: an empty field, and the user types the name.
		{VersionInfo{ProductName: "Setup", FileDescription: "Installer"}, ""},
		{VersionInfo{}, ""},
		// There is no minimum length: two-letter titles exist.
		{VersionInfo{ProductName: "Ib"}, "Ib"},
	}
	for _, tt := range tests {
		if got := tt.vi.GameName(); got != tt.want {
			t.Errorf("GameName(%+v) = %q, want %q", tt.vi, got, tt.want)
		}
	}
}

func TestDetectKind(t *testing.T) {
	t.Parallel()

	// Verbatim from the Torchlight II installer's resources.
	inno := VersionInfo{Comments: "This installation was built with Inno Setup."}
	if got := inno.Detect(); got != KindInno {
		t.Errorf("Detect() = %v, want InnoSetup", got)
	}
	nsis := VersionInfo{ProductName: "Nullsoft Install System"}
	if got := nsis.Detect(); got != KindNSIS {
		t.Errorf("Detect() = %v, want NSIS", got)
	}
	if got := (VersionInfo{ProductName: "Game"}).Detect(); got != KindUnknown {
		t.Errorf("Detect() = %v, want KindUnknown", got)
	}
}

func TestInstallArgs(t *testing.T) {
	t.Parallel()

	const dir = "/lib/steamapps/common/game"
	win := `Z:\lib\steamapps\common\game`

	inno := InstallArgs(KindInno, dir)
	if len(inno) != 2 || inno[0] != "/SP-" || inno[1] != "/DIR="+win {
		t.Errorf("InnoSetup arguments: %v", inno)
	}
	// Silent modes are never passed.
	for _, a := range inno {
		for _, bad := range []string{"/SILENT", "/VERYSILENT", "/NOGUI", "/NOCANCEL"} {
			if strings.Contains(strings.ToUpper(a), bad) {
				t.Errorf("forbidden argument %s was passed", bad)
			}
		}
	}

	nsis := InstallArgs(KindNSIS, dir)
	if len(nsis) != 1 || nsis[0] != "/D="+win {
		t.Errorf("NSIS arguments: %v", nsis)
	}
	// NSIS does not understand quotes, so with spaces the argument is useless.
	if got := InstallArgs(KindNSIS, "/lib/My Games/game"); got != nil {
		t.Errorf("a path with spaces should yield no NSIS argument, got %v", got)
	}

	if got := InstallArgs(KindUnknown, dir); got != nil {
		t.Errorf("an unknown type should yield no arguments, got %v", got)
	}
}

func TestWindowsPath(t *testing.T) {
	t.Parallel()

	got := WindowsPath("/var/home/hcpc/.local/share/Steam/steamapps/common/torchlight_ii")
	want := `Z:\var\home\hcpc\.local\share\Steam\steamapps\common\torchlight_ii`
	if got != want {
		t.Errorf("WindowsPath = %q, want %q", got, want)
	}
}

// The prefix location is decided by WINEPREFIX, and it must name the compatdata
// directory itself. Both other spellings were tried on a live machine:
//
//   - WINEPREFIX=<compatdata>/pfx makes Proton treat that as the compat root,
//     so the prefix lands in <compatdata>/pfx/pfx and Steam later dies looking
//     for <compatdata>/tracked_files.
//   - Omitting WINEPREFIX does not fall back to STEAM_COMPAT_DATA_PATH; umu
//     uses its own ~/Games/umu/<GAMEID> instead, which every game would share.
func TestEnvPlacesPrefixInCompatData(t *testing.T) {
	t.Parallel()

	p := Prefix{
		CompatData: "/steam/steamapps/compatdata/3980212092",
		SteamRoot:  "/steam",
		ProtonPath: "/steam/steamapps/common/Proton 11.0",
		AppID:      3980212092,
	}

	got := map[string]string{}
	for _, e := range p.Env() {
		if k, v, ok := strings.Cut(e, "="); ok {
			got[k] = v
		}
	}

	if got["WINEPREFIX"] != p.CompatData {
		t.Errorf("WINEPREFIX = %q, want the compatdata directory %q", got["WINEPREFIX"], p.CompatData)
	}
	if strings.HasSuffix(got["WINEPREFIX"], "/pfx") {
		t.Error("WINEPREFIX points at the pfx subdirectory — Proton would nest another pfx inside it")
	}

	want := map[string]string{
		"WINEPREFIX":                       p.CompatData,
		"STEAM_COMPAT_DATA_PATH":           p.CompatData,
		"STEAM_COMPAT_CLIENT_INSTALL_PATH": p.SteamRoot,
		"PROTONPATH":                       p.ProtonPath,
		"GAMEID":                           "3980212092",
	}
	if len(got) != len(want) {
		t.Errorf("%d variables, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// GAMEID carries the appid so that a fallback to umu's own directory keeps
// prefixes separate. A constant there would put every game in ~/Games/umu/0,
// where conflicting Proton versions pile up until an install fails.
func TestEnvGameIDIsPerGame(t *testing.T) {
	t.Parallel()

	a := Prefix{CompatData: "/a", AppID: 3980212092}.Env()
	b := Prefix{CompatData: "/b", AppID: 3776912264}.Env()

	gameID := func(env []string) string {
		for _, e := range env {
			if v, ok := strings.CutPrefix(e, "GAMEID="); ok {
				return v
			}
		}
		return ""
	}

	if gameID(a) == gameID(b) {
		t.Errorf("two games share GAMEID %q", gameID(a))
	}
	if gameID(a) == "0" || gameID(b) == "0" {
		t.Error("GAMEID is the constant 0 — every game would share one prefix")
	}
}

// WinePrefix stays as a reference path — useful for checking the layout — but
// never reaches the environment.
func TestWinePrefixPath(t *testing.T) {
	t.Parallel()

	p := Prefix{CompatData: "/steam/steamapps/compatdata/42"}
	if got, want := p.WinePrefix(), "/steam/steamapps/compatdata/42/pfx"; got != want {
		t.Errorf("WinePrefix = %q, want %q", got, want)
	}
}

// Wine aborts when a program calls a function it only declares as a stub. That
// failure otherwise reaches the user as a bare "exit status 1", so the reason
// has to be picked out of the output. Line taken verbatim from a TMNT install.
func TestDepWatcherFindsUnimplementedCall(t *testing.T) {
	t.Parallel()

	const output = `INFO: Running 'Proton 11.0' using runtime 'steamrt4'
ntsync: up and running.
wine: Call from 7BC0B3FF to unimplemented function user32.dll.EndTask, aborting
`
	w := newDepWatcher()
	w.watch(strings.NewReader(output), nil)

	got := w.unimplementedCalls()
	if len(got) != 1 {
		t.Fatalf("found %d unimplemented calls, want 1: %v", len(got), got)
	}
	if got[0] != "user32.dll.EndTask" {
		t.Errorf("function %q, want user32.dll.EndTask", got[0])
	}
	// A stub is not a missing dependency; the two must not be confused.
	if deps := w.result(); len(deps) != 0 {
		t.Errorf("a stub was also reported as a dependency: %+v", deps)
	}
}

func TestDepWatcherDeduplicatesUnimplemented(t *testing.T) {
	t.Parallel()

	line := "wine: Call from 1 to unimplemented function user32.dll.EndTask, aborting\n"
	w := newDepWatcher()
	w.watch(strings.NewReader(strings.Repeat(line, 4)), nil)

	if got := w.unimplementedCalls(); len(got) != 1 {
		t.Errorf("the same stub was recorded %d times", len(got))
	}
}
