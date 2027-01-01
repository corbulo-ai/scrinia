package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestUnseenTurns: with a file that does not state its turns of one interface into another, what stands behind an interface of the program may stand
// behind a library's that asks for no more methods, and behind no other.
func TestUnseenTurns(t *testing.T) {
	set := func(names ...string) map[string]bool {
		out := map[string]bool{}
		for _, n := range names {
			out[n] = true
		}
		return out
	}
	o := &ownInterfaces{declared: map[string]*goInterface{
		"m.reader": {methods: []string{"Read", "Close"}}, "m.named": {methods: []string{"Name"}}, "m.given": {methods: []string{"Read"}}}}
	h := &turns{types: map[string]map[string]uint32{"m.reader": {"m.file": 1, "m.pipe": 2}, "m.named": {"m.file": 3}}, from: map[string]map[string]bool{}, built: map[string]bool{}}
	unseen := o.unseenTurns(h, map[string]uint32{"m.file.Read": 4}, map[string]map[string]bool{"io.Reader": set("Read"), "fs.FileInfo": set("Mode")})
	types, unknown := unseen("io.Reader", "Read", nil)
	require.Equal(t, []string{"m.file"}, types, "m.pipe has no such method itself")
	require.Equal(t, []string{"m.given"}, unknown, "nothing is known to stand behind it")
	types, unknown = unseen("fs.FileInfo", "Mode", nil)
	require.Empty(t, append(types, unknown...), "no interface of the program has the method")
	types, _ = unseen("io.Reader", "Read", []string{"m.file"})
	require.Empty(t, types, "it is known already")
}

// TestNoteInterfaces_turnsUnstated: one file outside tests that does not state its turns is enough for them not to be known.
func TestNoteInterfaces_turnsUnstated(t *testing.T) {
	for _, c := range []struct {
		name  string
		class model.CodeClass
		sem   model.UnitSemantics
		want  bool
	}{{"stated", model.CodeClassSource, model.UnitTurnsStated, false}, {"not stated", model.CodeClassSource, 0, true}, {"a test's", model.CodeClassTest, 0, false}} {
		t.Run(c.name, func(t *testing.T) {
			o := &ownInterfaces{}
			o.noteInterfaces("m", &model.FileFragment{Header: model.FileHeader{Class: c.class, Semantics: c.sem}, Strings: model.Strings{Bytes: []byte("m"), Spans: []model.Span{{N: 1}}}})
			require.Equal(t, c.want, o.turnsUnstated)
		})
	}
}

// TestNameBehind: the program's methods become candidates of the library's. A stored reach record that decides the rows as they were before (an index
// made by an older version) leaves them so: it decides none of the new ones, and the gap names the types.
func TestNameBehind(t *testing.T) {
	for _, c := range []struct {
		name     string
		recorded int
		named    bool
	}{{"no record yet", 0, true}, {"a record of the rows with the candidates", 3, true}, {"a record of the rows before", 2, false}} {
		t.Run(c.name, func(t *testing.T) {
			stored := &model.CallLayer{Nodes: model.CallLayerNodes{Unit: make([]uint32, 3)}, Fwd: model.CallLayerEdges{Off: []uint32{0, 1, 1, 2}, To: []uint32{1, 1},
				Kind: make([]model.EdgeKind, 2), Aux: make([]uint32, 2), Sites: make([]uint32, 2), Compl: make([]model.Completeness, 2)}}
			b := &behindMethod{iface: "lib.Reader", own: []behindType{{typ: "m.file", method: 2}}}
			gr := &Graph{cl: stored, behind: map[uint32]*behindMethod{1: b}, candUntyped: map[[2]uint32]bool{}}
			gr.nameBehind(c.recorded)
			require.Equal(t, c.named, b.named)
			require.Equal(t, []uint32{1, 1}, stored.Fwd.To, "the generation's own rows are not written")
			if c.named {
				require.Equal(t, []uint32{0, 1, 2, 3}, gr.cl.Fwd.Off)
				require.Equal(t, []uint32{1, 2, 1}, gr.cl.Fwd.To)
				require.Empty(t, b.gap())
			} else {
				require.Same(t, stored, gr.cl)
				require.Contains(t, b.gap(), "m.file")
			}
		})
	}
}

// TestPrinted_text: a call of a file that was read before what calls print was kept says so, and is not told to print nothing.
func TestPrinted_text(t *testing.T) {
	var none *printed
	require.False(t, none.unknown())
	require.False(t, (&printed{own: []uint32{1}}).unknown(), "all of it is known")
	require.True(t, (&printed{before: true}).unknown())
	require.Contains(t, (&printed{before: true}).text(), "this index was made before")
	require.Contains(t, (&printed{open: []string{"error"}}).text(), "is not known: error")
}
