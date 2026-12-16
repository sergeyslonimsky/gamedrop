package vdf

import (
	"bytes"
	"fmt"
	"strings"
)

// ParseText parses the text format: config.vdf, libraryfolders.vdf,
// appmanifest_*.acf, compatibilitytool.vdf, registry.vdf, loginusers.vdf.
//
// Text values are always strings, so the returned tree contains only
// KindString and KindMap.
//
// Handles `//` comments (the Proton manifests are full of them), unquoted
// tokens, and the conditional suffixes such as `[$WIN32]` that Steam sometimes
// appends after a value — those are ignored.
func ParseText(data []byte) (*Map, error) {
	p := &textParser{lex: lexer{buf: data, line: 1}}
	root, err := p.parseEntries(0)
	if err != nil {
		return nil, err
	}
	tok, err := p.lex.next()
	if err != nil {
		return nil, err
	}
	if tok.kind != tokEOF {
		return nil, fmt.Errorf("vdf: trailing token %q after the root map (line %d)", tok.text, tok.line)
	}
	return root, nil
}

type textParser struct {
	lex lexer
}

func (p *textParser) parseEntries(depth int) (*Map, error) {
	const maxDepth = 64 // guards against a file that would blow the stack
	if depth > maxDepth {
		return nil, fmt.Errorf("vdf: nesting deeper than %d levels", maxDepth)
	}

	m := &Map{}
	for {
		tok, err := p.lex.next()
		if err != nil {
			return nil, err
		}
		switch tok.kind {
		case tokEOF:
			if depth > 0 {
				return nil, fmt.Errorf("vdf: input ended with a map still open (line %d)", tok.line)
			}
			return m, nil
		case tokClose:
			if depth == 0 {
				return nil, fmt.Errorf("vdf: unbalanced closing brace (line %d)", tok.line)
			}
			return m, nil
		case tokOpen:
			return nil, fmt.Errorf("vdf: opening brace without a key (line %d)", tok.line)
		}

		key := tok.text

		val, err := p.lex.next()
		if err != nil {
			return nil, err
		}
		switch val.kind {
		case tokOpen:
			child, err := p.parseEntries(depth + 1)
			if err != nil {
				return nil, err
			}
			m.Entries = append(m.Entries, Entry{Key: key, Kind: KindMap, Map: child})
		case tokString:
			m.Entries = append(m.Entries, Entry{Key: key, Kind: KindString, Str: val.text})
		default:
			return nil, fmt.Errorf("vdf: key %q has no value (line %d)", key, val.line)
		}
	}
}

type tokKind int

const (
	tokEOF tokKind = iota
	tokString
	tokOpen
	tokClose
)

type token struct {
	kind tokKind
	text string
	line int
}

type lexer struct {
	buf  []byte
	pos  int
	line int
}

func (l *lexer) next() (token, error) {
	for {
		l.skipSpace()
		if l.pos >= len(l.buf) {
			return token{kind: tokEOF, line: l.line}, nil
		}

		switch l.buf[l.pos] {
		case '{':
			l.pos++
			return token{kind: tokOpen, text: "{", line: l.line}, nil
		case '}':
			l.pos++
			return token{kind: tokClose, text: "}", line: l.line}, nil
		case '"':
			return l.quoted()
		case '[':
			// A conditional suffix like [$WIN32]. Steam appends these after a
			// value; we need them neither for reading nor for writing.
			l.skipConditional()
			continue
		default:
			return l.bare()
		}
	}
}

// skipSpace skips whitespace and `//` comments to end of line.
func (l *lexer) skipSpace() {
	for l.pos < len(l.buf) {
		c := l.buf[l.pos]
		switch {
		case c == '\n':
			l.line++
			l.pos++
		case c == ' ' || c == '\t' || c == '\r':
			l.pos++
		case c == '/' && l.pos+1 < len(l.buf) && l.buf[l.pos+1] == '/':
			for l.pos < len(l.buf) && l.buf[l.pos] != '\n' {
				l.pos++
			}
		default:
			return
		}
	}
}

func (l *lexer) skipConditional() {
	for l.pos < len(l.buf) && l.buf[l.pos] != ']' {
		if l.buf[l.pos] == '\n' {
			l.line++
		}
		l.pos++
	}
	if l.pos < len(l.buf) {
		l.pos++ // the ']' itself
	}
}

func (l *lexer) quoted() (token, error) {
	startLine := l.line
	l.pos++ // opening quote

	var sb strings.Builder
	for l.pos < len(l.buf) {
		c := l.buf[l.pos]
		switch c {
		case '"':
			l.pos++
			return token{kind: tokString, text: sb.String(), line: startLine}, nil
		case '\\':
			if l.pos+1 >= len(l.buf) {
				return token{}, fmt.Errorf("vdf: input ends inside an escape (line %d)", startLine)
			}
			l.pos++
			switch l.buf[l.pos] {
			case '\\':
				sb.WriteByte('\\')
			case '"':
				sb.WriteByte('"')
			default:
				// Steam emits no other escapes — verified on a live config.vdf,
				// which contains only \" and \\ — so a backslash before
				// anything else is literal.
				sb.WriteByte('\\')
				sb.WriteByte(l.buf[l.pos])
			}
			l.pos++
		case '\n':
			// A newline inside quotes is a legitimate value rather than an
			// error: config.vdf stores SDL_GamepadBind that way, one value
			// spanning several lines.
			sb.WriteByte('\n')
			l.line++
			l.pos++
		default:
			sb.WriteByte(c)
			l.pos++
		}
	}
	return token{}, fmt.Errorf("vdf: unterminated quoted string (line %d)", startLine)
}

// bare reads an unquoted token. Steam allows them when there is no whitespace
// inside.
func (l *lexer) bare() (token, error) {
	start := l.pos
	for l.pos < len(l.buf) {
		c := l.buf[l.pos]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '"' || c == '{' || c == '}' {
			break
		}
		if c == '/' && l.pos+1 < len(l.buf) && l.buf[l.pos+1] == '/' {
			break
		}
		l.pos++
	}
	if start == l.pos {
		return token{}, fmt.Errorf("vdf: empty token (line %d)", l.line)
	}
	return token{kind: tokString, text: string(l.buf[start:l.pos]), line: l.line}, nil
}

// MarshalText serialises the tree the way Steam writes it: one tab per nesting
// level, the opening brace on its own line, two tabs between key and value,
// `\n` line endings.
//
// Comments are lost, because parsing drops them. In practice that is fine: the
// only text file this tool writes is config.vdf, and comments only appear in
// compatibilitytool.vdf, which is read-only to us.
func (m *Map) MarshalText() ([]byte, error) {
	var buf bytes.Buffer
	if err := m.writeTextInto(&buf, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (m *Map) writeTextInto(buf *bytes.Buffer, depth int) error {
	indent := strings.Repeat("\t", depth)
	for _, e := range m.Entries {
		switch e.Kind {
		case KindMap:
			if e.Map == nil {
				return fmt.Errorf("vdf: key %q is a map but its value is nil", e.Key)
			}
			fmt.Fprintf(buf, "%s%s\n%s{\n", indent, quoteText(e.Key), indent)
			if err := e.Map.writeTextInto(buf, depth+1); err != nil {
				return err
			}
			fmt.Fprintf(buf, "%s}\n", indent)
		case KindString:
			fmt.Fprintf(buf, "%s%s\t\t%s\n", indent, quoteText(e.Key), quoteText(e.Str))
		case KindInt32:
			// The text format has no numbers; they are written as strings.
			// Only meaningful for trees assembled by hand.
			fmt.Fprintf(buf, "%s%s\t\t\"%d\"\n", indent, quoteText(e.Key), e.Int)
		default:
			return fmt.Errorf("vdf: unknown type 0x%02x for key %q", byte(e.Kind), e.Key)
		}
	}
	return nil
}

// quoteText escapes exactly what Steam escapes: backslash and double quote.
// Newlines, tabs and carriage returns are written raw — a live 33 KB config.vdf
// contains 196 `\"` sequences and 11 `\\`, and not a single `\n`, `\t` or `\r`.
// Escaping them would break the round trip on multi-line values such as
// SDL_GamepadBind.
func quoteText(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 2)
	sb.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// Path walks down a chain of keys and returns the map it finds. Used for
// navigation such as
// InstallConfigStore > Software > Valve > Steam > CompatToolMapping.
func (m *Map) Path(keys ...string) (*Map, bool) {
	cur := m
	for _, k := range keys {
		e, ok := cur.Lookup(k)
		if !ok || e.Kind != KindMap || e.Map == nil {
			return nil, false
		}
		cur = e.Map
	}
	return cur, true
}

// EnsurePath does the same as Path but creates the missing levels.
//
// It fails if a string value blocks the way: quietly overwriting somebody's
// data in config.vdf is not an option.
func (m *Map) EnsurePath(keys ...string) (*Map, error) {
	cur := m
	for i, k := range keys {
		e, ok := cur.Lookup(k)
		if !ok {
			child := &Map{}
			cur.Entries = append(cur.Entries, Entry{Key: k, Kind: KindMap, Map: child})
			cur = child
			continue
		}
		if e.Kind != KindMap || e.Map == nil {
			return nil, fmt.Errorf("vdf: %s is not a map but the value %q",
				strings.Join(keys[:i+1], " > "), e.Str)
		}
		cur = e.Map
	}
	return cur, nil
}
