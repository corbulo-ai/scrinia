package ruby

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Node is one Prism node as the emitter writes it: its type, its byte range, its set flags and its fields.
type Node struct {
	T     string
	S, E  uint32
	Flags []string
	// Lossy: a string field of the node is not valid UTF-8; the emitter wrote its UTF-8 reading with each invalid
	// byte replaced, which is not the value the source writes
	Lossy  bool
	fields []field
	doc    *doc // the file's document: a field the node lacks is recorded there (fail)
}

// field is one field of a node: a node (nil for null), a list of nodes, a string or a list of them (constants), or
// a number as written.
type field struct {
	name string
	kind fieldKind
	node *Node
	list []*Node
	str  string
	strs []string
}

type fieldKind uint8

const (
	fNode fieldKind = iota + 1
	fList
	fStr
	fStrs
	fNum
	fNull
)

// doc is one file's document: its tree, comments, where its code ends (__END__), or why it has none.
type doc struct {
	path     string
	tree     *Node
	comments [][2]uint32
	end      int64 // the byte __END__ starts at, -1 for none
	errors   []rejection
	unknown  string // a node type the table lacks
	unread   string // the file could not be read
	crash    string // the emitter failed on it
	err      error  // the first field a node lacked, or a value of a shape the reader does not expect
}

// rejection is one of Prism's errors in a file it rejected.
type rejection struct {
	Message string `json:"message"`
	At      uint32 `json:"at"`
}

// fail records the first defect of the file's document: its file fails alone with it.
func (d *doc) fail(format string, args ...any) {
	if d.err == nil {
		d.err = fmt.Errorf(format, args...)
	}
}

func (n *Node) get(name string) *field {
	for i := range n.fields {
		if n.fields[i].name == name {
			return &n.fields[i]
		}
	}
	return nil
}

// N is node field name: nil when it is null. A field the node lacks, or one of another kind, fails the file.
func (n *Node) N(name string) *Node {
	f := n.get(name)
	switch {
	case f == nil:
		n.doc.fail("%s at %d has no field %s", n.T, n.S, name)
	case f.kind == fNode:
		return f.node
	case f.kind != fNull:
		n.doc.fail("%s at %d: field %s is no node", n.T, n.S, name)
	}
	return nil
}

// N0 is node field name, nil when the node has no such field or it is null.
func (n *Node) N0(name string) *Node {
	if f := n.get(name); f != nil && f.kind == fNode {
		return f.node
	}
	return nil
}

// L is list field name.
func (n *Node) L(name string) []*Node {
	f := n.get(name)
	switch {
	case f == nil:
		n.doc.fail("%s at %d has no field %s", n.T, n.S, name)
	case f.kind == fList:
		return f.list
	case f.kind == fStrs && len(f.strs) == 0: // an empty list reads as either
	default:
		n.doc.fail("%s at %d: field %s is no list of nodes", n.T, n.S, name)
	}
	return nil
}

// Str is string (or constant) field name; "" for null.
func (n *Node) Str(name string) string {
	f := n.get(name)
	switch {
	case f == nil:
		n.doc.fail("%s at %d has no field %s", n.T, n.S, name)
	case f.kind == fStr:
		return f.str
	case f.kind != fNull:
		n.doc.fail("%s at %d: field %s is no string", n.T, n.S, name)
	}
	return ""
}

// Strs is constant list field name.
func (n *Node) Strs(name string) []string {
	f := n.get(name)
	switch {
	case f == nil:
		n.doc.fail("%s at %d has no field %s", n.T, n.S, name)
	case f.kind == fStrs:
		return f.strs
	case f.kind == fList && len(f.list) == 0:
	default:
		n.doc.fail("%s at %d: field %s is no list of names", n.T, n.S, name)
	}
	return nil
}

// Num is number field name as written (an integer past 64 bits is written as a string), and whether it is one.
func (n *Node) Num(name string) (string, bool) {
	f := n.get(name)
	if f == nil {
		n.doc.fail("%s at %d has no field %s", n.T, n.S, name)
		return "", false
	}
	switch f.kind {
	case fNum, fStr:
		return f.str, true
	}
	return "", false
}

// Int is integer field name, false when it is absent or does not fit 64 bits.
func (n *Node) Int(name string) (int64, bool) {
	s, ok := n.Num(name)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	return v, err == nil
}

// Has reports flag f.
func (n *Node) Has(f string) bool {
	for _, g := range n.Flags {
		if g == f {
			return true
		}
	}
	return false
}

// decode reads one file's document.
func decode(b []byte) (*doc, error) {
	d := &doc{end: -1}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := expect(dec, json.Delim('{')); err != nil {
		return nil, err
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch key {
		case "path":
			if err := dec.Decode(&d.path); err != nil {
				return nil, err
			}
		case "tree":
			if d.tree, err = d.node(dec); err != nil {
				return nil, err
			}
		case "comments":
			if err := dec.Decode(&d.comments); err != nil {
				return nil, err
			}
		case "end":
			var e *int64
			if err := dec.Decode(&e); err != nil {
				return nil, err
			}
			if e != nil {
				d.end = *e
			}
		case "errors":
			if err := dec.Decode(&d.errors); err != nil {
				return nil, err
			}
		case "unknown":
			if err := dec.Decode(&d.unknown); err != nil {
				return nil, err
			}
		case "unread":
			if err := dec.Decode(&d.unread); err != nil {
				return nil, err
			}
		case "crash":
			if err := dec.Decode(&d.crash); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("document member %v", key)
		}
	}
	return d, expect(dec, json.Delim('}'))
}

func expect(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != want {
		return fmt.Errorf("%v where %v was expected", t, want)
	}
	return nil
}

// node reads one node object; its opening brace is the next token.
func (d *doc) node(dec *json.Decoder) (*Node, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, nil
	}
	if t != json.Delim('{') {
		return nil, fmt.Errorf("a node where %v is", t)
	}
	return d.nodeBody(dec)
}

// nodeBody reads a node object's members, its opening brace read.
func (d *doc) nodeBody(dec *json.Decoder) (*Node, error) {
	n := &Node{doc: d}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		switch key {
		case "t":
			if err := dec.Decode(&n.T); err != nil {
				return nil, err
			}
			continue
		case "s", "e":
			var v uint32
			if err := dec.Decode(&v); err != nil {
				return nil, err
			}
			if key == "s" {
				n.S = v
			} else {
				n.E = v
			}
			continue
		case "f":
			if err := dec.Decode(&n.Flags); err != nil {
				return nil, err
			}
			continue
		case "lossy":
			if err := dec.Decode(&n.Lossy); err != nil {
				return nil, err
			}
			continue
		}
		f := field{name: key}
		vt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch v := vt.(type) {
		case nil:
			f.kind = fNull
		case string:
			f.kind, f.str = fStr, v
		case json.Number:
			f.kind, f.str = fNum, v.String()
		case json.Delim:
			switch v {
			case '{':
				f.kind = fNode
				if f.node, err = d.nodeBody(dec); err != nil {
					return nil, err
				}
			case '[':
				if f.kind, f.list, f.strs, err = d.list(dec); err != nil {
					return nil, err
				}
			default:
				return nil, fmt.Errorf("field %s: %v", key, v)
			}
		default:
			return nil, fmt.Errorf("field %s: a value of type %T", key, vt)
		}
		n.fields = append(n.fields, f)
	}
	if err := expect(dec, json.Delim('}')); err != nil {
		return nil, err
	}
	return n, nil
}

// list reads a list's elements, its opening bracket read: nodes or names.
func (d *doc) list(dec *json.Decoder) (fieldKind, []*Node, []string, error) {
	kind := fList
	var nodes []*Node
	var names []string
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return 0, nil, nil, err
		}
		switch v := t.(type) {
		case string:
			kind = fStrs
			names = append(names, v)
		case json.Delim:
			if v != '{' {
				return 0, nil, nil, fmt.Errorf("a list element %v", v)
			}
			n, err := d.nodeBody(dec)
			if err != nil {
				return 0, nil, nil, err
			}
			nodes = append(nodes, n)
		default:
			return 0, nil, nil, fmt.Errorf("a list element of type %T", t)
		}
	}
	if err := expect(dec, json.Delim(']')); err != nil {
		return 0, nil, nil, err
	}
	return kind, nodes, names, nil
}
