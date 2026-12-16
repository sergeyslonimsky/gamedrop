package vdf

import (
	"bytes"
	"os"
	"testing"
)

// shortcutsFixture is a real shortcuts.vdf taken from a working machine
// (Bazzite, four non-Steam shortcuts). The round trip is checked against it
// alone: a fixture produced by our own writer would only prove the writer
// agrees with the reader, not that either agrees with Steam.
const shortcutsFixture = "testdata/shortcuts.vdf"

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(shortcutsFixture)
	if err != nil {
		t.Fatalf("cannot read the fixture: %v", err)
	}
	return data
}

// TestRoundTripIsByteIdentical checks that reading and writing back a file
// changes no byte: anything gamedrop does not touch must stay as Steam wrote it.
func TestRoundTripIsByteIdentical(t *testing.T) {
	t.Parallel()

	orig := readFixture(t)

	root, err := ReadBinary(orig)
	if err != nil {
		t.Fatalf("ReadBinary: %v", err)
	}

	got, err := root.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}

	if !bytes.Equal(orig, got) {
		t.Errorf("round trip is not byte identical: %d bytes in, %d out", len(orig), len(got))
		for i := 0; i < min(len(orig), len(got)); i++ {
			if orig[i] != got[i] {
				t.Fatalf("first difference at byte %d: 0x%02x became 0x%02x\nwas:  % x\nis:   % x",
					i, orig[i], got[i],
					orig[max(0, i-8):min(len(orig), i+8)],
					got[max(0, i-8):min(len(got), i+8)])
			}
		}
	}
}

func TestReadBinaryStructure(t *testing.T) {
	t.Parallel()

	root, err := ReadBinary(readFixture(t))
	if err != nil {
		t.Fatalf("ReadBinary: %v", err)
	}

	// The root map is implicit: the top level holds exactly one entry,
	// "shortcuts".
	if len(root.Entries) != 1 {
		t.Fatalf("%d entries at the top level, want 1", len(root.Entries))
	}
	shortcuts, ok := root.Lookup("shortcuts")
	if !ok || shortcuts.Kind != KindMap {
		t.Fatal("no map entry named shortcuts at the top level")
	}

	if n := len(shortcuts.Map.Entries); n != 4 {
		t.Fatalf("%d shortcuts, the fixture has 4", n)
	}

	first := shortcuts.Map.Entries[0]
	if first.Key != "0" {
		t.Errorf("first shortcut is keyed %q, want \"0\"", first.Key)
	}

	appid, ok := first.Map.Lookup("appid")
	if !ok || appid.Kind != KindInt32 {
		t.Fatal("shortcut has no int32 appid field")
	}
	// The unsigned form names the compatdata directory and keys
	// CompatToolMapping. Verified on the live machine.
	if got := uint32(appid.Int); got != 2157762690 {
		t.Errorf("appid as uint32 = %d, want 2157762690", got)
	}
	if uint32(appid.Int)&0x80000000 == 0 {
		t.Error("appid has no high bit set")
	}

	// Exe is quoted; StartDir is not, but ends with a slash. That is exactly
	// how Steam writes them.
	exe, _ := first.Map.Lookup("Exe")
	if !bytes.HasPrefix([]byte(exe.Str), []byte(`"`)) || !bytes.HasSuffix([]byte(exe.Str), []byte(`"`)) {
		t.Errorf("Exe should be quoted, got %q", exe.Str)
	}
	startDir, _ := first.Map.Lookup("StartDir")
	if bytes.HasPrefix([]byte(startDir.Str), []byte(`"`)) {
		t.Errorf("StartDir should not be quoted, got %q", startDir.Str)
	}
	if !bytes.HasSuffix([]byte(startDir.Str), []byte("/")) {
		t.Errorf("StartDir should end with a slash, got %q", startDir.Str)
	}

	// Fields missing from most descriptions of the format. Without them the
	// round trip does not close.
	for _, key := range []string{"FlatpakAppID", "sortas"} {
		if _, ok := first.Map.Lookup(key); !ok {
			t.Errorf("entry has no %s field", key)
		}
	}

	tags, ok := first.Map.Lookup("tags")
	if !ok || tags.Kind != KindMap {
		t.Error("entry has no tags map")
	} else if len(tags.Map.Entries) != 0 {
		t.Errorf("tags is not empty: %d entries", len(tags.Map.Entries))
	}
}

func TestLookupIsCaseInsensitive(t *testing.T) {
	t.Parallel()

	root, err := ReadBinary(readFixture(t))
	if err != nil {
		t.Fatalf("ReadBinary: %v", err)
	}
	shortcuts, _ := root.Lookup("SHORTCUTS")
	if shortcuts == nil {
		t.Fatal("Lookup missed shortcuts in a different case")
	}
	first := shortcuts.Map.Entries[0].Map
	if _, ok := first.Lookup("appname"); !ok {
		t.Error("Lookup missed AppName in lower case")
	}
}

func TestSetPreservesFieldOrder(t *testing.T) {
	t.Parallel()

	root, err := ReadBinary(readFixture(t))
	if err != nil {
		t.Fatalf("ReadBinary: %v", err)
	}
	shortcuts, _ := root.Lookup("shortcuts")
	first := shortcuts.Map.Entries[0].Map

	before := make([]string, len(first.Entries))
	for i, e := range first.Entries {
		before[i] = e.Key
	}

	first.SetString("Exe", `"/var/home/hcpc/Games/other/Other.exe"`)
	first.SetInt32("IsHidden", 1)

	if len(first.Entries) != len(before) {
		t.Fatalf("%d entries after Set, was %d", len(first.Entries), len(before))
	}
	for i, e := range first.Entries {
		if e.Key != before[i] {
			t.Fatalf("field order shifted at %d: %q became %q", i, before[i], e.Key)
		}
	}

	if e, _ := first.Lookup("Exe"); e.Str != `"/var/home/hcpc/Games/other/Other.exe"` {
		t.Errorf("Exe was not updated: %q", e.Str)
	}
	if e, _ := first.Lookup("IsHidden"); e.Int != 1 {
		t.Errorf("IsHidden was not updated: %d", e.Int)
	}
}

func TestReadBinaryRejectsGarbage(t *testing.T) {
	t.Parallel()

	tests := map[string][]byte{
		"empty input":         {},
		"unclosed map":        {0x00, 'a', 0x00},
		"unterminated string": {0x01, 'a', 0x00, 'b'},
		"truncated int32":     {0x02, 'a', 0x00, 0x01, 0x02},
		"unknown type":        {0x07, 'a', 0x00, 0x08},
		"trailing bytes":      {0x08, 0xff},
	}

	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := ReadBinary(data); err == nil {
				t.Error("expected an error, parsed without one")
			}
		})
	}
}
