package cfamily

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// An emitter output is read in two parts: its declarations array, split into each declaration's bytes and each
// declaration decoded strictly on its own (shared through sharedDecls, decoded.go), and the rest of the document,
// decoded strictly as a unitDoc without them. The split is a scan of the bytes for the array's element ends; it
// validates nothing itself, and every byte it hands on is decoded strictly, so a document that is not whole (cut
// off inside a value) fails at the split, and one that is malformed fails at the decode of its part. Decoding the
// whole document with encoding/json scanned every declaration's bytes twice before decoding it (the decoder's
// scan of the value, then its skip to the array's end): 11 of 17 s of decode CPU on googletest.

// decode reads one emitter output. A declaration whose bytes sh already holds (another output of the unit wrote the
// same declaration, as every unit including a header does) is sh's decoded declaration, not decoded again
// (decoded.go); without sh every declaration is decoded.
func decode(b []byte, sh *sharedDecls) (*unitDoc, error) {
	decodes.Add(1)
	u, decls, err := readRest(b)
	if err != nil {
		return nil, err
	}
	if decls == nil || bytes.Equal(decls, []byte("null")) {
		return u, nil
	}
	elems, err := elements(decls)
	if err != nil {
		return nil, err
	}
	u.Decls = make([]*Decl, 0, len(elems))
	for _, e := range elems {
		d, err := sh.decl(e)
		if err != nil {
			return nil, fmt.Errorf("decoding the emitter output: %w", err)
		}
		u.Decls = append(u.Decls, d)
	}
	return u, nil
}

// head reads of emitter output b what its emit judges it by: that it is one whole document of this emitter, and its
// fatal mark. Its declarations are passed over, not decoded: the unit's reader decodes them (decode).
func head(b []byte) (fatal bool, err error) {
	u, _, err := readRest(b)
	if err != nil {
		return false, err
	}
	return u.Fatal, nil
}

// readRest decodes emitter output b without its declarations array, which it returns as bytes (nil: none).
func readRest(b []byte) (*unitDoc, []byte, error) {
	rest, decls, err := splitDecls(b)
	if err != nil {
		return nil, nil, fmt.Errorf("decoding the emitter output: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(rest))
	dec.DisallowUnknownFields()
	var u unitDoc
	if err := dec.Decode(&u); err != nil {
		return nil, nil, fmt.Errorf("decoding the emitter output: %w", err)
	}
	if u.Emitter != "okemit/1" {
		return nil, nil, fmt.Errorf("emitter %q: this package reads okemit/1", u.Emitter)
	}
	return &u, decls, nil
}

// splitDecls splits JSON object b into its "decls" member's value and the object of its other members.
func splitDecls(b []byte) (rest, decls []byte, err error) {
	i := space(b, 0)
	if i >= len(b) || b[i] != '{' {
		return nil, nil, fmt.Errorf("not an object")
	}
	rest = []byte{'{'}
	for i = space(b, i+1); ; i = space(b, i+1) {
		if i < len(b) && b[i] == '}' && len(rest) == 1 {
			break // an empty object
		}
		if i >= len(b) || b[i] != '"' {
			return nil, nil, fmt.Errorf("a member name expected at byte %d", i)
		}
		k := stringEnd(b, i)
		if k >= len(b) {
			return nil, nil, fmt.Errorf("the document ends inside a member name")
		}
		name := b[i : k+1]
		i = space(b, k+1)
		if i >= len(b) || b[i] != ':' {
			return nil, nil, fmt.Errorf("':' expected at byte %d", i)
		}
		vs := space(b, i+1)
		i = elementEnd(b, vs)
		if i >= len(b) || b[i] == ']' {
			return nil, nil, fmt.Errorf("the document ends inside the value of %s", name)
		}
		v := bytes.TrimRight(b[vs:i], " \t\n\r")
		if string(name) == `"decls"` {
			if decls != nil {
				return nil, nil, fmt.Errorf("decls twice")
			}
			decls = v
		} else {
			if len(rest) > 1 {
				rest = append(rest, ',')
			}
			rest = append(append(append(rest, name...), ':'), v...)
		}
		if b[i] == '}' {
			break
		}
	}
	return append(rest, '}'), decls, nil
}

// space is the index of the first byte of b from i that is not JSON white space.
func space(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// stringEnd is the index of the '"' that ends the JSON string starting at b[i] (len(b) when none does).
func stringEnd(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return len(b)
}

// decodeDecl decodes one declaration strictly.
func decodeDecl(e []byte) (*Decl, error) {
	declDecodes.Add(1)
	dec := json.NewDecoder(bytes.NewReader(e))
	dec.DisallowUnknownFields()
	d := new(Decl)
	if err := dec.Decode(d); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("a declaration followed by more")
	}
	return d, nil
}

// elementEnd is the index of the ',', ']' or '}' that ends the array element or member value of JSON b starting
// at i (len(b) when none does).
func elementEnd(b []byte, i int) int {
	depth := 0
	for ; i < len(b); i++ {
		switch b[i] {
		case '"':
			i = stringEnd(b, i)
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i
			}
			depth--
		case ',':
			if depth == 0 {
				return i
			}
		}
	}
	return i
}

// elements are the element texts of JSON array b: each a slice of b.
func elements(b []byte) ([][]byte, error) {
	i := space(b, 0)
	if i >= len(b) || b[i] != '[' {
		return nil, fmt.Errorf("decoding the emitter output: decls is not an array")
	}
	var out [][]byte
	for i = space(b, i+1); i >= len(b) || b[i] != ']'; i = space(b, i+1) {
		start := i
		i = elementEnd(b, i)
		if i >= len(b) || b[i] == '}' {
			return nil, fmt.Errorf("decoding the emitter output: decls ends inside an element")
		}
		out = append(out, bytes.TrimRight(b[start:i], " \t\n\r"))
		if b[i] == ']' {
			return out, nil
		}
	}
	return out, nil
}
