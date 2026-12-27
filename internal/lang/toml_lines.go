package lang

import (
	"strings"
)

// TOMLEntry is one element of a TOML array value as the document writes it: its 1-based line, and its text when it is a
// string (Raw: the characters between its quotes, escapes not decoded).
type TOMLEntry struct {
	Line     uint32
	IsString bool
	Raw      string
	Escaped  bool // the raw text holds a backslash escape (a basic string): it is not the decoded value
}

// TOMLLines are where a TOML document writes its values, by the value's dotted key path as the decoder names it
// ("project.dependencies", "profile.default.solc").
type TOMLLines struct {
	Keys map[string]uint32 // the line of each key's value; of a table, its header's (a key below an array of tables: the first's)
	// Arrays are the elements of every array value, an array of tables' headers included.
	Arrays map[string][]TOMLEntry
}

// ReadTOMLLines reads where the values of TOML document raw are written. The document has already decoded
// (toml.Decode); a construct this reading does not follow ends it, and the paths read so far are kept: a value that is
// not among them has no line (0), never another's.
func ReadTOMLLines(raw []byte) *TOMLLines {
	s := &tomlScan{b: raw, line: 1, out: &TOMLLines{Keys: map[string]uint32{}, Arrays: map[string][]TOMLEntry{}}}
	s.document()
	return s.out
}

// tomlScan reads a TOML document's tables, keys and array values (ReadTOMLLines).
type tomlScan struct {
	b    []byte
	i    int
	line uint32
	out  *TOMLLines
	bad  bool // a construct the reading does not follow: it stops
}

// at records that the value of key path is written on line.
func (s *tomlScan) at(path string, line uint32) {
	if _, ok := s.out.Keys[path]; !ok && !s.bad {
		s.out.Keys[path] = line
	}
}

func (s *tomlScan) eof() bool { return s.bad || s.i >= len(s.b) }

func (s *tomlScan) peek() byte { return s.b[s.i] }

// advance moves past one byte, counting lines.
func (s *tomlScan) advance() {
	if s.b[s.i] == '\n' {
		s.line++
	}
	s.i++
}

// space skips spaces and tabs; with newlines, also line ends and comments.
func (s *tomlScan) space(newlines bool) {
	for !s.eof() {
		switch c := s.peek(); {
		case c == ' ' || c == '\t' || c == '\r':
			s.advance()
		case c == '#':
			for !s.eof() && s.peek() != '\n' {
				s.advance()
			}
		case c == '\n' && newlines:
			s.advance()
		default:
			return
		}
	}
}

// document reads the top level: table headers and key/value pairs.
func (s *tomlScan) document() {
	table := ""
	for {
		s.space(true)
		if s.eof() {
			return
		}
		if s.peek() == '[' {
			line := s.line
			s.advance()
			array := !s.eof() && s.peek() == '['
			if array {
				s.advance()
			}
			key := s.key()
			if s.eof() || s.peek() != ']' {
				s.bad = true
				return
			}
			s.advance()
			if array {
				if s.eof() || s.peek() != ']' {
					s.bad = true
					return
				}
				s.advance()
				s.out.Arrays[key] = append(s.out.Arrays[key], TOMLEntry{Line: line})
				key += "[]"
			}
			s.at(key, line)
			table = key
			continue
		}
		line, key := s.line, s.key()
		if table != "" {
			key = table + "." + key
		}
		s.space(false)
		if s.eof() || s.peek() != '=' {
			s.bad = true
			return
		}
		s.advance()
		s.space(false)
		s.at(key, line)
		s.value(key)
	}
}

// key reads a dotted key (bare or quoted parts, spaces around the dots) as the decoder names it.
func (s *tomlScan) key() string {
	var parts []string
	for {
		s.space(false)
		if s.eof() {
			s.bad = true
			return ""
		}
		switch c := s.peek(); c {
		case '"', '\'':
			raw, _, ok := s.str()
			if !ok {
				return ""
			}
			parts = append(parts, raw)
		default:
			start := s.i
			for !s.eof() && isBareKey(s.peek()) {
				s.advance()
			}
			if s.i == start {
				s.bad = true
				return ""
			}
			parts = append(parts, string(s.b[start:s.i]))
		}
		s.space(false)
		if s.eof() || s.peek() != '.' {
			return strings.Join(parts, ".")
		}
		s.advance()
	}
}

func isBareKey(c byte) bool { return strings.IndexByte(bareKeyChars, c) >= 0 }

// bareKeyChars are the characters of a TOML bare key.
const bareKeyChars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"

// value reads the value of key path; an array's elements are recorded under it.
func (s *tomlScan) value(path string) (raw string, isString, escaped bool) {
	if s.eof() {
		s.bad = true
		return "", false, false
	}
	switch s.peek() {
	case '"', '\'':
		raw, escaped, ok := s.str()
		return raw, ok, escaped
	case '[':
		s.array(path)
	case '{':
		s.inline(path)
	default:
		start := s.i
		for !s.eof() && !strings.ContainsRune(",]}\n#", rune(s.peek())) {
			s.advance()
		}
		if s.i == start { // no value stands here: an array's loop would read it for ever
			s.bad = true
		}
	}
	return "", false, false
}

// array reads an array value of key path, recording each element with its line.
func (s *tomlScan) array(path string) {
	s.advance() // [
	entries := []TOMLEntry{}
	for {
		s.space(true)
		if s.eof() {
			s.bad = true
			return
		}
		if s.peek() == ']' {
			s.advance()
			s.out.Arrays[path] = entries
			return
		}
		line := s.line
		raw, isString, escaped := s.value(path + "[]")
		if s.bad {
			return
		}
		entries = append(entries, TOMLEntry{Line: line, IsString: isString, Raw: raw, Escaped: escaped})
		s.space(true)
		if !s.eof() && s.peek() == ',' {
			s.advance()
		}
	}
}

// inline reads an inline table value of key path: its keys are below path.
func (s *tomlScan) inline(path string) {
	s.advance() // {
	for {
		s.space(false)
		if s.eof() {
			s.bad = true
			return
		}
		if s.peek() == '}' {
			s.advance()
			return
		}
		line := s.line
		key := path + "." + s.key()
		s.space(false)
		if s.eof() || s.peek() != '=' {
			s.bad = true
			return
		}
		s.advance()
		s.space(false)
		s.at(key, line)
		s.value(key)
		if s.bad {
			return
		}
		s.space(false)
		if !s.eof() && s.peek() == ',' {
			s.advance()
		}
	}
}

// str reads a basic or literal string, single- or multi-line: the raw text between its quotes, and whether it holds a
// backslash escape (a basic string's).
func (s *tomlScan) str() (raw string, escaped, ok bool) {
	q := s.peek()
	multi := s.i+2 < len(s.b) && s.b[s.i+1] == q && s.b[s.i+2] == q
	n := 1
	if multi {
		n = 3
	}
	for range n {
		s.advance()
	}
	start := s.i
	for !s.eof() {
		c := s.peek()
		if c == '\\' && q == '"' {
			escaped = true
			s.advance()
			if !s.eof() {
				s.advance()
			}
			continue
		}
		if c == '\n' && !multi {
			break
		}
		if c == q && (!multi || s.i+2 < len(s.b) && s.b[s.i+1] == q && s.b[s.i+2] == q) {
			raw = string(s.b[start:s.i])
			for range n {
				s.advance()
			}
			return raw, escaped, true
		}
		s.advance()
	}
	s.bad = true
	return "", false, false
}

// Entry is the line of the i-th element of array path when it is the string text (0 when the reading does not hold
// that array or its i-th element is not that text).
func (t *TOMLLines) Entry(path string, i int, text string) uint32 {
	es := t.Arrays[path]
	if i >= len(es) || !es[i].IsString || !es[i].Escaped && es[i].Raw != text {
		return 0
	}
	return es[i].Line
}
