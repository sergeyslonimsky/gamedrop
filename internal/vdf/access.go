package vdf

import "iter"

// Value is what an entry can hold: a string, a 32-bit integer (binary VDF
// only) or a nested map.
type Value interface {
	string | int32 | *Map
}

// Get returns the value under key when it is there and of type T.
//
// The type is part of the answer. Reading e.Str off whatever Lookup found
// turns a number or a map into a silent "" — an appid stored as a string
// where Steam writes an int, a field some other tool wrote its own way — and
// that "" then passes for a real, empty value. Here a mismatch is a miss.
//
//	name, _ := entry.Get[string]("AppName")
//	id, ok := entry.Get[int32]("appid")
func (m *Map) Get[T Value](key string) (T, bool) {
	var zero T
	e, ok := m.Lookup(key)
	if !ok {
		return zero, false
	}
	var v any
	switch any(zero).(type) {
	case string:
		if e.Kind != KindString {
			return zero, false
		}
		v = e.Str
	case int32:
		if e.Kind != KindInt32 {
			return zero, false
		}
		v = e.Int
	case *Map:
		if e.Kind != KindMap || e.Map == nil {
			return zero, false
		}
		v = e.Map
	}
	return v.(T), true
}

// Maps yields the entries that hold a map, with their keys, in file order —
// the shape of every list in Steam's files: shortcuts, library folders, users,
// compat tool mappings. Entries of other kinds are skipped.
//
// The map must not be changed while it is being walked.
func (m *Map) Maps() iter.Seq2[string, *Map] {
	return func(yield func(string, *Map) bool) {
		if m == nil {
			return
		}
		for _, e := range m.Entries {
			if e.Kind != KindMap || e.Map == nil {
				continue
			}
			if !yield(e.Key, e.Map) {
				return
			}
		}
	}
}
