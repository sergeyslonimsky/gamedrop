package steam

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// Proton is an installed compatibility tool.
type Proton struct {
	// Name is the internal name CompatToolMapping uses (proton_11,
	// GE-Proton11-6-x86_64). Get it wrong and Steam says nothing at all — it
	// silently ignores the mapping and the game starts without Proton.
	Name string
	// Display is what the user sees.
	Display string
	// Path is the build's directory; it goes into PROTONPATH.
	Path string
	// Custom marks a build from compatibilitytools.d rather than an official one.
	Custom bool

	major  int  // for ordering official builds
	stable bool // not Beta, Experimental or Hotfix
}

// ProtonTools collects every available build: the official ones from the common
// directory of each library, and custom ones from compatibilitytools.d.
//
// A toolmanifest.vdf file marks a directory as a compatibility tool; all six
// builds on the live machine have one.
func (i *Install) ProtonTools() ([]Proton, error) {
	var out []Proton
	seen := map[string]bool{}

	for _, lib := range i.Libraries {
		entries, err := os.ReadDir(lib.Common())
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("steam: walking %s: %w", lib.Common(), err)
		}
		for _, e := range entries {
			if !e.IsDir() || !strings.HasPrefix(e.Name(), "Proton") {
				continue
			}
			dir := filepath.Join(lib.Common(), e.Name())
			if !isCompatTool(dir) || seen[dir] {
				continue
			}
			seen[dir] = true
			out = append(out, officialProton(dir, e.Name()))
		}
	}

	customDir := filepath.Join(i.Home, ".steam", "root", "compatibilitytools.d")
	entries, err := os.ReadDir(customDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("steam: walking %s: %w", customDir, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(customDir, e.Name())
		name, err := customToolName(dir)
		if err != nil {
			// A directory without a usable manifest is not a tool.
			continue
		}
		out = append(out, Proton{Name: name, Display: name, Path: dir, Custom: true})
	}

	// Order: official stable builds newest first, then the unstable ones, then
	// custom builds. The first element is a sensible default.
	slices.SortStableFunc(out, func(a, b Proton) int {
		if a.Custom != b.Custom {
			return cmp.Compare(boolRank(a.Custom), boolRank(b.Custom))
		}
		if a.Custom {
			return cmp.Compare(a.Name, b.Name)
		}
		if a.stable != b.stable {
			return cmp.Compare(boolRank(!a.stable), boolRank(!b.stable))
		}
		return cmp.Compare(b.major, a.major)
	})
	return out, nil
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isCompatTool(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "toolmanifest.vdf"))
	return err == nil
}

var protonVersionRe = regexp.MustCompile(`^(\d+)`)

// officialProton derives an official build's internal name from its directory
// name.
//
// Official builds have no compatibilitytool.vdf — only Steam knows their names,
// from its own appinfo — so a convention is all that is left. Verified on the
// live machine against the existing CompatToolMapping entries:
//
//	Proton 11.0            -> proton_11
//	Proton 9.0 (Beta)      -> proton_9
//	Proton - Experimental  -> proton_experimental
//	Proton Hotfix          -> proton_hotfix
func officialProton(dir, dirName string) Proton {
	rest := strings.TrimSpace(strings.TrimPrefix(dirName, "Proton"))
	rest = strings.TrimSpace(strings.TrimPrefix(rest, "-"))

	p := Proton{Display: dirName, Path: dir, stable: true}

	if m := protonVersionRe.FindStringSubmatch(rest); m != nil {
		p.Name = "proton_" + m[1]
		p.major, _ = strconv.Atoi(m[1])
		// "9.0 (Beta)" has a version but is not a stable build.
		if strings.Contains(strings.ToLower(rest), "beta") {
			p.stable = false
		}
		return p
	}

	word := strings.ToLower(rest)
	if idx := strings.IndexAny(word, " \t"); idx > 0 {
		word = word[:idx]
	}
	if word == "" {
		word = "unknown"
	}
	p.Name = "proton_" + word
	p.stable = false // Experimental and Hotfix do not count as stable
	return p
}

// customToolName takes a custom build's internal name from its manifest.
//
// The directory name will not do: on the live machine the directory
// UMU-Proton-10.0-4 declares itself as UMU-Proton-10.0-4-proton.
func customToolName(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "compatibilitytool.vdf"))
	if err != nil {
		return "", err
	}
	parsed, err := vdf.ParseText(data)
	if err != nil {
		return "", err
	}
	tools, ok := parsed.Path("compatibilitytools", "compat_tools")
	if !ok || len(tools.Entries) == 0 {
		return "", fmt.Errorf("steam: the manifest in %s has no compat_tools", dir)
	}
	return tools.Entries[0].Key, nil
}
