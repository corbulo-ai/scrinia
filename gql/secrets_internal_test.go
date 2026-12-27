package gql

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestStoresRead: where a value that may be a key is stored, its use is known only where the index holds every reader of each of
// the fields. It does not where a reader's unit failed, where code outside the checkout reads the field, or where it says nothing
// of the field's readers (a library's field).
func TestStoresRead(t *testing.T) {
	t.Parallel()
	field := func(id string, readers ...string) query.Node {
		n := query.Node{ID: id, Kind: "decl"}
		for _, r := range readers {
			n.Attrs = append(n.Attrs, query.Attr{Name: "readers", Value: r})
		}
		return n
	}
	for name, c := range map[string]struct {
		fields []query.Node
		want   bool
	}{
		"every reader held":      {[]query.Node{field("f", "Closed")}, true},
		"two fields, both held":  {[]query.Node{field("f", "Closed"), field("g", "Closed")}, true},
		"one of two not held":    {[]query.Node{field("f", "Closed"), field("g", "OutsideCode")}, false},
		"a reader's unit failed": {[]query.Node{field("f", "InternalFailure")}, false},
		"nothing said":           {[]query.Node{field("f")}, false},
		"no store":               {nil, false},
	} {
		s := &query.Section{Nodes: []query.Node{{ID: "key", Kind: "value"}}}
		for _, f := range c.fields {
			write := query.Node{ID: "write " + f.ID, Kind: "value", Attrs: []query.Attr{{Name: "op", Value: "FieldWrite"}}}
			s.Nodes = append(s.Nodes, write, f)
			s.Edges = append(s.Edges, query.Edge{From: "key", To: write.ID, Family: "operand", Form: "RoleStored"},
				query.Edge{From: write.ID, To: f.ID, Family: "link"})
		}
		require.Equal(t, c.want, storesRead(wrap(s)), name)
	}
}

// TestEndsFollowed: a place the value comes to that the trace has no rule to go on from is not known, whatever the place is.
func TestEndsFollowed(t *testing.T) {
	t.Parallel()
	node := func(id string, kind query.NodeKind, end ...string) query.Node {
		n := query.Node{ID: id, Handle: "handle " + id, Kind: kind}
		for _, e := range end {
			n.Attrs = append(n.Attrs, query.Attr{Name: "end", Value: e})
		}
		return n
	}
	for name, c := range map[string]struct {
		last  query.Node // where the way from the key ends
		reads []string   // all the reads of the declaration it is written to; nil: it is written to none
		brk   bool
		want  bool
	}{
		"a named end":                               {last: node("last", query.NodeValue, "discarded"), want: true},
		"a break":                                   {last: node("last", query.NodeValue), brk: true, want: true},
		"a value nothing goes on from":              {last: node("last", query.NodeValue)},
		"an object nothing goes on from":            {last: node("last", "object")},
		"memory nothing goes on from":               {last: node("last", "memory")},
		"a kind of place no rule has heard of":      {last: node("last", "shelf"), reads: []string{}},
		"a field nothing reads":                     {last: node("last", query.NodeField, "discarded"), reads: []string{}, want: true},
		"a field whose read is met":                 {last: node("last", query.NodeField), reads: []string{"read"}, want: true},
		"a field one read of which is not met":      {last: node("last", query.NodeField), reads: []string{"read", "other"}},
		"one that says it is discarded and is read": {last: node("last", query.NodeField, "discarded"), reads: []string{"other"}},
		"a package variable's read not met":         {last: node("last", query.NodeGlobal), reads: []string{"other"}},
		"an object held in a field that is read":    {last: node("last", "object"), reads: []string{"other"}},
		"an object held in a field, its read met":   {last: node("last", "object"), reads: []string{"read"}, want: true},
	} {
		way := &query.Section{Nodes: []query.Node{node("key", query.NodeValue), node("read", query.NodeValue, "called"), c.last},
			Edges: []query.Edge{{From: "key", To: "last"}, {From: "key", To: "read"}}}
		if c.brk {
			way.Breaks = []query.Break{{At: "last", Kind: "open_dispatch"}}
		}
		var reads *section
		if c.reads != nil {
			s := &query.Section{}
			for _, r := range c.reads {
				s.Nodes, s.Result = append(s.Nodes, node(r, query.NodeValue)), append(s.Result, r)
			}
			reads = wrap(s)
		}
		require.Equal(t, c.want, endsFollowed(wrap(way), reads), name)
	}
}

// TestSource_environmentFile: an answer shows no line of an environment file, and shows its neighbour's.
func TestSource_environmentFile(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".env", ".env.local", "prod.env", "env.go"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("MODE=opensesame\n"), 0o600))
	}
	e := &Engine{cfg: Config{Checkout: dir}, src: map[string][]string{}}
	for _, name := range []string{".env", ".env.local", "prod.env"} {
		require.Empty(t, e.source(name, 1), name)
	}
	require.Equal(t, "MODE=opensesame", e.source("env.go", 1))
}
