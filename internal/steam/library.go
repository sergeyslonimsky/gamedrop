package steam

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// Library is a Steam library folder. There can be several, on different disks,
// which is why the game directory is computed from a library rather than from
// the installation root: otherwise a large game would always land on the system
// partition.
type Library struct {
	Path  string
	Label string
}

// SteamApps is this library's steamapps directory.
func (l Library) SteamApps() string { return filepath.Join(l.Path, "steamapps") }

// Common is where Steam puts game files, and where we put ours.
func (l Library) Common() string { return filepath.Join(l.SteamApps(), "common") }

// InstallDir is where a game with the given slug will end up.
func (l Library) InstallDir(slug string) string { return filepath.Join(l.Common(), slug) }

func readLibraries(root string) ([]Library, error) {
	path := filepath.Join(root, "steamapps", "libraryfolders.vdf")
	data, err := os.ReadFile(path)
	if err != nil {
		// The file may be missing on a very fresh installation; then there is
		// one library and it is the root itself.
		if os.IsNotExist(err) {
			return []Library{{Path: root}}, nil
		}
		return nil, fmt.Errorf("steam: cannot read %s: %w", path, err)
	}

	parsed, err := vdf.ParseText(data)
	if err != nil {
		return nil, fmt.Errorf("steam: parsing %s: %w", path, err)
	}
	folders, ok := parsed.Path("libraryfolders")
	if !ok {
		return nil, fmt.Errorf("steam: %s has no libraryfolders key", path)
	}

	var libs []Library
	for _, e := range folders.Entries {
		if e.Kind != vdf.KindMap || e.Map == nil {
			continue
		}
		p, ok := e.Map.Lookup("path")
		if !ok || p.Str == "" {
			continue
		}
		lib := Library{Path: filepath.Clean(p.Str)}
		if label, ok := e.Map.Lookup("label"); ok {
			lib.Label = label.Str
		}
		libs = append(libs, lib)
	}
	if len(libs) == 0 {
		return []Library{{Path: root}}, nil
	}

	// The library that matches the root goes first: that is the default.
	for i, l := range libs {
		if sameDir(l.Path, root) {
			libs[0], libs[i] = libs[i], libs[0]
			break
		}
	}
	return libs, nil
}

func sameDir(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		ra = filepath.Clean(a)
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		rb = filepath.Clean(b)
	}
	return ra == rb
}

// InstallDirOwner reports whether a directory of that name is already claimed
// by a real Steam game, returning the owner's appid or an empty string.
//
// Without this check a game could be installed into a directory that the same
// title, bought on Steam later, would then take over: Steam would start
// validating files that are not its own and delete them along with its own on
// uninstall.
func (l Library) InstallDirOwner(slug string) (string, error) {
	pattern := filepath.Join(l.SteamApps(), "appmanifest_*.acf")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return "", fmt.Errorf("steam: globbing %s: %w", pattern, err)
	}

	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			// The manifest may have been removed between Glob and read; that
			// is no reason to fail.
			if os.IsNotExist(err) {
				continue
			}
			return "", fmt.Errorf("steam: cannot read %s: %w", path, err)
		}
		parsed, err := vdf.ParseText(data)
		if err != nil {
			// A corrupt manifest belonging to someone else must not break an
			// install; skip it.
			continue
		}
		state, ok := parsed.Path("AppState")
		if !ok {
			continue
		}
		dir, ok := state.Lookup("installdir")
		if !ok || !strings.EqualFold(dir.Str, slug) {
			continue
		}
		appID := ""
		if e, ok := state.Lookup("appid"); ok {
			appID = e.Str
		}
		if appID == "" {
			appID = strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "appmanifest_"), ".acf")
		}
		return appID, nil
	}
	return "", nil
}
