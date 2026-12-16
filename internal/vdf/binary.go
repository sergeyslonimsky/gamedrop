// Package vdf reads and writes both flavours of Valve Data Format: the binary
// one (shortcuts.vdf) and the text one (config.vdf, libraryfolders.vdf,
// appmanifest_*.acf, compatibilitytool.vdf, registry.vdf, loginusers.vdf).
package vdf

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// Kind is the type of an entry in the binary format.
type Kind byte

const (
	KindMap    Kind = 0x00
	KindString Kind = 0x01
	KindInt32  Kind = 0x02

	kindEnd Kind = 0x08
)

// Entry is one key/value pair. Exactly one of Str, Int and Map is meaningful,
// depending on Kind.
type Entry struct {
	Key  string
	Kind Kind
	Str  string
	Int  int32
	Map  *Map
}

// Map is an ordered set of entries. The order is kept explicitly: Steam writes
// fields in a particular sequence and a round trip has to preserve it.
type Map struct {
	Entries []Entry
}

// Lookup returns the entry for a key. The comparison ignores case: Steam mixes
// conventions freely (AppName, appid, icon) and third-party tools more so.
func (m *Map) Lookup(key string) (*Entry, bool) {
	if m == nil {
		return nil, false
	}
	for i := range m.Entries {
		if equalFold(m.Entries[i].Key, key) {
			return &m.Entries[i], true
		}
	}
	return nil, false
}

// SetString sets a string value, keeping an existing entry in its place.
// A new entry is appended at the end.
func (m *Map) SetString(key, val string) {
	if e, ok := m.Lookup(key); ok {
		e.Kind, e.Str, e.Int, e.Map = KindString, val, 0, nil
		return
	}
	m.Entries = append(m.Entries, Entry{Key: key, Kind: KindString, Str: val})
}

// SetInt32 sets an integer value, keeping an existing entry in its place.
func (m *Map) SetInt32(key string, val int32) {
	if e, ok := m.Lookup(key); ok {
		e.Kind, e.Str, e.Int, e.Map = KindInt32, "", val, nil
		return
	}
	m.Entries = append(m.Entries, Entry{Key: key, Kind: KindInt32, Int: val})
}

// ReadBinary parses the binary format.
//
// The root map is implicit: the data starts with the first entry and ends with
// one extra 0x08 byte closing that invisible root. The returned Map is
// therefore a container of the top-level entries, not the root itself.
func ReadBinary(data []byte) (*Map, error) {
	d := &decoder{buf: data}
	root, err := d.readMap()
	if err != nil {
		return nil, err
	}
	if d.pos != len(data) {
		return nil, fmt.Errorf("vdf: %d trailing bytes after the root map (at %d of %d)",
			len(data)-d.pos, d.pos, len(data))
	}
	return root, nil
}

type decoder struct {
	buf []byte
	pos int
}

func (d *decoder) readMap() (*Map, error) {
	m := &Map{}
	for {
		if d.pos >= len(d.buf) {
			return nil, fmt.Errorf("vdf: input ended with a map still open (at %d)", d.pos)
		}
		kind := Kind(d.buf[d.pos])
		d.pos++
		if kind == kindEnd {
			return m, nil
		}

		key, err := d.readString()
		if err != nil {
			return nil, err
		}

		switch kind {
		case KindMap:
			child, err := d.readMap()
			if err != nil {
				return nil, err
			}
			m.Entries = append(m.Entries, Entry{Key: key, Kind: KindMap, Map: child})
		case KindString:
			val, err := d.readString()
			if err != nil {
				return nil, err
			}
			m.Entries = append(m.Entries, Entry{Key: key, Kind: KindString, Str: val})
		case KindInt32:
			if d.pos+4 > len(d.buf) {
				return nil, fmt.Errorf("vdf: truncated int32 for key %q", key)
			}
			val := int32(binary.LittleEndian.Uint32(d.buf[d.pos:]))
			d.pos += 4
			m.Entries = append(m.Entries, Entry{Key: key, Kind: KindInt32, Int: val})
		default:
			return nil, fmt.Errorf("vdf: unknown type 0x%02x for key %q (at %d)",
				byte(kind), key, d.pos-1)
		}
	}
}

func (d *decoder) readString() (string, error) {
	i := bytes.IndexByte(d.buf[d.pos:], 0)
	if i < 0 {
		return "", fmt.Errorf("vdf: unterminated string (at %d)", d.pos)
	}
	s := string(d.buf[d.pos : d.pos+i])
	d.pos += i + 1
	return s, nil
}

// MarshalBinary serialises the entries back to the binary format, including the
// trailing byte of the implicit root map.
func (m *Map) MarshalBinary() ([]byte, error) {
	var buf bytes.Buffer
	if err := m.writeInto(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (m *Map) writeInto(buf *bytes.Buffer) error {
	for _, e := range m.Entries {
		buf.WriteByte(byte(e.Kind))
		if err := writeString(buf, e.Key); err != nil {
			return err
		}
		switch e.Kind {
		case KindMap:
			if e.Map == nil {
				return fmt.Errorf("vdf: key %q is a map but its value is nil", e.Key)
			}
			if err := e.Map.writeInto(buf); err != nil {
				return err
			}
		case KindString:
			if err := writeString(buf, e.Str); err != nil {
				return err
			}
		case KindInt32:
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], uint32(e.Int))
			buf.Write(b[:])
		default:
			return fmt.Errorf("vdf: unknown type 0x%02x for key %q", byte(e.Kind), e.Key)
		}
	}
	buf.WriteByte(byte(kindEnd))
	return nil
}

func writeString(buf *bytes.Buffer, s string) error {
	if bytes.IndexByte([]byte(s), 0) >= 0 {
		return fmt.Errorf("vdf: NUL byte inside string %q", s)
	}
	buf.WriteString(s)
	buf.WriteByte(0)
	return nil
}

// equalFold compares ASCII strings case-insensitively. strings.EqualFold does
// the same with full Unicode rules, which VDF keys never need.
func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
