// Package artwork finds a game's library pictures and puts them where Steam
// looks for a non-Steam game's custom artwork.
//
// Official pictures go first: what the publisher uploaded to the Steam store,
// and the logos and icons SteamGridDB marks as official. SteamGridDB has no such
// mark for covers and heroes, so without a store page those are its best-ranked
// community ones.
package artwork

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
)

// Kind is one of the pictures Steam shows for a game.
type Kind string

const (
	// Capsule is the vertical cover in the library grid.
	Capsule Kind = "capsule"
	// Wide is the horizontal cover, used for the most recent game.
	Wide Kind = "wide"
	// Hero is the background at the top of the game's page.
	Hero Kind = "hero"
	// Logo is the title drawn over the hero.
	Logo Kind = "logo"
	// Icon is the small picture in the list. Steam takes it from the shortcut's
	// icon field, not from the file's name.
	Icon Kind = "icon"
)

// Kinds lists every kind, in the order they are reported.
func Kinds() []Kind { return []Kind{Capsule, Wide, Hero, Logo, Icon} }

// ParseKinds reads a comma-separated list; an empty one means every kind.
func ParseKinds(list string) ([]Kind, error) {
	if strings.TrimSpace(list) == "" {
		return Kinds(), nil
	}
	var out []Kind
	for name := range strings.SplitSeq(list, ",") {
		k := Kind(strings.ToLower(strings.TrimSpace(name)))
		if !slices.Contains(Kinds(), k) {
			return nil, fmt.Errorf("unknown artwork %q: expected capsule, wide, hero, logo or icon", name)
		}
		if !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out, nil
}

// stem is the file name without its extension.
func (k Kind) stem(appID uint32) string {
	id := strconv.FormatUint(uint64(appID), 10)
	switch k {
	case Capsule:
		return id + "p"
	case Wide:
		return id
	default:
		return id + "_" + string(k)
	}
}

// extensions are the picture types that may already be there. The list matters
// for Wide: <appid>.json beside it holds the logo's position and is no picture.
var extensions = []string{".png", ".jpg", ".jpeg", ".webp", ".ico", ".tga"}

// Existing returns the pictures of this kind already in the grid directory.
func Existing(dir string, appID uint32, k Kind) []string {
	var out []string
	for _, ext := range extensions {
		path := filepath.Join(dir, k.stem(appID)+ext)
		if _, err := os.Stat(path); err == nil {
			out = append(out, path)
		}
	}
	return out
}

// Save writes the picture and returns its path. Pictures of the same kind under
// another extension are removed afterwards: with two of them, which one Steam
// shows is anybody's guess.
func Save(dir string, appID uint32, k Kind, p Picture) (string, error) {
	path := filepath.Join(dir, k.stem(appID)+p.Ext)
	if err := atomicfile.Write(path, p.Data); err != nil {
		return "", err
	}
	for _, old := range Existing(dir, appID, k) {
		if old == path {
			continue
		}
		if err := os.Remove(old); err != nil {
			return path, fmt.Errorf("artwork: removing the replaced picture: %w", err)
		}
	}
	return path, nil
}

// Picture is a downloaded file.
type Picture struct {
	Data []byte
	// Ext is the extension that matches the contents, with the dot.
	Ext string
	// Source says where the picture came from, for the user.
	Source string
}

// extensionOf recognises a picture by its first bytes. The server's word is not
// enough: an error page saved as a cover would show up as a blank tile.
func extensionOf(data []byte, k Kind) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return ".png", nil
	case k != Icon && bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return ".jpg", nil
	case k == Icon && bytes.HasPrefix(data, []byte("\x00\x00\x01\x00")):
		return ".ico", nil
	}
	return "", errors.New("not a picture Steam can show")
}
