package vdf

import (
	"slices"
	"testing"
)

func sample() *Map {
	child := &Map{Entries: []Entry{{Key: "name", Kind: KindString, Str: "proton_11"}}}
	return &Map{Entries: []Entry{
		{Key: "AppName", Kind: KindString, Str: "Torchlight II"},
		{Key: "appid", Kind: KindInt32, Int: -1234},
		{Key: "0", Kind: KindMap, Map: child},
		{Key: "broken", Kind: KindMap}, // a map kind with no map behind it
		{Key: "1", Kind: KindMap, Map: &Map{}},
	}}
}

func TestGet(t *testing.T) {
	t.Parallel()

	m := sample()

	if v, ok := m.Get[string]("appname"); !ok || v != "Torchlight II" {
		t.Errorf("Get[string](appname) = %q, %v; keys match case-insensitively", v, ok)
	}
	if v, ok := m.Get[int32]("appid"); !ok || v != -1234 {
		t.Errorf("Get[int32](appid) = %d, %v", v, ok)
	}
	if v, ok := m.Get[*Map]("0"); !ok || v == nil || len(v.Entries) != 1 {
		t.Errorf("Get[*Map](0) = %v, %v", v, ok)
	}

	// A value of another type is a miss, not a zero value passed off as real.
	misses := []struct {
		name string
		ok   bool
	}{
		{"int read as string", func() bool { _, ok := m.Get[string]("appid"); return ok }()},
		{"string read as int", func() bool { _, ok := m.Get[int32]("AppName"); return ok }()},
		{"map read as string", func() bool { _, ok := m.Get[string]("0"); return ok }()},
		{"map kind without a map", func() bool { _, ok := m.Get[*Map]("broken"); return ok }()},
		{"missing key", func() bool { _, ok := m.Get[string]("nope"); return ok }()},
		{"nil map", func() bool { _, ok := (*Map)(nil).Get[string]("x"); return ok }()},
	}
	for _, tt := range misses {
		if tt.ok {
			t.Errorf("%s: reported as found", tt.name)
		}
	}
}

func TestMaps(t *testing.T) {
	t.Parallel()

	var keys []string
	for k := range sample().Maps() {
		keys = append(keys, k)
	}
	if want := []string{"0", "1"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v: only real maps, in order", keys, want)
	}

	// Stopping early stops the walk.
	n := 0
	for range sample().Maps() {
		n++
		break
	}
	if n != 1 {
		t.Errorf("walked %d entries after break", n)
	}

	for range (*Map)(nil).Maps() {
		t.Error("a nil map yielded an entry")
	}
}
