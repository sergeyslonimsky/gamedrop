// Package compat records the compatibility tool in config.vdf.
//
// Without that entry Steam launches a non-Steam game natively and it does not
// start; the user would have to turn Proton on by hand in the game's
// properties. This step and the edit to shortcuts.vdf are exactly the manual
// routine gamedrop automates.
package compat

import (
	"fmt"
	"os"
	"strconv"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// mappingPath is the branch of config.vdf where Proton assignments live.
var mappingPath = []string{"InstallConfigStore", "Software", "Valve", "Steam", "CompatToolMapping"}

// DefaultPriority is the value Steam gives its own entries. Verified on the
// live machine: all five existing entries have priority "250".
const DefaultPriority = "250"

// Mapping is one CompatToolMapping entry.
//
// The field names are lower case — not sloppiness but what is actually in the
// file: `name`, `config`, `priority`. Capitalised, Steam does not see the entry.
type Mapping struct {
	Name     string // the tool's internal name: proton_11, GE-Proton11-6-x86_64
	Config   string // usually empty
	Priority string // usually "250"
}

// Load reads config.vdf. Unlike shortcuts.vdf, a missing file here is
// suspicious: any Steam that has ever run has a config.vdf, so its absence
// means we picked the wrong root.
func Load(path string) (*vdf.Map, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("compat: cannot read %s: %w", path, err)
	}
	root, err := vdf.ParseText(data)
	if err != nil {
		return nil, fmt.Errorf("compat: parsing %s: %w", path, err)
	}
	return root, nil
}

// Save writes config.vdf out whole after taking a backup, and returns the
// backup path.
//
// Rewriting the whole file is safe: a byte-identical round trip was verified
// against a live 33 KB config.vdf — with no changes in the tree the file does
// not move by a single byte. Parsing does drop comments, but config.vdf has
// none.
func Save(path string, root *vdf.Map) (backup string, err error) {
	data, err := root.MarshalText()
	if err != nil {
		return "", fmt.Errorf("compat: serialising: %w", err)
	}
	return atomicfile.WriteWithBackup(path, data)
}

// Set assigns a compatibility tool to a game. The key is the unsigned appid as
// a decimal string — the same form that names the compatdata directory.
//
// An existing entry is updated rather than duplicated: a second run for the
// same game should not leave litter.
func Set(root *vdf.Map, appID uint32, m Mapping) error {
	if m.Name == "" {
		return fmt.Errorf("compat: empty tool name for appid %d", appID)
	}
	if m.Priority == "" {
		m.Priority = DefaultPriority
	}

	mapping, err := root.EnsurePath(mappingPath...)
	if err != nil {
		return fmt.Errorf("compat: %w", err)
	}
	entry, err := mapping.EnsurePath(key(appID))
	if err != nil {
		return fmt.Errorf("compat: %w", err)
	}

	entry.SetString("name", m.Name)
	entry.SetString("config", m.Config)
	entry.SetString("priority", m.Priority)
	return nil
}

// Get returns a game's assignment if there is one.
func Get(root *vdf.Map, appID uint32) (Mapping, bool) {
	mapping, ok := root.Path(mappingPath...)
	if !ok {
		return Mapping{}, false
	}
	e, ok := mapping.Lookup(key(appID))
	if !ok || e.Kind != vdf.KindMap || e.Map == nil {
		return Mapping{}, false
	}

	var m Mapping
	if v, ok := e.Map.Lookup("name"); ok {
		m.Name = v.Str
	}
	if v, ok := e.Map.Lookup("config"); ok {
		m.Config = v.Str
	}
	if v, ok := e.Map.Lookup("priority"); ok {
		m.Priority = v.Str
	}
	return m, true
}

// Remove drops an assignment. It returns false when there was none.
func Remove(root *vdf.Map, appID uint32) bool {
	mapping, ok := root.Path(mappingPath...)
	if !ok {
		return false
	}
	want := key(appID)
	for i, e := range mapping.Entries {
		if e.Key == want {
			mapping.Entries = append(mapping.Entries[:i], mapping.Entries[i+1:]...)
			return true
		}
	}
	return false
}

// ToolNames returns the tool names Steam has already written.
//
// Useful as a cross-check: an official Proton's internal name is derived by
// convention from its directory name, and Steam diagnoses a miss in no way at
// all — it silently ignores the mapping and the game starts without Proton.
func ToolNames(root *vdf.Map) map[string]bool {
	names := map[string]bool{}
	mapping, ok := root.Path(mappingPath...)
	if !ok {
		return names
	}
	for _, e := range mapping.Entries {
		if e.Kind != vdf.KindMap || e.Map == nil {
			continue
		}
		if n, ok := e.Map.Lookup("name"); ok && n.Str != "" {
			names[n.Str] = true
		}
	}
	return names
}

func key(appID uint32) string { return strconv.FormatUint(uint64(appID), 10) }
