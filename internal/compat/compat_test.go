package compat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sergeyslonimsky/gamedrop/internal/atomicfile"
	"github.com/sergeyslonimsky/gamedrop/internal/vdf"
)

// A slice of config.vdf exactly as Steam writes it: lower-case field names,
// priority as a string, the key being the unsigned appid. Taken off a working
// machine.
const realConfig = `"InstallConfigStore"
{
	"Software"
	{
		"Valve"
		{
			"Steam"
			{
				"CompatToolMapping"
				{
					"2157762690"
					{
						"name"		"proton_9"
						"config"		""
						"priority"		"250"
					}
					"221680"
					{
						"name"		"proton_9"
						"config"		""
						"priority"		"250"
					}
					"3350810034"
					{
						"name"		"proton_11"
						"config"		""
						"priority"		"250"
					}
				}
				"depots"
				{
					"OverridesPerDepot"		"1"
				}
			}
		}
	}
}
`

func parse(t *testing.T, src string) *vdf.Map {
	t.Helper()
	root, err := vdf.ParseText([]byte(src))
	if err != nil {
		t.Fatalf("ParseText: %v", err)
	}
	return root
}

func TestSetCreatesEntry(t *testing.T) {
	t.Parallel()

	root := parse(t, realConfig)
	if err := Set(root, 3980212092, Mapping{Name: "proton_11"}); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, ok := Get(root, 3980212092)
	if !ok {
		t.Fatal("entry not found after Set")
	}
	want := Mapping{Name: "proton_11", Config: "", Priority: DefaultPriority}
	if got != want {
		t.Errorf("entry %+v, want %+v", got, want)
	}

	// The fields must be lower case; capitalised, Steam does not see the entry.
	out, err := root.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText: %v", err)
	}
	text := string(out)
	for _, want := range []string{
		"\"3980212092\"",
		"\"name\"\t\t\"proton_11\"",
		"\"config\"\t\t\"\"",
		"\"priority\"\t\t\"250\"",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output is missing %q", want)
		}
	}
	for _, bad := range []string{`"Name"`, `"Config"`, `"Priority"`} {
		if strings.Contains(text, bad) {
			t.Errorf("output has a capitalised field: %s", bad)
		}
	}
}

// The neighbouring branches of config.vdf are off limits: they hold the
// client's settings.
func TestSetLeavesRestOfFileIntact(t *testing.T) {
	t.Parallel()

	root := parse(t, realConfig)
	if err := Set(root, 3980212092, Mapping{Name: "proton_11"}); err != nil {
		t.Fatalf("Set: %v", err)
	}

	out, _ := root.MarshalText()
	if !strings.Contains(string(out), "\"OverridesPerDepot\"\t\t\"1\"") {
		t.Error("the neighbouring depots branch was lost")
	}
	for _, appID := range []uint32{2157762690, 221680, 3350810034} {
		if _, ok := Get(root, appID); !ok {
			t.Errorf("lost the assignment for %d", appID)
		}
	}
}

// Idempotence: a second Set updates the entry rather than adding another.
func TestSetUpdatesInPlace(t *testing.T) {
	t.Parallel()

	root := parse(t, realConfig)
	mapping, _ := root.Path(mappingPath...)
	before := len(mapping.Entries)

	if err := Set(root, 2157762690, Mapping{Name: "proton_11", Priority: "300"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if got := len(mapping.Entries); got != before {
		t.Errorf("%d entries now, was %d — a duplicate appeared", got, before)
	}
	got, _ := Get(root, 2157762690)
	if got.Name != "proton_11" || got.Priority != "300" {
		t.Errorf("entry was not updated: %+v", got)
	}
}

// The CompatToolMapping branch may not exist at all — on a machine with no
// non-Steam games and no manual Proton assignments.
func TestSetCreatesMissingBranch(t *testing.T) {
	t.Parallel()

	root := parse(t, "\"InstallConfigStore\"\n{\n}\n")
	if err := Set(root, 42|0x80000000, Mapping{Name: "proton_experimental"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if _, ok := root.Path(mappingPath...); !ok {
		t.Fatal("the CompatToolMapping branch was not created")
	}
	if m, ok := Get(root, 42|0x80000000); !ok || m.Name != "proton_experimental" {
		t.Errorf("entry %+v (ok=%v)", m, ok)
	}
}

func TestSetRejectsEmptyToolName(t *testing.T) {
	t.Parallel()

	root := parse(t, realConfig)
	if err := Set(root, 1, Mapping{}); err == nil {
		t.Error("an empty tool name was accepted: Steam will silently ignore such an entry")
	}
}

func TestRemove(t *testing.T) {
	t.Parallel()

	root := parse(t, realConfig)
	if !Remove(root, 2157762690) {
		t.Fatal("Remove did not find an existing entry")
	}
	if _, ok := Get(root, 2157762690); ok {
		t.Error("the entry survived Remove")
	}
	if Remove(root, 0xDEADBEEF) {
		t.Error("Remove claimed to delete an entry that does not exist")
	}
	// The neighbours are untouched.
	if _, ok := Get(root, 221680); !ok {
		t.Error("Remove took out somebody else's entry")
	}
}

func TestToolNames(t *testing.T) {
	t.Parallel()

	got := ToolNames(parse(t, realConfig))
	for _, want := range []string{"proton_9", "proton_11"} {
		if !got[want] {
			t.Errorf("%q missing from the set (got %v)", want, got)
		}
	}
	if len(got) != 2 {
		t.Errorf("%d names, want 2 distinct: %v", len(got), got)
	}

	// A tree without the branch yields an empty map rather than a panic.
	if n := len(ToolNames(parse(t, `"InstallConfigStore" { }`))); n != 0 {
		t.Errorf("a tree without CompatToolMapping produced %d names", n)
	}
}

func TestLoadSaveRoundTrip(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.vdf")
	if err := os.WriteFile(path, []byte(realConfig), 0o644); err != nil {
		t.Fatal(err)
	}

	root, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Saving without changes must not move the file.
	backup, err := Save(path, root, atomicfile.Backups{Dir: t.TempDir(), Keep: 1})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if backup == "" {
		t.Error("no backup was made")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != realConfig {
		t.Errorf("the file changed with no changes in the tree:\n%q", string(got))
	}

	// With a change it moves predictably and reads back.
	if err := Set(root, 3980212092, Mapping{Name: "proton_11"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(path, root, atomicfile.Backups{Dir: t.TempDir(), Keep: 1}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reading back: %v", err)
	}
	if m, ok := Get(reloaded, 3980212092); !ok || m.Name != "proton_11" {
		t.Errorf("after the rewrite the entry is %+v (ok=%v)", m, ok)
	}
}

func TestLoadMissingFileIsError(t *testing.T) {
	t.Parallel()

	// Unlike shortcuts.vdf, a missing config.vdf means we picked the wrong
	// Steam root, not that the user is missing something.
	if _, err := Load(filepath.Join(t.TempDir(), "config.vdf")); err == nil {
		t.Error("a missing config.vdf was treated as normal")
	}
}
