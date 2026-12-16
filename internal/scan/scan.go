// Package scan finds the game's executables in an install directory and ranks
// them so the main binary comes first.
package scan

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Executable is one exe that was found.
type Executable struct {
	Path string
	Rel  string // path relative to the game directory, for display
	Size int64
	Junk bool // looks like a support program rather than the game
}

// junkPatterns are names that are plainly not the game. A match only pushes a
// file down the list; it never hides it. The user must be able to pick
// anything, including a launcher that happens to be called setup.
var junkPatterns = []string{
	"unins", "vcredist", "dxsetup", "directx", "dotnet", "oalinst",
	"crashhandler", "setup", "redist", "vc_redist", "ndp", "xnafx",
	"uninstall", "dxwebsetup", "physx", "openal",
}

// maxDepth bounds the walk: games put binaries in Bin, Binaries, Win64 and the
// like, but not ten levels down.
const maxDepth = 6

// Executables walks the directory and returns the executables it finds, sorted
// so the most likely main binary comes first.
//
// Order: non-junk by descending size (the main binary is usually the largest),
// then the junk, also by descending size.
func Executables(dir string) ([]Executable, error) {
	var out []Executable

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable subdirectory is no reason to abandon the walk.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if depth(dir, path) > maxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".exe") {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			rel = path
		}
		out = append(out, Executable{
			Path: path,
			Rel:  rel,
			Size: info.Size(),
			Junk: isJunk(d.Name()),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan: walking %s: %w", dir, err)
	}

	slices.SortStableFunc(out, func(a, b Executable) int {
		if a.Junk != b.Junk {
			if a.Junk {
				return 1
			}
			return -1
		}
		return cmp.Compare(b.Size, a.Size)
	})
	return out, nil
}

func depth(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return 0
	}
	if rel == "." {
		return 0
	}
	return strings.Count(rel, string(filepath.Separator)) + 1
}

func isJunk(name string) bool {
	lower := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	for _, p := range junkPatterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// RedistDirs looks for the dependency folders installers leave next to a game.
//
// This is the fallback source of the dependency hint: the primary one is the
// installer's own output, because InnoSetup deletes the redistributables it
// unpacked as soon as it is done with them. Some installers keep them, and for
// those this is worth the handful of lines.
func RedistDirs(dir string) ([]string, error) {
	// Spelling differs per publisher: GOG uses __redist with two underscores,
	// Steam releases use _CommonRedist. Verified on Torchlight II.
	wanted := []string{
		"_commonredist", "__redist", "_redist", "redist", "redistributables",
		"support", "directx", "dotnet", "vcredist",
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("scan: reading %s: %w", dir, err)
	}

	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		for _, w := range wanted {
			if name == w {
				out = append(out, filepath.Join(dir, e.Name()))
				break
			}
		}
	}
	return out, nil
}
