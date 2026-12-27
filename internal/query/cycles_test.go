package query

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCycles_ImportsInOneUnit: over imports, files of one unit that import one another are one cycle of that unit
// (member edges to its files and its unit); a pair of files of two units importing one another is no cycle of
// files (the unit edges answer that); a file whose imports are not recorded breaks the answer at its unit
// (not_modelled, NotBuilt), never "no cycle".
func TestCycles_ImportsInOneUnit(t *testing.T) {
	agg := func() *Section {
		return &Section{Query: Query{Ask: AskAggregate, Generation: "g", Aggregate: &AggregateSpec{Table: AggEdges}},
			Complete: true, Nodes: []Node{}, Edges: []Edge{}, Result: []string{}, Breaks: []Break{}, Frontier: []Frontier{}}
	}
	file := func(id string, attrs ...Attr) Node {
		return Node{ID: id, Kind: "file", Name: id + ".py", Attrs: append([]Attr{{Name: attrFileClass, Value: "Source"}}, attrs...)}
	}
	files := func(nodes []Node, edges [][3]string) *Section {
		s := &Section{Query: Query{Ask: "follow", Generation: "g"}, Complete: true, Nodes: append(nodes, Node{ID: "u1", Kind: "unit", Name: "u1"},
			Node{ID: "u2", Kind: "unit", Name: "u2"}), Breaks: []Break{}, Frontier: []Frontier{}}
		for _, e := range edges {
			s.Edges = append(s.Edges, Edge{From: e[0], To: e[1], Kind: e[2], Family: e[2], Evidence: Exact})
		}
		return s
	}
	inUnit := [][3]string{{"a", "u1", familyInUnit}, {"b", "u1", familyInUnit}, {"c", "u1", familyInUnit}, {"d", "u2", familyInUnit}}
	spec := CycleSpec{Imports: true, Classes: []string{"Source"}}
	for _, tt := range []struct {
		name     string
		files    *Section
		complete bool
		cycles   [][]string // each cycle's member edges' targets, in the answer's order
		breakAt  []string
	}{
		{name: "a and b import one another", files: files([]Node{file("a"), file("b"), file("c"), file("d")},
			append(inUnit, [3]string{"a", "b", familyFileImport}, [3]string{"b", "a", familyFileImport}, [3]string{"c", "a", familyFileImport})),
			complete: true, cycles: [][]string{{"a", "b", "u1"}}},
		{name: "files of two units", files: files([]Node{file("a"), file("b"), file("c"), file("d")},
			append(inUnit, [3]string{"a", "d", familyFileImport}, [3]string{"d", "a", familyFileImport})),
			complete: true},
		{name: "imports not recorded", files: files([]Node{file("a", Attr{Name: attrImportsUnrecorded, Value: "1"}), file("b"), file("c"), file("d")},
			inUnit), complete: false, breakAt: []string{"u1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, err := Cycles(agg(), tt.files, spec)
			require.NoError(t, err)
			require.Equal(t, tt.complete, out.Complete)
			var at []string
			for _, b := range out.Breaks {
				require.Equal(t, "not_modelled", b.Kind)
				require.Equal(t, "NotBuilt", b.Reason)
				at = append(at, b.At)
			}
			require.Equal(t, tt.breakAt, at)
			var got [][]string
			for _, id := range out.Result {
				var members []string
				for _, e := range out.Edges {
					if e.From == id && e.Family == FamilyMember {
						members = append(members, e.To)
					}
				}
				got = append(got, members)
			}
			require.Equal(t, tt.cycles, got)
		})
	}
	_, err := Cycles(agg(), nil, spec)
	require.Error(t, err, "cycles over imports without the files' answer")
}
