package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/compat"
	"github.com/sergeyslonimsky/gamedrop/internal/marker"
	"github.com/sergeyslonimsky/gamedrop/internal/pathutil"
	"github.com/sergeyslonimsky/gamedrop/internal/shortcut"
	"github.com/sergeyslonimsky/gamedrop/internal/steam"
	"github.com/sergeyslonimsky/gamedrop/internal/tui"
	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// session is what every command starts from: the Steam installation, the
// account that is logged in, and that account's shortcuts.vdf.
type session struct {
	home          string
	inst          *steam.Install
	account       steam.Account
	shortcutsPath string
	// tree is shortcuts.vdf as last read. Writes go into it and out through
	// saveShortcuts.
	tree *vdf.Map
	// backups takes a copy of every Steam file before it is overwritten.
	backups atomicfile.Backups
}

func openSession() (*session, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	inst, err := steam.Open(home)
	if err != nil {
		return nil, err
	}
	account, err := inst.ActiveAccount()
	if err != nil {
		return nil, err
	}
	s := &session{
		home:          home,
		inst:          inst,
		account:       account,
		shortcutsPath: inst.ShortcutsPath(account),
		backups:       atomicfile.DefaultBackups(home),
	}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// reload reads shortcuts.vdf again, dropping whatever was read before.
func (s *session) reload() error {
	tree, err := shortcut.Load(s.shortcutsPath)
	if err != nil {
		return err
	}
	s.tree = tree
	return nil
}

// waitSteamClosed waits for Steam to be closed and then re-reads
// shortcuts.vdf. Every write goes through here.
//
// The re-read is the point. Steam rewrites shortcuts.vdf from memory on exit,
// so a copy read while it was running may be stale by the time it closes — a
// shortcut renamed or added in Steam meanwhile would be lost when ours is
// saved over it.
func (s *session) waitSteamClosed(yes bool) error {
	if err := ensureSteamClosed(s.home, yes); err != nil {
		return err
	}
	return s.reload()
}

func (s *session) shortcuts() []shortcut.Shortcut { return shortcut.List(s.tree) }

// saveShortcuts writes shortcuts.vdf after taking a backup, and returns the
// backup's path.
func (s *session) saveShortcuts() (string, error) {
	return shortcut.Save(s.shortcutsPath, s.tree, s.backups)
}

// saveConfig writes config.vdf after taking a backup, and returns the
// backup's path.
func (s *session) saveConfig(cfg *vdf.Map) (string, error) {
	return compat.Save(s.inst.ConfigPath(), cfg, s.backups)
}

// backupNote is the line that tells where the copy of a just-written file
// went: the way back if the write turns out wrong. Empty when there was no
// file to copy.
func backupNote(path string) string {
	if path == "" {
		return ""
	}
	return "\n               backup " + path
}

// game is a shortcut together with the places that belong to it.
type game struct {
	shortcut.Shortcut
	// dir is the game's root: its directory under steamapps/common however deep
	// the executable sits, or the executable's own directory elsewhere.
	dir string
	// markerAt is the directory holding .gamedrop.json, empty when there is none.
	markerAt string
	// compatData is the game's compatdata directory, the prefix's parent.
	compatData string
}

func (s *session) game(sc shortcut.Shortcut) game {
	g := game{
		Shortcut:   sc,
		dir:        gameRoot(s.inst, sc.ExePath),
		compatData: s.inst.CompatDataPath(sc.AppID),
	}
	g.markerAt, _ = markerDir(s.inst, sc.ExePath)
	return g
}

// pickGame resolves the game a command acts on: the one -game names, or the
// one chosen from a list.
func (s *session) pickGame(query string, yes bool) (game, error) {
	list := s.shortcuts()
	if len(list) == 0 {
		return game{}, errors.New("there are no non-Steam shortcuts in the library")
	}
	managed := func(sc shortcut.Shortcut) bool {
		_, ok := markerDir(s.inst, sc.ExePath)
		return ok
	}
	sc, err := chooseGame(list, query, yes, managed)
	if err != nil {
		return game{}, err
	}
	return s.game(sc), nil
}

// marker reads the game's marker; marker.ErrNotFound when it has none.
func (g game) marker() (marker.Marker, error) {
	if g.markerAt == "" {
		return marker.Marker{}, marker.ErrNotFound
	}
	return marker.Read(g.markerAt)
}

// chooseGame resolves the shortcut to act on, from -game or from a list.
// managed marks the games gamedrop installed in that list; nil marks none.
func chooseGame(list []shortcut.Shortcut, query string, yes bool, managed func(shortcut.Shortcut) bool) (shortcut.Shortcut, error) {
	if query != "" {
		return findShortcut(list, query)
	}
	if !interactive(yes) {
		return shortcut.Shortcut{}, errors.New("no terminal to choose in: name the game with -game <appid|name>")
	}

	choices := make([]tui.GameChoice, len(list))
	for i, s := range list {
		choices[i] = tui.GameChoice{
			Name:    s.Name,
			AppID:   s.AppID,
			Exe:     filepath.Base(s.ExePath),
			Managed: managed != nil && managed(s),
			Missing: !fileExists(s.ExePath),
		}
	}

	idx, err := tui.PickGame(choices)
	if err != nil {
		if errors.Is(err, tui.ErrCanceled) {
			return shortcut.Shortcut{}, errors.New("cancelled")
		}
		return shortcut.Shortcut{}, err
	}
	return list[idx], nil
}

// findShortcut looks a shortcut up by appid or by name. Names are matched
// case-insensitively and by substring: typing "Torchlight II" in full is a
// chore, and an exact match always wins over partial ones.
func findShortcut(list []shortcut.Shortcut, query string) (shortcut.Shortcut, error) {
	if id, err := strconv.ParseUint(query, 10, 32); err == nil {
		for _, s := range list {
			if s.AppID == uint32(id) {
				return s, nil
			}
		}
		return shortcut.Shortcut{}, fmt.Errorf("no shortcut with appid %s", query)
	}

	var matches []shortcut.Shortcut
	lower := strings.ToLower(query)
	for _, s := range list {
		if strings.EqualFold(s.Name, query) {
			return s, nil
		}
		if strings.Contains(strings.ToLower(s.Name), lower) {
			matches = append(matches, s)
		}
	}

	switch len(matches) {
	case 0:
		return shortcut.Shortcut{}, fmt.Errorf("no shortcut matching %q", query)
	case 1:
		return matches[0], nil
	default:
		var names []string
		for _, s := range matches {
			names = append(names, fmt.Sprintf("%s (%d)", s.Name, s.AppID))
		}
		return shortcut.Shortcut{}, fmt.Errorf("%q matches several shortcuts, use the appid:\n  %s",
			query, strings.Join(names, "\n  "))
	}
}

// gameRoot works out the game's own directory.
//
// Under a Steam library the answer is exact rather than guessed: everything in
// steamapps/common is one directory per game, so the game's root is the first
// level below common no matter how deep the current executable sits. Borderlands
// keeps its binary in Binaries/ and its redistributables in Prerequisites/;
// starting from the current executable's own directory would only ever show the
// contents of Binaries/.
//
// Anywhere else — a game added with `add`, a portable copy brought over from
// Windows — there is no layout to rely on, so the executable's own directory
// stays the answer. Walking up on a hunch could offer up somebody's entire home
// directory.
func gameRoot(inst *steam.Install, exePath string) string {
	resolved := pathutil.Canonical(exePath)
	for _, lib := range inst.Libraries {
		common := pathutil.Canonical(lib.Common())
		rel, err := filepath.Rel(common, resolved)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		// The first segment names the game's directory; anything after it is
		// the path inside the game.
		first, _, found := strings.Cut(rel, string(filepath.Separator))
		if !found || first == "" {
			continue
		}
		return filepath.Join(common, first)
	}
	return filepath.Dir(exePath)
}

// markerDir finds the directory that holds a game's marker.
//
// install writes it to the game's root. Older versions wrote it next to the
// executable, which for games keeping theirs in Binaries/ or bin/x64 is below
// the root, so that is looked at second. The root goes first: if both exist,
// the one at the root is the newer. Presence of the file is enough here: a
// corrupt marker is still the game's, and Read reports it to whoever goes on to
// use it.
func markerDir(inst *steam.Install, exePath string) (string, bool) {
	for _, dir := range []string{gameRoot(inst, exePath), filepath.Dir(exePath)} {
		if _, err := os.Stat(marker.Path(dir)); err == nil {
			return dir, true
		}
	}
	return "", false
}
