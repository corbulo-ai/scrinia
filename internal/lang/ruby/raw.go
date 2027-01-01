package ruby

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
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

// decoded is a file's document as it is read alone, or why it cannot be.
type decoded struct {
	d   *doc
	err error
}

// decodeTree is decode of a document that must hold a tree.
func decodeTree(b []byte) decoded {
	d, err := decode(b)
	if err == nil && d.tree == nil {
		err = errors.New("a document with no tree")
	}
	return decoded{d: d, err: err}
}

// decode reads one file's document.
func decode(b []byte) (*doc, error) {
	d := &doc{end: -1}
	r := &docReader{b: b, names: map[string]string{}}
	err := r.members(func(key string) error {
		if key == "tree" {
			var err error
			d.tree, err = d.node(r)
			return err
		}
		of := map[string]any{"path": &d.path, "comments": &d.comments, "errors": &d.errors, "unknown": &d.unknown, "unread": &d.unread,
			"crash": &d.crash}
		if key == "end" {
			var e *int64
			if err := r.value(&e); err != nil {
				return err
			}
			if e != nil {
				d.end = *e
			}
			return nil
		}
		into, ok := of[key]
		if !ok {
			return fmt.Errorf("document member %s", key)
		}
		return r.value(into)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// node reads one node object, or null.
func (d *doc) node(r *docReader) (*Node, error) {
	if r.null() {
		return nil, nil
	}
	n := &Node{doc: d}
	return n, r.members(func(key string) error {
		switch key {
		case "t":
			return r.name(&n.T)
		case "s":
			return r.offset(&n.S)
		case "e":
			return r.offset(&n.E)
		case "f":
			return r.elements(func() error {
				var f string
				err := r.name(&f)
				n.Flags = append(n.Flags, f)
				return err
			})
		case "lossy":
			return r.value(&n.Lossy)
		}
		f := field{name: key}
		var err error
		switch c := r.next(); {
		case r.null():
			f.kind = fNull
		case c == '"':
			f.kind = fStr
			f.str, err = r.text()
		case c == '{':
			f.kind = fNode
			f.node, err = d.node(r)
		case c == '[':
			f.kind, f.list, f.strs, err = d.list(r)
		default:
			f.kind = fNum
			f.str, err = r.number()
		}
		n.fields = append(n.fields, f)
		return err
	})
}

// list reads a list: of nodes or of names.
func (d *doc) list(r *docReader) (kind fieldKind, nodes []*Node, names []string, err error) {
	kind = fList
	err = r.elements(func() error {
		switch c := r.next(); c {
		case '"':
			s, err := r.text()
			kind, names = fStrs, append(names, s)
			return err
		case '{':
			n, err := d.node(r)
			nodes = append(nodes, n)
			return err
		default:
			return r.bad("a list element")
		}
	})
	return kind, nodes, names, err
}

// docReader reads the emitter's JSON in one pass over its bytes. encoding/json's Decoder scans each value for its end and then
// again for what it is, and makes the name of every field anew: it took most of the reading of a large program.
type docReader struct {
	b     []byte
	i     int
	names map[string]string // the field names, node types and flags read, each made once
}

// bad is the error of a byte that begins or continues no what.
func (r *docReader) bad(what string) error {
	if r.i >= len(r.b) {
		return fmt.Errorf("%s at byte %d: %w", what, r.i, io.ErrUnexpectedEOF)
	}
	return fmt.Errorf("%s at byte %d: found %q", what, r.i, r.b[r.i])
}

// next is the first byte of the next token (0 at the end), which is not read.
func (r *docReader) next() byte {
	for ; r.i < len(r.b); r.i++ {
		switch r.b[r.i] {
		case ' ', '\t', '\n', '\r':
		default:
			return r.b[r.i]
		}
	}
	return 0
}

// take reads the one byte c.
func (r *docReader) take(c byte) error {
	if r.next() != c {
		return r.bad(fmt.Sprintf("%q expected", c))
	}
	r.i++
	return nil
}

// null reads null, where it is next.
func (r *docReader) null() bool {
	if r.next() != 'n' || !bytes.HasPrefix(r.b[r.i:], []byte("null")) {
		return false
	}
	r.i += len("null")
	return true
}

// members reads an object: read reads the value of each member.
func (r *docReader) members(read func(key string) error) error {
	return r.between('{', '}', func() error {
		var key string
		if err := r.name(&key); err != nil {
			return err
		}
		if err := r.take(':'); err != nil {
			return err
		}
		return read(key)
	})
}

// elements reads an array: read reads each element.
func (r *docReader) elements(read func() error) error { return r.between('[', ']', read) }

func (r *docReader) between(first, last byte, read func() error) error {
	if err := r.take(first); err != nil {
		return err
	}
	if r.next() == last {
		r.i++
		return nil
	}
	for {
		if err := read(); err != nil {
			return err
		}
		if r.next() != ',' {
			return r.take(last)
		}
		r.i++
	}
}

// quoted reads a string's bytes with its quotes; plain says that they are its text as they stand.
func (r *docReader) quoted() (raw []byte, plain bool, err error) {
	if r.next() != '"' {
		return nil, false, r.bad("a string expected")
	}
	start, plain := r.i, true
	for i := r.i + 1; i < len(r.b); i++ {
		switch c := r.b[i]; {
		case c == '"':
			r.i = i + 1
			raw = r.b[start:r.i]
			return raw, plain && utf8.Valid(raw), nil
		case c == '\\':
			plain = false
			i++
		case c < ' ':
			plain = false // no JSON string: encoding/json says so
		}
	}
	r.i = len(r.b)
	return nil, false, r.bad("a string's end")
}

// text reads a string.
func (r *docReader) text() (string, error) {
	raw, plain, err := r.quoted()
	if err != nil {
		return "", err
	}
	if plain {
		return string(raw[1 : len(raw)-1]), nil
	}
	var s string
	err = json.Unmarshal(raw, &s)
	return s, err
}

// name reads a string of the few that name a field or a node's type.
func (r *docReader) name(into *string) error {
	raw, plain, err := r.quoted()
	if err != nil {
		return err
	}
	if !plain {
		return json.Unmarshal(raw, into)
	}
	raw = raw[1 : len(raw)-1]
	s, ok := r.names[string(raw)]
	if !ok {
		s = string(raw)
		r.names[s] = s
	}
	*into = s
	return nil
}

// number reads a number as it is written.
func (r *docReader) number() (string, error) {
	r.next()
	i := r.i
	for i < len(r.b) && (r.b[i] >= '0' && r.b[i] <= '9' || strings.IndexByte("+-.eE", r.b[i]) >= 0) {
		i++
	}
	s := r.b[r.i:i]
	if !json.Valid(s) {
		return "", r.bad("a value expected")
	}
	r.i = i
	return string(s), nil
}

// offset reads a number of a byte of the file.
func (r *docReader) offset(into *uint32) error {
	s, err := r.number()
	if err != nil {
		return err
	}
	v, err := strconv.ParseUint(s, 10, 32)
	*into = uint32(v)
	return err
}

// value reads the next value into into, as encoding/json does: the document's few members beside its nodes.
func (r *docReader) value(into any) error {
	r.next()
	dec := json.NewDecoder(bytes.NewReader(r.b[r.i:]))
	if err := dec.Decode(into); err != nil {
		return err
	}
	r.i += int(dec.InputOffset())
	return nil
}
