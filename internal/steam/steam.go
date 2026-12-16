// Package steam locates a Steam installation and everything gamedrop needs
// from it: libraries, the active account, installed Proton builds, and whether
// the client is running.
//
// Steam cannot be asked any of this directly: /usr/bin/steam is a shell wrapper
// with no "print your paths" mode, and the Steamworks API needs a running
// client, which by our own rules must not be there. So the package relies on
// the traces Steam leaves on disk itself.
package steam

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// Install is a located Steam installation.
type Install struct {
	// Home is the home directory the search started from. Kept so os.UserHomeDir
	// is not called repeatedly, and so tests can supply their own.
	Home string

	// Root is the installation root with symlinks resolved. On Fedora Atomic
	// that is /var/home/<user>/.local/share/Steam: /home there is a symlink to
	// /var/home.
	Root string

	// Libraries come from libraryfolders.vdf. The one matching Root is first,
	// if it is listed at all.
	Libraries []Library
}

// Open finds the Steam installation and reads its library list.
func Open(home string) (*Install, error) {
	root, err := FindRoot(home)
	if err != nil {
		return nil, err
	}
	inst := &Install{Home: home, Root: root}
	if inst.Libraries, err = readLibraries(root); err != nil {
		return nil, err
	}
	return inst, nil
}

// OpenDefault is Open for the current user's home directory.
func OpenDefault() (*Install, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("steam: cannot determine the home directory: %w", err)
	}
	return Open(home)
}

// rootCandidates are the symlinks Steam maintains, most trustworthy first.
// ~/.steam/root is the canonical one; the rest are kept for older layouts.
var rootCandidates = []string{
	".steam/root",
	".steam/steam",
	".local/share/Steam",
	".steam/Steam",
}

// FindRoot locates the Steam installation root.
func FindRoot(home string) (string, error) {
	var tried []string
	for _, rel := range rootCandidates {
		p := filepath.Join(home, rel)
		tried = append(tried, p)
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		if !looksLikeSteamRoot(resolved) {
			continue
		}
		return resolved, nil
	}

	// Last resort: Steam records its own path in registry.vdf, indirectly,
	// through SourceModInstallPath.
	if root, err := rootFromRegistry(home); err == nil {
		return root, nil
	}

	return "", fmt.Errorf("steam: no installation found, tried: %s", strings.Join(tried, ", "))
}

func looksLikeSteamRoot(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "steamapps"))
	return err == nil && st.IsDir()
}

func rootFromRegistry(home string) (string, error) {
	data, err := os.ReadFile(filepath.Join(home, ".steam", "registry.vdf"))
	if err != nil {
		return "", err
	}
	root, err := vdf.ParseText(data)
	if err != nil {
		return "", err
	}
	steamKey, ok := root.Path("Registry", "HKCU", "Software", "Valve", "Steam")
	if !ok {
		return "", errors.New("steam: registry.vdf has no HKCU > Software > Valve > Steam branch")
	}
	modPath, _ := steamKey.Get[string]("SourceModInstallPath")
	if modPath == "" {
		return "", errors.New("steam: registry.vdf has no SourceModInstallPath")
	}

	// The value looks like <root>/steamapps\sourcemods — the separators are
	// mixed because the path is assembled from Windows-shaped pieces.
	p := strings.ReplaceAll(modPath, `\`, "/")
	const suffix = "/steamapps/sourcemods"
	if !strings.HasSuffix(p, suffix) {
		return "", fmt.Errorf("steam: unexpected SourceModInstallPath %q", modPath)
	}
	candidate := strings.TrimSuffix(p, suffix)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	if !looksLikeSteamRoot(resolved) {
		return "", fmt.Errorf("steam: %q does not look like a Steam root", resolved)
	}
	return resolved, nil
}

// ConfigPath is config.vdf, where CompatToolMapping is written.
func (i *Install) ConfigPath() string {
	return filepath.Join(i.Root, "config", "config.vdf")
}

// CompatDataPath is a shortcut's prefix directory. The directory is named after
// the unsigned appid; verified on the live machine against four existing
// shortcuts.
//
// The prefix always lives in the root installation rather than in the chosen
// library: non-Steam shortcuts have no library to belong to.
func (i *Install) CompatDataPath(appID uint32) string {
	return filepath.Join(i.Root, "steamapps", "compatdata", fmt.Sprintf("%d", appID))
}

// ShaderCachePath is where Steam keeps the shaders it compiled for a game.
//
// It sits beside compatdata, keyed by the same unsigned appid, and is pure
// cache: Steam rebuilds it when the game runs again. It belongs with the prefix
// rather than with the game's files.
func (i *Install) ShaderCachePath(appID uint32) string {
	return filepath.Join(i.Root, "steamapps", "shadercache", fmt.Sprintf("%d", appID))
}
