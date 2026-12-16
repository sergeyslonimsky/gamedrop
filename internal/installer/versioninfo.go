package installer

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// VersionInfo is what could be pulled out of the installer's resources.
type VersionInfo struct {
	ProductName     string
	FileDescription string
	InternalName    string
	Comments        string
}

// engineNames are values installers use to name their build engine instead of
// the game. Half the packagers honestly put the tool's name there, so such
// values count as absent.
var engineNames = map[string]bool{
	"setup":                   true,
	"installer":               true,
	"inno setup":              true,
	"nullsoft install system": true,
	"7-zip sfx":               true,
	"setup/uninstall":         true,
	"uninstall":               true,
}

// GameName returns the name to put in the "Game name" field.
//
// The order of the fields was checked against a live GOG installer: Torchlight
// II has ProductName "Torchlight II" and FileDescription "Torchlight II Setup",
// so ProductName is the more accurate one.
//
// There is no guessing from the file name: if nothing is found the result is
// empty and the user types the name. An empty field beats
// "Setup Torchlight 2 1 25".
func (v VersionInfo) GameName() string {
	for _, candidate := range []string{v.ProductName, v.FileDescription, v.InternalName} {
		name := strings.TrimSpace(candidate)
		if name == "" || engineNames[strings.ToLower(name)] {
			continue
		}
		return name
	}
	return ""
}

// Kind is the installer type, which decides the install-path argument.
type Kind int

const (
	KindUnknown Kind = iota
	KindInno
	KindNSIS
)

func (k Kind) String() string {
	switch k {
	case KindInno:
		return "InnoSetup"
	case KindNSIS:
		return "NSIS"
	default:
		return "unknown"
	}
}

// Detect works out the installer type from how it describes itself.
//
// InnoSetup states its engine outright in the Comments field, which is more
// dependable than scanning the body for signatures. The type is only used for
// the attempt to pass the path as an argument; failing to detect it is no
// disaster, the user can type the path.
func (v VersionInfo) Detect() Kind {
	haystack := strings.ToLower(v.Comments + " " + v.ProductName + " " + v.FileDescription)
	switch {
	case strings.Contains(haystack, "inno setup"):
		return KindInno
	case strings.Contains(haystack, "nullsoft"):
		return KindNSIS
	default:
		return KindUnknown
	}
}

// ReadVersionInfo pulls VERSIONINFO out of a PE file's resources.
//
// Only the .rsrc section is read, never the whole file: installers can be
// enormous (GOG's Torchlight II is 1.86 GB).
func ReadVersionInfo(path string) (VersionInfo, error) {
	f, err := pe.Open(path)
	if err != nil {
		return VersionInfo{}, fmt.Errorf("installer: %s is not a PE file: %w", path, err)
	}
	defer func() { _ = f.Close() }() // read-only: nothing to lose on close

	var rsrcRVA uint32
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		rsrcRVA = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE].VirtualAddress
	case *pe.OptionalHeader64:
		rsrcRVA = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE].VirtualAddress
	default:
		return VersionInfo{}, fmt.Errorf("installer: %s has no optional header", path)
	}
	if rsrcRVA == 0 {
		return VersionInfo{}, fmt.Errorf("installer: %s has no resource section", path)
	}

	sec := sectionForRVA(f, rsrcRVA)
	if sec == nil {
		return VersionInfo{}, fmt.Errorf("installer: no section holds the resources of %s", path)
	}
	data, err := sec.Data()
	if err != nil {
		return VersionInfo{}, fmt.Errorf("installer: reading the resources of %s: %w", path, err)
	}

	blob, err := findVersionResource(data, sec.VirtualAddress)
	if err != nil {
		return VersionInfo{}, fmt.Errorf("installer: %s: %w", path, err)
	}
	return parseVersionInfo(blob)
}

func sectionForRVA(f *pe.File, rva uint32) *pe.Section {
	for _, s := range f.Sections {
		size := s.VirtualSize
		if s.Size > size {
			size = s.Size
		}
		if rva >= s.VirtualAddress && rva < s.VirtualAddress+size {
			return s
		}
	}
	return nil
}

// findVersionResource walks the resource tree down to the first RT_VERSION
// entry.
//
// The tree has three levels — type, name, language — and only the third holds
// an entry with the data's address.
func findVersionResource(rsrc []byte, base uint32) ([]byte, error) {
	const rtVersion = 16

	typeEntries, err := resourceEntries(rsrc, 0)
	if err != nil {
		return nil, err
	}
	for _, te := range typeEntries {
		if te.id != rtVersion || !te.isDir {
			continue
		}
		nameEntries, err := resourceEntries(rsrc, te.offset)
		if err != nil {
			return nil, err
		}
		for _, ne := range nameEntries {
			if !ne.isDir {
				continue
			}
			langEntries, err := resourceEntries(rsrc, ne.offset)
			if err != nil {
				return nil, err
			}
			for _, le := range langEntries {
				if le.isDir {
					continue
				}
				if int(le.offset)+8 > len(rsrc) {
					return nil, fmt.Errorf("truncated resource entry")
				}
				dataRVA := binary.LittleEndian.Uint32(rsrc[le.offset:])
				size := binary.LittleEndian.Uint32(rsrc[le.offset+4:])
				start := int(dataRVA - base)
				if start < 0 || start+int(size) > len(rsrc) {
					return nil, fmt.Errorf("resource reaches outside its section")
				}
				return rsrc[start : start+int(size)], nil
			}
		}
	}
	return nil, fmt.Errorf("no VERSIONINFO among the resources")
}

type resEntry struct {
	id     uint32
	offset uint32
	isDir  bool
}

func resourceEntries(rsrc []byte, dirOffset uint32) ([]resEntry, error) {
	if int(dirOffset)+16 > len(rsrc) {
		return nil, fmt.Errorf("truncated resource directory")
	}
	named := binary.LittleEndian.Uint16(rsrc[dirOffset+12:])
	ids := binary.LittleEndian.Uint16(rsrc[dirOffset+14:])

	total := int(named) + int(ids)
	out := make([]resEntry, 0, total)
	for i := 0; i < total; i++ {
		off := int(dirOffset) + 16 + 8*i
		if off+8 > len(rsrc) {
			return nil, fmt.Errorf("truncated resource directory entry")
		}
		name := binary.LittleEndian.Uint32(rsrc[off:])
		child := binary.LittleEndian.Uint32(rsrc[off+4:])
		out = append(out, resEntry{
			id:     name &^ 0x80000000,
			offset: child &^ 0x80000000,
			isDir:  child&0x80000000 != 0,
		})
	}
	return out, nil
}

// parseVersionInfo walks a VS_VERSIONINFO block.
//
// The string table is not necessarily "040904b0": the GOG installer's is
// "000004b0", language neutral. So every table is walked instead of looking up
// a known key.
func parseVersionInfo(blob []byte) (VersionInfo, error) {
	root, err := readNode(blob, 0)
	if err != nil {
		return VersionInfo{}, err
	}

	var out VersionInfo
	pos := align4(root.valueOffset + int(root.valueLen))
	for pos < root.length && pos < len(blob) {
		child, err := readNode(blob, pos)
		if err != nil {
			break
		}
		if child.key == "StringFileInfo" {
			collectStrings(blob, child, &out)
		}
		next := align4(pos + child.length)
		if next <= pos {
			break
		}
		pos = next
	}
	return out, nil
}

func collectStrings(blob []byte, sfi node, out *VersionInfo) {
	pos := sfi.valueOffset
	end := sfi.offset + sfi.length
	for pos < end && pos < len(blob) {
		table, err := readNode(blob, pos)
		if err != nil {
			return
		}
		sp := table.valueOffset
		tableEnd := table.offset + table.length
		for sp < tableEnd && sp < len(blob) {
			entry, err := readNode(blob, sp)
			if err != nil {
				break
			}
			// For strings valueLen counts UTF-16 code units, not bytes.
			vEnd := entry.valueOffset + int(entry.valueLen)*2
			if vEnd > len(blob) {
				vEnd = len(blob)
			}
			value := strings.TrimRight(decodeUTF16(blob[entry.valueOffset:vEnd]), "\x00")

			// GOG pads values with spaces to a fixed width: ProductName arrives
			// as "Torchlight II                    ". Without TrimSpace that
			// tail would end up in AppName, and from there in the crc32 that
			// produces the appid.
			value = strings.TrimSpace(value)

			switch entry.key {
			case "ProductName":
				out.ProductName = value
			case "FileDescription":
				out.FileDescription = value
			case "InternalName":
				out.InternalName = value
			case "Comments":
				out.Comments = value
			}

			next := align4(sp + entry.length)
			if next <= sp {
				break
			}
			sp = next
		}
		next := align4(pos + table.length)
		if next <= pos {
			return
		}
		pos = next
	}
}

type node struct {
	offset      int
	length      int
	valueLen    uint16
	key         string
	valueOffset int
}

func readNode(blob []byte, off int) (node, error) {
	if off+6 > len(blob) {
		return node{}, fmt.Errorf("truncated VERSIONINFO node")
	}
	length := int(binary.LittleEndian.Uint16(blob[off:]))
	valueLen := binary.LittleEndian.Uint16(blob[off+2:])

	keyStart := off + 6
	keyEnd := keyStart
	for keyEnd+1 < len(blob) && (blob[keyEnd] != 0 || blob[keyEnd+1] != 0) {
		keyEnd += 2
	}
	if keyEnd+1 >= len(blob) {
		return node{}, fmt.Errorf("unterminated VERSIONINFO key")
	}
	if length <= 0 {
		return node{}, fmt.Errorf("VERSIONINFO node of zero length")
	}

	return node{
		offset:      off,
		length:      length,
		valueLen:    valueLen,
		key:         decodeUTF16(blob[keyStart:keyEnd]),
		valueOffset: align4(keyEnd + 2),
	}, nil
}

func align4(n int) int { return (n + 3) &^ 3 }

func decodeUTF16(b []byte) string {
	if len(b)%2 != 0 {
		b = b[:len(b)-1]
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, binary.LittleEndian.Uint16(b[i:]))
	}
	return string(utf16.Decode(u))
}
