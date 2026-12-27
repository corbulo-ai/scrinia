package npm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// jkind is the kind of a JSON value.
type jkind uint8

// The kinds.
const (
	KindNull jkind = iota + 1
	KindBool
	KindNumber
	KindString
	KindArray
	KindObject
)

// Value is a parsed JSON value that keeps object keys in document order ("exports" conditions are matched in
// key order). A duplicate key keeps its last value at its first position, as JSON.parse does.
type Value struct {
	Kind  jkind
	Str   string // a string, or a number's text
	Bool  bool
	Items []*Value // array items
	Keys  []string // object keys in order
	Vals  []*Value // object values by key position
	// offs are the input offsets just after each object key (of its last occurrence): the key's line in the
	// document (LineAt) for the documents read with ParseJSON, where nothing is stripped before decoding.
	Offs []int64
}

// LineAt is the 1-based line of input offset off in b.
func LineAt(b []byte, off int64) uint32 {
	if off > int64(len(b)) {
		off = int64(len(b))
	}
	return uint32(bytes.Count(b[:off], []byte{'\n'})) + 1
}

// Get returns an object member.
func (v *Value) Get(key string) (*Value, bool) {
	if v == nil || v.Kind != KindObject {
		return nil, false
	}
	for i, k := range v.Keys {
		if k == key {
			return v.Vals[i], true
		}
	}
	return nil, false
}

// StringAt returns a string member ("" and false when absent or not a string).
func (v *Value) StringAt(key string) (string, bool) {
	m, ok := v.Get(key)
	if !ok || m.Kind != KindString {
		return "", false
	}
	return m.Str, true
}

// Strings returns the strings of an array (non-strings are reported).
func (v *Value) Strings() ([]string, error) {
	if v.Kind != KindArray {
		return nil, fmt.Errorf("not an array")
	}
	out := make([]string, 0, len(v.Items))
	for _, it := range v.Items {
		if it.Kind != KindString {
			return nil, fmt.Errorf("array item is not a string")
		}
		out = append(out, it.Str)
	}
	return out, nil
}

// ParseJSON parses strict JSON (package.json, package-lock.json: Node and npm reject anything else).
func ParseJSON(b []byte) (*Value, error) { return decodeJSON(b) }

// ParseJSONC parses JSON with // and /* */ comments and trailing commas (a tsconfig.json).
func ParseJSONC(b []byte) (*Value, error) { return decodeJSON(stripJSONC(b)) }

func decodeJSON(b []byte) (*Value, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := readValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("data after the top-level value")
	}
	return v, nil
}

func readValue(d *json.Decoder) (*Value, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '[':
			v := &Value{Kind: KindArray}
			for d.More() {
				it, err := readValue(d)
				if err != nil {
					return nil, err
				}
				v.Items = append(v.Items, it)
			}
			_, err := d.Token()
			return v, err
		case '{':
			v := &Value{Kind: KindObject}
			for d.More() {
				kt, err := d.Token()
				if err != nil {
					return nil, err
				}
				k, ok := kt.(string)
				if !ok {
					return nil, fmt.Errorf("object key is not a string")
				}
				off := d.InputOffset()
				val, err := readValue(d)
				if err != nil {
					return nil, err
				}
				if i := indexOf(v.Keys, k); i >= 0 {
					v.Vals[i], v.Offs[i] = val, off
					continue
				}
				v.Keys, v.Vals, v.Offs = append(v.Keys, k), append(v.Vals, val), append(v.Offs, off)
			}
			_, err := d.Token()
			return v, err
		}
		return nil, fmt.Errorf("unexpected %v", x)
	case string:
		return &Value{Kind: KindString, Str: x}, nil
	case json.Number:
		return &Value{Kind: KindNumber, Str: x.String()}, nil
	case bool:
		return &Value{Kind: KindBool, Bool: x}, nil
	case nil:
		return &Value{Kind: KindNull}, nil
	}
	return nil, fmt.Errorf("unexpected token %v", t)
}

// KeyLine is the line of key of the object v, read by ParseJSONC from b (what that takes out keeps the lines); 0 where v
// has no such key.
func KeyLine(v *Value, b []byte, key string) uint32 {
	i := indexOf(v.Keys, key)
	if i < 0 {
		return 0
	}
	return LineAt(stripJSONC(b), v.Offs[i])
}

func indexOf(xs []string, x string) int {
	for i, s := range xs {
		if s == x {
			return i
		}
	}
	return -1
}

// stripJSONC removes comments (keeping line breaks) and then trailing commas before } and ], outside strings.
func stripJSONC(b []byte) []byte { return stripTrailingCommas(stripComments(b)) }

// stringEnd returns the index after the string literal starting at b[i] == '"'.
func stringEnd(b []byte, i int) int {
	j := i + 1
	for j < len(b) && b[j] != '"' {
		if b[j] == '\\' {
			j++
		}
		j++
	}
	return min(j+1, len(b))
}

func stripComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case c == '"':
			end := stringEnd(b, i)
			out = append(out, b[i:end]...)
			i = end - 1
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			if i < len(b) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			for i += 2; i+1 < len(b) && (b[i] != '*' || b[i+1] != '/'); i++ {
				if b[i] == '\n' {
					out = append(out, '\n')
				}
			}
			i++
			out = append(out, ' ')
		default:
			out = append(out, c)
		}
	}
	return out
}

func stripTrailingCommas(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		switch c := b[i]; c {
		case '"':
			end := stringEnd(b, i)
			out = append(out, b[i:end]...)
			i = end - 1
		case ',':
			j := i + 1
			for j < len(b) && (b[j] == ' ' || b[j] == '\t' || b[j] == '\n' || b[j] == '\r') {
				j++
			}
			if j < len(b) && (b[j] == '}' || b[j] == ']') {
				continue
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
