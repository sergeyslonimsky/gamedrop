// Package marker records what gamedrop installed, in a file next to the game.
//
// Without it there is no reliable way to tell our directories from directories
// that existed before us. Steam considers a folder installed only when an
// appmanifest claims it, so a game we put in steamapps/common is invisible to
// Steam and indistinguishable from anything else a user might have dropped
// there. Deleting a directory we did not create is the one mistake that costs
// the user real data, so `remove` refuses to touch a directory without a marker.
//
// The marker also lets `list` report games whose shortcut was lost — for
// instance after the user restored an older shortcuts.vdf.
package marker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
)

// FileName is the marker's name inside the game directory. The leading dot
// keeps it out of the way in file managers and out of most game file scans.
const FileName = ".gamedrop.json"

// Version is the marker schema version. It exists so a future gamedrop can
// recognise markers it does not fully understand instead of guessing.
const Version = 1

// Source records how the game got into its directory. It decides whether
// `remove -files` may delete that directory.
type Source string

const (
	// SourceInstall means gamedrop created the directory and ran an installer
	// into it. Only these directories may be deleted.
	SourceInstall Source = "install"
	// SourceAdd means the game was already on disk and gamedrop only added a
	// shortcut for it. The directory predates us and is never ours to delete.
	SourceAdd Source = "add"
)

// Marker is what we know about a game gamedrop manages.
type Marker struct {
	Version int    `json:"version"`
	AppID   uint32 `json:"appid"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`

	// Source distinguishes a directory we created from one that was already
	// there. Without it, `add` on a game sitting in steamapps/common would hand
	// `remove -files` permission to delete somebody else's files.
	Source Source `json:"source"`

	// Proton is the compatibility tool assigned at install time. Informational:
	// the authority is CompatToolMapping in config.vdf, which the user may
	// change from Steam's own interface at any point.
	Proton string `json:"proton,omitempty"`

	// Installer is the path to the setup program the game came from. Useful
	// when reinstalling, and empty for games added with `add`.
	Installer string `json:"installer,omitempty"`

	// InstalledAt is when the marker was written, in UTC.
	InstalledAt time.Time `json:"installed_at"`

	// Patches are the setup programs `patch` ran on top of the game — DLC,
	// patches — oldest first. With Installer, the list is the recipe for
	// rebuilding the game after the prefix or the directory is lost.
	Patches []Patch `json:"patches,omitempty"`
}

// Patch is one setup program run on top of the game.
type Patch struct {
	Installer   string    `json:"installer"`
	InstalledAt time.Time `json:"installed_at"`
}

// AddPatch records a setup program. Running the same one again moves it to the
// end with the new time rather than listing it twice: the list is what was
// applied and in which order, not a log of attempts.
func (m *Marker) AddPatch(installer string, at time.Time) {
	for i, p := range m.Patches {
		if p.Installer == installer {
			m.Patches = append(m.Patches[:i], m.Patches[i+1:]...)
			break
		}
	}
	m.Patches = append(m.Patches, Patch{Installer: installer, InstalledAt: at.UTC()})
}

// ErrNotFound reports that a directory has no marker. It is not a failure:
// directories added with `add`, or created before gamedrop existed, simply
// have none.
var ErrNotFound = errors.New("marker: not found")

// Path returns the marker's location for a game directory.
func Path(gameDir string) string { return filepath.Join(gameDir, FileName) }

// Write stores the marker in the game directory.
//
// The write is atomic. The marker is rewritten after every patch, and a torn
// write would leave JSON that Read rejects — which makes `remove -files` refuse
// a directory that is provably ours.
func Write(gameDir string, m Marker) error {
	m.Version = Version
	if m.InstalledAt.IsZero() {
		m.InstalledAt = time.Now().UTC()
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marker: encode: %w", err)
	}
	data = append(data, '\n')

	path := Path(gameDir)
	if err := atomicfile.Write(path, data); err != nil {
		return fmt.Errorf("marker: write %s: %w", path, err)
	}
	return nil
}

// Read loads the marker from a game directory. A missing marker returns
// ErrNotFound; a corrupt one returns a decoding error, because silently
// treating it as missing would make `remove` refuse to clean up a directory
// that is provably ours.
func Read(gameDir string) (Marker, error) {
	path := Path(gameDir)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Marker{}, ErrNotFound
		}
		return Marker{}, fmt.Errorf("marker: read %s: %w", path, err)
	}

	var m Marker
	if err := json.Unmarshal(data, &m); err != nil {
		return Marker{}, fmt.Errorf("marker: parse %s: %w", path, err)
	}
	return m, nil
}

// Exists reports whether the directory carries a readable marker.
func Exists(gameDir string) bool {
	_, err := Read(gameDir)
	return err == nil
}

// CreatedByInstall reports whether gamedrop created this directory itself.
//
// Markers written before Source existed carry an empty value. Those are treated
// as installs, because at the time only `install` wrote markers at all.
func (m Marker) CreatedByInstall() bool {
	return m.Source == SourceInstall || m.Source == ""
}

// Found is a marker together with the directory it was read from.
type Found struct {
	Marker
	Dir string
}

// Scan reads the markers of every game directly inside a steamapps/common
// directory.
//
// Only one level down is searched, because that is exactly how Steam lays the
// directory out: one folder per game. Going deeper would pick up markers that
// games happen to carry inside themselves.
func Scan(commonDir string) ([]Found, error) {
	entries, err := os.ReadDir(commonDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("marker: reading %s: %w", commonDir, err)
	}

	var out []Found
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(commonDir, e.Name())
		m, err := Read(dir)
		if err != nil {
			// A directory without a marker is the normal case — every game
			// Steam installed is one. A corrupt marker is skipped too: `list`
			// is not the place to fail over somebody's stray file.
			continue
		}
		out = append(out, Found{Marker: m, Dir: dir})
	}
	return out, nil
}

// Remove deletes the marker. A missing marker is not an error: the caller is
// about to delete the whole directory anyway.
func Remove(gameDir string) error {
	err := os.Remove(Path(gameDir))
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("marker: remove: %w", err)
	}
	return nil
}
