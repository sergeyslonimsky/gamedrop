package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
)

func infoText(i gameInfo) string {
	var b strings.Builder
	i.render(&b)
	return b.String()
}

func managedInfo() gameInfo {
	m := marker.Marker{
		AppID:       3980212092,
		Source:      marker.SourceInstall,
		Proton:      "proton_11",
		Installer:   "/dl/setup_torchlight_ii.exe",
		InstalledAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
	}
	m.AddPatch("/dl/setup_tl2_dlc_1.exe", time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	m.AddPatch("/dl/patch_1.1.exe", time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	return gameInfo{
		game: game{
			Shortcut:   shortcut.Shortcut{AppID: 3980212092, Name: "Torchlight II", ExePath: "/lib/common/tl2/Torchlight2.exe"},
			dir:        "/lib/common/tl2",
			markerAt:   "/lib/common/tl2",
			compatData: "/steam/compatdata/3980212092",
		},
		dirSize:         "(2.1 GB)",
		hasPrefix:       true,
		prefixSize:      "(450 MB)",
		assigned:        "proton_11",
		assignedDisplay: "Proton 11.0",
		marker:          m,
	}
}

func TestInfoRenderManaged(t *testing.T) {
	t.Parallel()

	out := infoText(managedInfo())
	for _, want := range []string{
		"Torchlight II  (appid 3980212092)",
		"/lib/common/tl2 (2.1 GB)",
		"/steam/compatdata/3980212092 (450 MB)",
		"proton_11 (Proton 11.0)",
		"installed by gamedrop on 2026-12-01",
		"from /dl/setup_torchlight_ii.exe",
		"2026-12-02  setup_tl2_dlc_1.exe",
		"2026-12-03  patch_1.1.exe",
		"/lib/common/tl2/" + marker.FileName,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Same Proton as at install time: nothing to point out.
	if strings.Contains(out, "created with") {
		t.Errorf("a matching Proton was reported as a difference:\n%s", out)
	}
	if strings.Contains(out, "!") {
		t.Errorf("a healthy game shows a warning:\n%s", out)
	}
}

// Whatever would keep the game from starting gets said.
func TestInfoRenderProblems(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(*gameInfo)
		want   string
	}{
		{"executable gone", func(i *gameInfo) { i.exeMissing = true }, "! missing"},
		{"Proton not installed", func(i *gameInfo) { i.assignedDisplay = "" }, "! not installed"},
		{"no Proton assigned", func(i *gameInfo) { i.assigned = "" }, "without Proton"},
		{"no prefix yet", func(i *gameInfo) { i.hasPrefix = false }, "not created yet"},
		{"game running", func(i *gameInfo) { i.runningPID = 4242 }, "pid 4242"},
		{"prefix made by another Proton", func(i *gameInfo) { i.assigned = "proton_12"; i.assignedDisplay = "Proton 12.0" }, "created with proton_11"},
		{"added, not installed", func(i *gameInfo) { i.marker.Source = marker.SourceAdd }, "added with `add`"},
		{"no patches", func(i *gameInfo) { i.marker.Patches = nil }, "patches     none"},
		{"not managed", func(i *gameInfo) { i.markerErr = marker.ErrNotFound }, "not managed by gamedrop"},
		{"corrupt marker", func(i *gameInfo) { i.markerErr = errors.New("bad json") }, "unreadable: bad json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			i := managedInfo()
			tt.change(&i)
			if out := infoText(i); !strings.Contains(out, tt.want) {
				t.Errorf("want %q in:\n%s", tt.want, out)
			}
		})
	}
}

// collectInfo reads a real (synthetic) tree: Steam's config.vdf for Proton,
// the marker, the prefix on disk.
func TestCollectInfo(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	inst := &steam.Install{Root: root, Libraries: []steam.Library{{Path: root}}}
	const appID = 3980212092

	gameDir := filepath.Join(root, "steamapps", "common", "tl2")
	exe := filepath.Join(gameDir, "Torchlight2.exe")
	writeTestFile(t, exe, "MZ game")
	if err := marker.Write(gameDir, marker.Marker{AppID: appID, Source: marker.SourceInstall, Proton: "proton_11"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(inst.CompatDataPath(appID), "pfx"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, inst.ConfigPath(), `"InstallConfigStore" { "Software" { "Valve" { "Steam" { "CompatToolMapping" {
		"3980212092" { "name" "proton_11" "config" "" "priority" "250" } } } } } }`)

	ses := &session{inst: inst}
	i := collectInfo(inst, ses.game(shortcut.Shortcut{AppID: appID, Name: "Torchlight II", ExePath: exe}))

	if i.exeMissing {
		t.Error("an existing executable reported missing")
	}
	if !i.hasPrefix {
		t.Error("the prefix was not seen")
	}
	if i.assigned != "proton_11" {
		t.Errorf("assigned = %q, want proton_11 from config.vdf", i.assigned)
	}
	// No Proton build is installed in this tree, so there is no display name:
	// render then says the assignment points nowhere.
	if i.assignedDisplay != "" {
		t.Errorf("display = %q for a build that is not installed", i.assignedDisplay)
	}
	if i.markerErr != nil || i.marker.AppID != appID {
		t.Errorf("marker = %+v, err %v", i.marker, i.markerErr)
	}
	if i.dirSize == "" {
		t.Error("the game directory has no size")
	}
}
