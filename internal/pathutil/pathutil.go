// Package pathutil compares paths the way the filesystem sees them rather than
// the way they are spelled.
//
// Textual comparison is not enough here. On Fedora Atomic /home is a symlink to
// /var/home, so the same file arrives spelled two ways: Steam stores resolved
// paths in its files, while a path typed on the command line keeps whatever the
// shell expanded. Comparing strings once made gamedrop rewrite shortcuts.vdf to
// the value it already held, and warn about a directory change that never
// happened.
package pathutil

import (
	"path/filepath"
	"strings"
)

// Canonical resolves symlinks. A path that does not exist has its nearest
// existing ancestor resolved instead and the rest appended, so it still
// compares equal to a resolved spelling of the same place.
func Canonical(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if parent := filepath.Dir(p); parent != p {
		return filepath.Join(Canonical(parent), filepath.Base(p))
	}
	return p
}

// Same reports whether two paths name the same place.
func Same(a, b string) bool {
	return a == b || Canonical(a) == Canonical(b)
}

// Within reports whether path is dir itself or lies below it. A sibling whose
// name merely starts the same — borderlands2 next to borderlands — is not.
func Within(dir, path string) bool {
	rel, err := filepath.Rel(Canonical(dir), Canonical(path))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
