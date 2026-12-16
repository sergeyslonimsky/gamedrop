package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
)

var sample = []shortcut.Shortcut{
	{AppID: 3776912264, Name: "Hotline Miami", ExePath: "/steam/common/hotline_miami/HotlineMiami_Original.exe"},
	{AppID: 2157762690, Name: "Dark Souls III", ExePath: "/games/DARK SOULS III/Game/DarkSoulsIII.exe"},
}

// writeTestFile creates a file with its parent directories.
func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
