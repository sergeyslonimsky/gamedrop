// Package shortcut builds the non-Steam game entries in shortcuts.vdf: it
// works out the appid, assembles an entry shaped the way Steam writes them, and
// updates an existing entry rather than creating a duplicate.
package shortcut

import (
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// shortcutBit is the high bit Steam sets on non-Steam games. All four
// shortcuts on the live machine have it.
const shortcutBit = 0x80000000

// Shortcut is what we know about a game. Steam fills in the rest of the entry
// (icon, LastPlayTime and so on) itself, and an update leaves those alone.
type Shortcut struct {
	AppID    uint32
	Name     string
	ExePath  string // full path to the exe, unquoted — the entry adds the quotes
	StartDir string // the game's directory, unquoted
}

// PlaceholderExe builds the string the appid is derived from before the install.
//
// The real path to the game's exe is unknown before the install — it gets
// picked afterwards — yet the appid is needed earlier, because the prefix path
// depends on it. So it is computed from the planned install directory, and once
// the exe is chosen the appid is NOT recomputed: Steam only derives it when a
// shortcut is created through its own interface, and since we write the file we
// choose the identifier once.
//
// This string's format is part of the contract and frozen for good: quoted,
// with exactly one trailing slash. Change it and the same game gets a different
// appid, so a second run creates a duplicate instead of updating the entry and
// orphans the old prefix.
func PlaceholderExe(installDir string) string {
	return `"` + strings.TrimRight(installDir, "/") + `/"`
}

// ComputeAppID is Steam's formula for non-Steam shortcuts.
//
// It could not be reproduced against the existing shortcuts on the live machine
// — most likely they were created pointing at a setup.exe and had their path
// edited later, because Steam does not recompute the appid on an edit. That
// does not matter here: Steam never validates the identifier, and the formula
// serves only as a deterministic generator, so that a second run for the same
// game yields the same number.
func ComputeAppID(exe, name string) uint32 {
	return crc32.ChecksumIEEE([]byte(exe+name)) | shortcutBit
}

// AppIDForInstall is the appid for a planned install directory and game name.
func AppIDForInstall(installDir, name string) uint32 {
	return ComputeAppID(PlaceholderExe(installDir), name)
}

// Signed is how the appid goes into the file: a signed int32. Outside the file
// — the compatdata directory name, the CompatToolMapping key — the same number
// is unsigned.
func Signed(appID uint32) int32 { return int32(appID) }

// EnsureUnique picks a free identifier when the computed one is already taken
// by another shortcut or another prefix. The high bit is preserved.
func EnsureUnique(appID uint32, taken func(uint32) bool) (uint32, error) {
	id := appID | shortcutBit
	for i := 0; i < 1000; i++ {
		if !taken(id) {
			return id, nil
		}
		id = (id + 1) | shortcutBit
	}
	return 0, fmt.Errorf("shortcut: no free appid near %d", appID)
}

// newEntry builds an entry with the fields in the order Steam uses. The order
// does not matter to Steam, but keeping the familiar one is cheaper than
// puzzling over diffs later.
//
// Taken from a live shortcuts.vdf: FlatpakAppID and sortas are present in real
// entries even though most descriptions of the format do not mention them.
func (s Shortcut) newEntry() *vdf.Map {
	m := &vdf.Map{}
	m.SetInt32("appid", Signed(s.AppID))
	m.SetString("AppName", s.Name)
	m.SetString("Exe", quote(s.ExePath))
	m.SetString("StartDir", startDir(s.StartDir))
	m.SetString("icon", "")
	m.SetString("ShortcutPath", "")
	m.SetString("LaunchOptions", "")
	m.SetInt32("IsHidden", 0)
	m.SetInt32("AllowDesktopConfig", 1)
	m.SetInt32("AllowOverlay", 1)
	m.SetInt32("OpenVR", 0)
	m.SetInt32("Devkit", 0)
	m.SetString("DevkitGameID", "")
	m.SetInt32("DevkitOverrideAppID", 0)
	m.SetInt32("LastPlayTime", 0)
	m.SetString("FlatpakAppID", "")
	m.SetString("sortas", "")
	m.Entries = append(m.Entries, vdf.Entry{Key: "tags", Kind: vdf.KindMap, Map: &vdf.Map{}})
	return m
}

// quote wraps Exe in quotes. That is how Steam writes it and how it passes the
// path on, so spaces inside are safe.
func quote(path string) string { return `"` + path + `"` }

// startDir returns StartDir unquoted and with a trailing slash. That is not an
// oversight: in a live file Steam quotes only Exe and leaves StartDir bare.
func startDir(dir string) string {
	return strings.TrimRight(dir, "/") + "/"
}

// Upsert adds a shortcut, or updates the existing one with the same appid.
//
// Updating rather than appending is what makes a rerun idempotent. Only our own
// fields are touched: icon, LastPlayTime and the tags may have been set by
// Steam.
func Upsert(root *vdf.Map, s Shortcut) (created bool, err error) {
	if root == nil {
		return false, fmt.Errorf("shortcut: empty shortcuts.vdf tree")
	}
	list, err := root.EnsurePath("shortcuts")
	if err != nil {
		return false, fmt.Errorf("shortcut: %w", err)
	}

	if existing := find(list, s.AppID); existing != nil {
		existing.SetString("AppName", s.Name)
		existing.SetString("Exe", quote(s.ExePath))
		existing.SetString("StartDir", startDir(s.StartDir))
		return false, nil
	}

	list.Entries = append(list.Entries, vdf.Entry{
		Key:  nextKey(list),
		Kind: vdf.KindMap,
		Map:  s.newEntry(),
	})
	return true, nil
}

// IconPath returns the shortcut's icon field; empty when it has none.
func IconPath(root *vdf.Map, appID uint32) string {
	list, ok := root.Path("shortcuts")
	if !ok {
		return ""
	}
	entry := find(list, appID)
	if entry == nil {
		return ""
	}
	icon, _ := entry.Get[string]("icon")
	return strings.Trim(icon, `"`)
}

// SetIcon points the shortcut's icon field at a picture. It reports false when
// there is no such shortcut.
func SetIcon(root *vdf.Map, appID uint32, path string) bool {
	list, ok := root.Path("shortcuts")
	if !ok {
		return false
	}
	entry := find(list, appID)
	if entry == nil {
		return false
	}
	entry.SetString("icon", path)
	return true
}

// Remove deletes a shortcut by appid and renumbers the rest: Steam expects the
// keys "0", "1", "2"… to run without gaps.
func Remove(root *vdf.Map, appID uint32) bool {
	list, ok := root.Path("shortcuts")
	if !ok {
		return false
	}
	for i, e := range list.Entries {
		if e.Kind != vdf.KindMap || e.Map == nil {
			continue
		}
		if id, ok := entryAppID(e.Map); ok && id == appID {
			list.Entries = append(list.Entries[:i], list.Entries[i+1:]...)
			for j := range list.Entries {
				list.Entries[j].Key = strconv.Itoa(j)
			}
			return true
		}
	}
	return false
}

// List returns the shortcuts in the order they appear in the file.
func List(root *vdf.Map) []Shortcut {
	list, ok := root.Path("shortcuts")
	if !ok {
		return nil
	}
	var out []Shortcut
	for _, entry := range list.Maps() {
		id, ok := entryAppID(entry)
		if !ok {
			continue
		}
		s := Shortcut{AppID: id}
		s.Name, _ = entry.Get[string]("AppName")
		exe, _ := entry.Get[string]("Exe")
		s.ExePath = strings.Trim(exe, `"`)
		dir, _ := entry.Get[string]("StartDir")
		s.StartDir = strings.Trim(dir, `"`)
		out = append(out, s)
	}
	return out
}

func find(list *vdf.Map, appID uint32) *vdf.Map {
	for _, entry := range list.Maps() {
		if id, ok := entryAppID(entry); ok && id == appID {
			return entry
		}
	}
	return nil
}

// entryAppID reads a shortcut's appid. Steam stores it as a signed int32; the
// bits are the unsigned appid that names compatdata.
func entryAppID(m *vdf.Map) (uint32, bool) {
	id, ok := m.Get[int32]("appid")
	return uint32(id), ok
}

// nextKey picks the key for a new entry: the lowest free number rather than
// simply len(Entries), because the file may arrive with a gap left by somebody
// else's deletion.
func nextKey(list *vdf.Map) string {
	used := map[int]bool{}
	for _, e := range list.Entries {
		if n, err := strconv.Atoi(e.Key); err == nil {
			used[n] = true
		}
	}
	for i := 0; ; i++ {
		if !used[i] {
			return strconv.Itoa(i)
		}
	}
}
