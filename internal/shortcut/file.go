package shortcut

import (
	"fmt"
	"os"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// Load reads shortcuts.vdf. A missing file is not an error: the user may have
// no non-Steam games at all. An empty tree with a ready "shortcuts" key comes
// back instead.
func Load(path string) (*vdf.Map, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			root := &vdf.Map{}
			if _, err := root.EnsurePath("shortcuts"); err != nil {
				return nil, err
			}
			return root, nil
		}
		return nil, fmt.Errorf("shortcut: cannot read %s: %w", path, err)
	}

	root, err := vdf.ReadBinary(data)
	if err != nil {
		return nil, fmt.Errorf("shortcut: parsing %s: %w", path, err)
	}
	if _, err := root.EnsurePath("shortcuts"); err != nil {
		return nil, fmt.Errorf("shortcut: %s: %w", path, err)
	}
	return root, nil
}

// Save writes the tree out after taking a backup into b, and returns the
// backup path.
//
// Steam has to be closed for this: it rewrites the file from memory on exit and
// would wipe our entry. The check does not live here — it belongs to the
// caller, who should verify it immediately before calling.
func Save(path string, root *vdf.Map, b atomicfile.Backups) (backup string, err error) {
	data, err := root.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("shortcut: serialising: %w", err)
	}
	return atomicfile.WriteWithBackup(path, data, b)
}
