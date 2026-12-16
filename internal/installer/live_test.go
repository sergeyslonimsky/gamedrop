package installer

import (
	"os"
	"strings"
	"testing"
)

// TestLiveVersionInfo reads VERSIONINFO out of a real installer. The path comes
// from GAMEDROP_SETUP, and the test is skipped without it: multi-gigabyte
// fixtures have no place in a repository.
//
//	GAMEDROP_SETUP=~/Downloads/setup_game.exe go test ./internal/installer/ -v
func TestLiveVersionInfo(t *testing.T) {
	path := os.Getenv("GAMEDROP_SETUP")
	if path == "" {
		t.Skip("GAMEDROP_SETUP is not set")
	}

	vi, err := ReadVersionInfo(path)
	if err != nil {
		t.Fatalf("ReadVersionInfo: %v", err)
	}
	t.Logf("ProductName:     %q", vi.ProductName)
	t.Logf("FileDescription: %q", vi.FileDescription)
	t.Logf("InternalName:    %q", vi.InternalName)
	t.Logf("Comments:        %q", vi.Comments)
	t.Logf("GameName():      %q", vi.GameName())
	t.Logf("Detect():        %s", vi.Detect())

	if vi.GameName() == "" {
		t.Log("no name extracted — in a real run the field would be left empty")
	}
	// Trailing spaces are unacceptable: they would end up in AppName and from
	// there in the crc32 that produces the appid.
	if got := vi.GameName(); got != strings.TrimSpace(got) {
		t.Errorf("the name has whitespace on its edges: %q", got)
	}
}
