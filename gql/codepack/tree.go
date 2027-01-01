package codepack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
)

var loadSchema = sync.OnceValues(func() (*ast.Schema, error) {
	return gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
})

// node is one object of the answer, typed by the selection that asked it: its schema type, the field (and alias)
// it answers, the arguments the document passed there, its scalar fields by field name and its object fields in
// selection order.
type node struct {
	typ    string
	field  string // the schema field it answers ("" for the root)
	key    string // the alias it answers under (the field name when the document gives none)
	args   map[string]any
	parent *node
	index  int // its position in a list field's value; -1 for a field holding one object
	// scalars are its scalar fields by field name (an aliased scalar by alias too); a list of scalars is []any
	scalars map[string]any
	kids    []*node
	// null are the object fields the answer holds null for, by key
	null []string
	// dropped: the package shows nothing under it (a leaf helper callee: named on its call's line)
	dropped bool
	// selected are the object fields the document selects on it, by field name (an empty list answers no kid)
	selected []string
	// rowFields are the fields the document selects on a list's rows, which an empty list has none of to show
	rowFields []string
}

func (n *node) str(field string) string {
	if v, ok := n.scalars[field].(string); ok {
		return v
	}
	return ""
}

func (n *node) num(field string) (int, bool) {
	if v, ok := n.scalars[field].(json.Number); ok {
		i, err := v.Int64()
		return int(i), err == nil
	}
	return 0, false
}

func (n *node) boolean(field string) (value, ok bool) {
	v, ok := n.scalars[field].(bool)
	return v, ok
}

func (n *node) has(field string) bool { _, ok := n.scalars[field]; return ok }

func (n *node) strs(field string) []string {
	l, _ := n.scalars[field].([]any)
	out := make([]string, 0, len(l))
	for _, v := range l {
		out = append(out, fmt.Sprint(v))
	}
	return out
}

// child is the first object field named field (by schema field name).
func (n *node) child(field string) *node {
	for _, k := range n.kids {
		if k.field == field {
			return k
		}
	}
	return nil
}

func (n *node) children(field string) []*node {
	var out []*node
	for _, k := range n.kids {
		if k.field == field {
			out = append(out, k)
		}
	}
	return out
}

// answerError is one field error of the answer, with the path it nulled.
type answerError struct {
	Message string `json:"message"`
	Path    []any  `json:"path"`
}

// parse types answer by document's selection. A document that does not validate, or an answer whose data does not
// follow its selection, is an error: a package is only ever rendered from the answer of the document it names.
func parse(document string, answer []byte) (*node, []answerError, error) {
	schema, err := loadSchema()
	if err != nil {
		return nil, nil, fmt.Errorf("codepack: the schema: %w", err)
	}
	doc, errs := gql.LoadDocument(schema, document)
	if len(errs) > 0 {
		return nil, nil, fmt.Errorf("codepack: the document does not validate: %s", errs.Error())
	}
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []answerError   `json:"errors"`
	}
	dec := json.NewDecoder(bytes.NewReader(answer))
	if err := dec.Decode(&res); err != nil {
		return nil, nil, fmt.Errorf("codepack: reading the answer: %w", err)
	}
	if len(res.Data) == 0 || string(res.Data) == "null" {
		msgs := make([]string, len(res.Errors))
		for i, e := range res.Errors {
			msgs[i] = e.Message
		}
		return nil, nil, fmt.Errorf("codepack: the answer holds no data: %s", strings.Join(msgs, "; "))
	}
	var data map[string]any
	d := json.NewDecoder(bytes.NewReader(res.Data))
	d.UseNumber()
	if err := d.Decode(&data); err != nil {
		return nil, nil, fmt.Errorf("codepack: reading the answer's data: %w", err)
	}
	root := &node{typ: "Query", index: -1, scalars: map[string]any{}}
	if err := fill(schema, root, doc.Operations[0].SelectionSet, data); err != nil {
		return nil, nil, err
	}
	return root, res.Errors, nil
}

func fill(schema *ast.Schema, n *node, ss ast.SelectionSet, data map[string]any) error {
	if v, ok := data["assumedTotal"]; ok && n.typ == "Verdict" { // an answer has it unasked (gql: executor.object)
		n.scalars["assumedTotal"] = v
	}
	for _, f := range gql.Fields(ss) {
		key := f.Alias
		if key == "" {
			key = f.Name
		}
		if f.Name == "__typename" {
			continue
		}
		v, ok := data[key]
		if !ok {
			return fmt.Errorf("codepack: the answer holds no %s under %s: it is not this document's answer", key, n.typ)
		}
		if def := schema.Types[f.Definition.Type.Name()]; def == nil || def.IsLeafType() {
			n.scalars[f.Name] = v
			if key != f.Name {
				n.scalars[key] = v
			}
			continue
		}
		typ := f.Definition.Type.Name()
		args := f.ArgumentMap(nil)
		n.selected = append(n.selected, f.Name)
		if f.Name == "rows" {
			for _, r := range gql.Fields(f.SelectionSet) {
				n.rowFields = append(n.rowFields, r.Name)
			}
		}
		switch t := v.(type) {
		case nil:
			n.null = append(n.null, key)
		case map[string]any:
			k := &node{typ: typ, field: f.Name, key: key, args: args, parent: n, index: -1, scalars: map[string]any{}}
			if err := fill(schema, k, f.SelectionSet, t); err != nil {
				return err
			}
			n.kids = append(n.kids, k)
		case []any:
			for i, e := range t {
				m, ok := e.(map[string]any)
				if !ok {
					if e == nil {
						continue
					}
					return fmt.Errorf("codepack: %s.%s[%d] is no object", n.typ, key, i)
				}
				k := &node{typ: typ, field: f.Name, key: key, args: args, parent: n, index: i, scalars: map[string]any{}}
				if err := fill(schema, k, f.SelectionSet, m); err != nil {
					return err
				}
				n.kids = append(n.kids, k)
			}
		default:
			return fmt.Errorf("codepack: %s.%s is no object", n.typ, key)
		}
	}
	return nil
}

// path is where n sits in the answer, as the document names it ("at.rows[0].owner.callers").
func (n *node) path() string {
	var parts []string
	for x := n; x != nil && x.parent != nil; x = x.parent {
		p := x.key
		if x.index >= 0 {
			p += "[" + strconv.Itoa(x.index) + "]"
		}
		parts = append(parts, p)
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

// argString is a document argument as written in words ("argument: 0").
func argString(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s: %v", k, args[k])
	}
	return strings.Join(parts, ", ")
}

// isDropped reports whether n or a node holding it was dropped.
func (n *node) isDropped() bool {
	for x := n; x != nil; x = x.parent {
		if x.dropped {
			return true
		}
	}
	return false
}

// along are the nodes an answer path ("calls", 0, "callee", 0, "doc") passes, from n down, as far as the answer holds
// them.
func (n *node) along(path []any) []*node {
	var out []*node
	cur := n
	for i := 0; i < len(path); i++ {
		key, ok := path[i].(string)
		if !ok {
			return out
		}
		idx := -1
		if i+1 < len(path) {
			if f, ok := path[i+1].(float64); ok {
				idx, i = int(f), i+1
			}
		}
		var next *node
		for _, k := range cur.kids {
			if k.key == key && (k.index == idx || idx == -1) {
				next = k
				break
			}
		}
		if next == nil {
			return out
		}
		out = append(out, next)
		cur = next
	}
	return out
}
