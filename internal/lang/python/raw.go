package python

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// The emitter's output (pyemit/src/pyemit.py): every ast node with its class, byte range and fields. A node's fields
// differ by class, so they are kept as raw JSON and read through typed accessors that fail on a field of the wrong
// shape; nothing is read into an untyped value.

type doc struct {
	Emitter   string              `json:"emitter"`
	Python    string              `json:"python"`
	RawModule json.RawMessage     `json:"module"`
	Scope     map[string][]string `json:"scope"`
	Module    *Node               `json:"-"`
	errs      *sink               // the first error met reading the file's nodes (decode's sink)
}

// sink is the first error a translation met reading one file's nodes: that file fails alone with it (a repository
// file: unitSource.resolve; a library module: libDoc.unread).
type sink struct{ err error }

// Node is one ast node.
type Node struct {
	C      string
	S, E   uint32
	K      string              // a Constant's value type (int, str, float, bool, NoneType, …)
	Scope  map[string][]string // a function's or class's symbols with symtable's classification
	fields map[string]span     // the node's other keys, where their values stand in the tree's bytes
	t      *tree
	err    *sink
	// kids are the fields already read as nodes: each node is parsed once, so a node has one identity however
	// often it is read (the unit's maps are keyed by node)
	kids  map[string]*Node
	lists map[string][]*Node
}

// parseNode reads the node whose value starts at offset at of t: its fixed keys, and where its fields' values stand.
// It reads the node's own keys only: a field holding an object or a list is stepped over at once (tree.end), so
// reading every node of a tree reads each byte of it a bounded number of times, however deep the tree is.
func parseNode(t *tree, at int, errs *sink) (*Node, error) {
	n := &Node{t: t, err: errs}
	err := t.object(at, func(k string, v span) error {
		raw := t.b[v.s:v.e]
		var err error
		switch k {
		case "c":
			n.C, err = quoted(raw)
		case "k":
			n.K, err = quoted(raw)
		case "s":
			n.S, err = offset(raw)
		case "e":
			n.E, err = offset(raw)
		case "scope":
			err = json.Unmarshal(raw, &n.Scope)
		default:
			if n.fields == nil {
				n.fields = map[string]span{}
			}
			n.fields[k] = v
			return nil
		}
		if err != nil {
			return fmt.Errorf("node key %s: %w", k, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if n.C == "" {
		return nil, fmt.Errorf("a node without its class")
	}
	return n, nil
}

// quoted is a JSON string's value: its bytes between the quotes when it holds no escape (a class or a type name, as
// the emitter writes them), else as encoding/json decodes it.
func quoted(raw []byte) (string, error) {
	if len(raw) >= 2 && raw[0] == '"' && bytes.IndexByte(raw[1:len(raw)-1], '\\') < 0 {
		return string(raw[1 : len(raw)-1]), nil
	}
	var s string
	err := json.Unmarshal(raw, &s)
	return s, err
}

// offset is a JSON number as a byte offset; a value of another shape fails as encoding/json fails it.
func offset(raw []byte) (uint32, error) {
	if v, err := strconv.ParseUint(string(raw), 10, 32); err == nil {
		return uint32(v), nil
	}
	var v uint32
	err := json.Unmarshal(raw, &v)
	return v, err
}

// raw is field f's value as the emitter wrote it.
func (n *Node) raw(f string) ([]byte, bool) {
	v, ok := n.fields[f]
	if !ok {
		return nil, false
	}
	return n.t.b[v.s:v.e], true
}

func (n *Node) fail(format string, args ...any) {
	if n.err.err == nil {
		n.err.err = fmt.Errorf("%s at %d: "+format, append([]any{n.C, n.S}, args...)...)
	}
}

// Node is field f as a node (nil when the field is null or absent).
func (n *Node) Node(f string) *Node {
	if c, ok := n.kids[f]; ok {
		return c
	}
	c := n.parseField(f)
	if n.kids == nil {
		n.kids = map[string]*Node{}
	}
	n.kids[f] = c
	return c
}

func (n *Node) parseField(f string) *Node {
	raw, ok := n.raw(f)
	if !ok || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	c, err := parseNode(n.t, n.fields[f].s, n.err)
	if err != nil {
		n.fail("field %s: %v", f, err)
		return nil
	}
	return c
}

// List is field f as a list of nodes.
func (n *Node) List(f string) []*Node {
	if cs, ok := n.lists[f]; ok {
		return cs
	}
	cs := n.parseList(f)
	if n.lists == nil {
		n.lists = map[string][]*Node{}
	}
	n.lists[f] = cs
	return cs
}

func (n *Node) parseList(f string) []*Node {
	v, ok := n.fields[f]
	if !ok {
		return nil
	}
	var cs []*Node
	err := n.t.array(v.s, func(e span) error {
		if bytes.Equal(n.t.b[e.s:e.e], []byte("null")) {
			cs = append(cs, nil) // an absent element (a dict's ** entry has no key)
			return nil
		}
		c, err := parseNode(n.t, e.s, n.err)
		if err != nil {
			return err
		}
		cs = append(cs, c)
		return nil
	})
	if err != nil {
		n.fail("field %s: %v", f, err)
		return nil
	}
	if cs == nil {
		cs = []*Node{}
	}
	return cs
}

// Str is field f as a string ("" when null).
func (n *Node) Str(f string) string {
	raw, ok := n.raw(f)
	if !ok || bytes.Equal(raw, []byte("null")) {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		n.fail("field %s: %v", f, err)
	}
	return s
}

// Value is a Constant's value as text: a string as itself, any other value as the emitter wrote it.
func (n *Node) Value() string {
	raw, _ := n.raw("value")
	var s string
	if !bytes.Equal(raw, []byte("null")) && json.Unmarshal(raw, &s) == nil { // null decodes into a string as ""
		return s
	}
	return string(raw)
}

// Int is field f as an integer (0 when null or absent).
func (n *Node) Int(f string) int {
	raw, ok := n.raw(f)
	if !ok || bytes.Equal(raw, []byte("null")) {
		return 0
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		n.fail("field %s: %v", f, err)
	}
	return v
}

// IntValue is a Constant's integer value.
func (n *Node) IntValue() (uint64, bool) {
	v, err := strconv.ParseUint(n.Value(), 10, 64)
	return v, err == nil
}

// Children are every node in the node's fields, in field order: what a not-modelled node still evaluates.
func (n *Node) Children() []*Node {
	keys := make([]string, 0, len(n.fields))
	for k := range n.fields {
		keys = append(keys, k)
	}
	sortStrings(keys)
	var out []*Node
	for _, k := range keys {
		raw, _ := n.raw(k)
		switch {
		case bytes.HasPrefix(raw, []byte("{")):
			if c := n.Node(k); c != nil {
				out = append(out, c)
			}
		case bytes.HasPrefix(raw, []byte("[")) && bytes.Contains(raw, []byte(`"c":`)):
			for _, c := range n.List(k) {
				if c != nil {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

// holds reports whether the module's emitted tree holds text anywhere (a node class, a scope flag, as the emitter
// writes it, quoted). A tree that does not hold it has no such node or flag, so a search of the whole tree for it
// finds nothing: the search is skipped, and the tree's nodes stay unread until something needs them.
func (d *doc) holds(text string) bool { return bytes.Contains(d.RawModule, []byte(text)) }

func decode(b []byte, errs *sink) (*doc, error) {
	var d doc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("decoding the emitter output: %w", err)
	}
	if d.Emitter != "pyemit/1" || len(d.RawModule) == 0 {
		return nil, fmt.Errorf("emitter %q: this package reads pyemit/1", d.Emitter)
	}
	t, err := index(d.RawModule)
	if err != nil {
		return nil, fmt.Errorf("the module node: %w", err)
	}
	m, err := parseNode(t, 0, errs)
	if err != nil {
		return nil, fmt.Errorf("the module node: %w", err)
	}
	d.Module, d.errs = m, errs
	return &d, nil
}
