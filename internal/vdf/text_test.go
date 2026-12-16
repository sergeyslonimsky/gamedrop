package vdf

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every fixture came off a working machine (Bazzite): written either by Steam
// itself or by the authors of the Proton builds. The format is checked against
// them rather than against our idea of the format.
func textFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("cannot read fixture %s: %v", name, err)
	}
	return data
}

// TestTextRoundTripIsByteIdentical holds the text format to the same standard
// as the binary one: read and write a Steam file without changing a byte.
// compatibilitytool.vdf is excluded because it carries comments, which parsing
// drops.
func TestTextRoundTripIsByteIdentical(t *testing.T) {
	t.Parallel()

	for _, name := range []string{
		"libraryfolders.vdf",
		"appmanifest_221680.acf",
		"registry.vdf",
		"loginusers.vdf",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			orig := textFixture(t, name)
			root, err := ParseText(orig)
			if err != nil {
				t.Fatalf("ParseText: %v", err)
			}
			got, err := root.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText: %v", err)
			}
			if !bytes.Equal(orig, got) {
				for i := 0; i < min(len(orig), len(got)); i++ {
					if orig[i] != got[i] {
						t.Fatalf("difference at byte %d of %d\nwas:  %q\nis:   %q",
							i, len(orig),
							orig[max(0, i-40):min(len(orig), i+40)],
							got[max(0, i-40):min(len(got), i+40)])
					}
				}
				t.Fatalf("length changed: %d in, %d out", len(orig), len(got))
			}
		})
	}
}

// TestTextRoundTripExtra runs the same round trip over arbitrary files that do
// not live in the repository: a personal config.vdf, other people's
// appmanifests, unfamiliar Proton manifests. Paths are comma separated in
// GAMEDROP_VDF_FILES.
//
//	GAMEDROP_VDF_FILES=~/.local/share/Steam/config/config.vdf go test ./internal/vdf/
//
// It exists because config.vdf is the one text file this tool writes, and it
// cannot go into the repository: it holds account data.
func TestTextRoundTripExtra(t *testing.T) {
	t.Parallel()

	list := os.Getenv("GAMEDROP_VDF_FILES")
	if list == "" {
		t.Skip("GAMEDROP_VDF_FILES is not set")
	}

	for _, path := range strings.Split(list, ",") {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()

			orig, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("cannot read %s: %v", path, err)
			}
			root, err := ParseText(orig)
			if err != nil {
				t.Fatalf("ParseText: %v", err)
			}
			got, err := root.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText: %v", err)
			}
			if bytes.Equal(orig, got) {
				return
			}
			// The file's contents are never printed: it may be personal.
			// Only the position is.
			for i := 0; i < min(len(orig), len(got)); i++ {
				if orig[i] != got[i] {
					t.Fatalf("difference at byte %d of %d (line %d)",
						i, len(orig), 1+bytes.Count(orig[:i], []byte("\n")))
				}
			}
			t.Fatalf("length changed: %d in, %d out", len(orig), len(got))
		})
	}
}

// The GE-Proton manifest is full of `//` comments. Without support for them the
// parser fails there and the tool cannot learn a custom Proton's internal name.
func TestParseTextHandlesComments(t *testing.T) {
	t.Parallel()

	root, err := ParseText(textFixture(t, "compatibilitytool.vdf"))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}

	tools, ok := root.Path("compatibilitytools", "compat_tools")
	if !ok {
		t.Fatal("path compatibilitytools > compat_tools not found")
	}
	if len(tools.Entries) != 1 {
		t.Fatalf("%d tools, want 1", len(tools.Entries))
	}

	// The internal name is the third-level key. The directory name will not do:
	// on the live machine the directory UMU-Proton-10.0-4 declares itself as
	// UMU-Proton-10.0-4-proton. See §5.6 of SPEC.md.
	if name := tools.Entries[0].Key; name != "GE-Proton11-6-x86_64" {
		t.Errorf("internal name %q, want GE-Proton11-6-x86_64", name)
	}

	tool := tools.Entries[0].Map
	if e, ok := tool.Lookup("install_path"); !ok || e.Str != "." {
		t.Errorf("install_path = %v, want \".\"", e)
	}
	if e, ok := tool.Lookup("from_oslist"); !ok || e.Str != "windows" {
		t.Errorf("from_oslist = %v, want \"windows\"", e)
	}
}

// Paths in registry.vdf carry escaped backslashes: SourceModInstallPath appears
// in the file as "steamapps\\sourcemods".
func TestParseTextUnescapesBackslash(t *testing.T) {
	t.Parallel()

	root, err := ParseText(textFixture(t, "registry.vdf"))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}
	steam, ok := root.Path("Registry", "HKCU", "Software", "Valve", "Steam")
	if !ok {
		t.Fatal("path Registry > HKCU > Software > Valve > Steam not found")
	}
	e, ok := steam.Lookup("SourceModInstallPath")
	if !ok {
		t.Fatal("no SourceModInstallPath")
	}
	if want := `/var/home/hcpc/.local/share/Steam/steamapps\sourcemods`; e.Str != want {
		t.Errorf("value %q, want %q", e.Str, want)
	}
}

func TestParseTextSyntax(t *testing.T) {
	t.Parallel()

	ok := map[string]string{
		"unquoted tokens":      "key value",
		"trailing comment":     `"key" "value" // tail`,
		"leading comment":      "// header\n\"key\" \"value\"",
		"conditional suffix":   `"key" "value" [$WIN32]`,
		"empty value":          `"key" ""`,
		"nesting":              `"a" { "b" { "c" "d" } }`,
		"escaped quote":        `"key" "va\"lue"`,
		"newline inside value": "\"key\" \"first\nsecond\"",
	}
	for name, src := range ok {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseText([]byte(src)); err != nil {
				t.Errorf("should parse, got error: %v", err)
			}
		})
	}

	bad := map[string]string{
		"key without value":   `"key"`,
		"unterminated string": `"key" "value`,
		"unclosed map":        `"key" {`,
		"extra brace":         `"key" "value" }`,
		"brace without key":   `{ "a" "b" }`,
	}
	for name, src := range bad {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ParseText([]byte(src)); err == nil {
				t.Error("expected an error, parsed without one")
			}
		})
	}
}

// The scenario from §5.6: append CompatToolMapping to config.vdf without
// touching anything else.
func TestEnsurePathCreatesMissingLevels(t *testing.T) {
	t.Parallel()

	root, err := ParseText([]byte("\"InstallConfigStore\"\n{\n\t\"Software\"\n\t{\n\t}\n}\n"))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}

	mapping, err := root.EnsurePath("InstallConfigStore", "Software", "Valve", "Steam", "CompatToolMapping")
	if err != nil {
		t.Fatalf("EnsurePath: %v", err)
	}

	entry, err := mapping.EnsurePath("3980212092")
	if err != nil {
		t.Fatalf("EnsurePath for the appid: %v", err)
	}
	entry.SetString("name", "proton_11")
	entry.SetString("config", "")
	entry.SetString("priority", "250")

	got, err := root.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText: %v", err)
	}

	want := "\"InstallConfigStore\"\n{\n\t\"Software\"\n\t{\n\t\t\"Valve\"\n\t\t{\n\t\t\t\"Steam\"\n\t\t\t{\n\t\t\t\t\"CompatToolMapping\"\n\t\t\t\t{\n\t\t\t\t\t\"3980212092\"\n\t\t\t\t\t{\n\t\t\t\t\t\t\"name\"\t\t\"proton_11\"\n\t\t\t\t\t\t\"config\"\t\t\"\"\n\t\t\t\t\t\t\"priority\"\t\t\"250\"\n\t\t\t\t\t}\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}\n}\n"
	if string(got) != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestEnsurePathRefusesToOverwriteValue(t *testing.T) {
	t.Parallel()

	root, err := ParseText([]byte(`"Software" "not a map"`))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}
	if _, err := root.EnsurePath("Software", "Valve"); err == nil {
		t.Error("EnsurePath silently overwrote a string value")
	}
}
