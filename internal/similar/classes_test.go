package similar

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func TestRender(t *testing.T) {
	ptr := slot{{s: "*"}, {s: "p.Msg", name: true}}
	tests := []struct {
		name string
		uses map[string]int
		want string
		uniq bool
	}{
		{"a type one member uses reads unique, its pointer kept", map[string]int{"p.Msg": 1}, "*unique", true},
		{"a type two members use keeps its name", map[string]int{"p.Msg": 2}, "*p.Msg", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, uniq := render(ptr, tt.uses)
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.uniq, uniq)
		})
	}
}

func TestArityKey(t *testing.T) {
	s := &sig{lang: 2, exported: true, params: []slot{{{s: "*"}}, {{s: "..."}, {s: "[]"}, {s: "*"}}, {{s: "*"}, {s: "?"}}},
		results: []string{"*"}}
	require.Equal(t, "l2|exported|(_,..._,_?)|(_)", arityKey(s))
	key, uniq := shapeKey(s, nil)
	require.Equal(t, "l2|exported|(*,...[]*,*?)|(*)", key)
	require.False(t, uniq)
}

func TestWithin(t *testing.T) {
	tests := []struct {
		d, at string
		want  bool
	}{
		{"a/b", "a/b", true},
		{"a/b/c", "a/b", true},
		{"a/bc", "a/b", false}, // a directory name's prefix is no parent
		{"a", "a/b", false},
		{"x", ".", true}, // the root's unit holds every directory below it
		{"x", "", true},
	}
	for _, tt := range tests {
		require.Equal(t, tt.want, within(tt.d, tt.at), "%s within %s", tt.d, tt.at)
	}
}

// TestGroup: a class has at least two members; an implementation or factory class at least two owners (its
// definition); a member is held once; classes come in (basis, key) order whatever order the candidates arrive in.
func TestGroup(t *testing.T) {
	c := func(b model.ClassBasis, key string, node uint32, owner string) cand {
		return cand{basis: b, key: key, node: node, op: model.NoIndex, owner: owner}
	}
	got := group([]cand{
		c(model.ClassImplementation, "Get k", 3, "a.T"),
		c(model.ClassImplementation, "Get k", 4, "a.T"), // one owner twice: no implementation class
		c(model.ClassReceiverSignature, "b.T k", 2, ""),
		c(model.ClassReceiverSignature, "a.T k", 1, ""),
		c(model.ClassReceiverSignature, "a.T k", 0, ""),
		c(model.ClassReceiverSignature, "a.T k", 0, ""), // a duplicate candidate is one member
		c(model.ClassFactory, "l1 With string", 5, "a.T"),
		c(model.ClassFactory, "l1 With string", 6, "b.T"),
	})
	var lines [][2]any
	for _, g := range got {
		var nodes []uint32
		for _, m := range g.members {
			nodes = append(nodes, m.node)
		}
		lines = append(lines, [2]any{g.basis.Name() + " " + g.key, nodes})
	}
	require.Equal(t, [][2]any{{"receiver-signature a.T k", []uint32{0, 1}}, {"factory l1 With string", []uint32{5, 6}}}, lines)
}

// TestBreaks: an unknown shape opens the classes of its scope only (its receiver's, its directory's, its name's), and
// an absence opens the receiver and directory classes whose directory it holds and every class spanning the
// generation.
func TestBreaks(t *testing.T) {
	recvA := &sig{node: 0, unit: 0, lang: 1, method: true, name: "Get", recv: "a.T", dir: "a"}
	fnB := &sig{node: 1, unit: 1, lang: 1, name: "F", dir: "b"}
	mk := func(b model.ClassBasis, s *sig) *class {
		return &class{basis: b, key: "k", members: []cand{{sig: s, unit: s.unit}, {sig: s, unit: s.unit}}}
	}
	classes := []*class{mk(model.ClassReceiverSignature, recvA), mk(model.ClassDirSignature, fnB), mk(model.ClassImplementation, recvA),
		{basis: model.ClassShapeReturn, key: "k", members: []cand{{unit: 1}, {unit: 1}}}}
	unknownGet := &sig{node: 7, lang: 1, method: true, name: "Get", recv: "a.T", dir: "a", why: model.ReasonMissingType}
	breaks(classes, []*sig{unknownGet}, nil, []Absence{{Unit: 1, Dir: "b", Reason: model.ReasonInternalFailure}})
	kinds := func(c *class) []string {
		var out []string
		for _, b := range c.breaks {
			out = append(out, b.kind.Name())
		}
		return out
	}
	require.Equal(t, []string{"shape_unknown"}, kinds(classes[0]), "receiver a.T: Get's unknown shape; b's absence is not in a")
	require.Equal(t, []string{"absent"}, kinds(classes[1]), "directory b: its unit's absence")
	require.Equal(t, []string{"absent", "shape_unknown"}, kinds(classes[2]), "implementation Get: the name's unknown shape, and every absence")
	require.Equal(t, []string{"absent"}, kinds(classes[3]), "an expression class spans the generation")
}

// TestBreaksUniqueAndReasons: a receiver class whose key holds unique has an absence in another directory in scope
// (it may hide a use of the type: review S1), a class without unique does not (control); two absences of one unit
// with two reasons are two breaks (review S6), one break per reason.
func TestBreaksUniqueAndReasons(t *testing.T) {
	recvA := &sig{node: 0, unit: 0, lang: 1, method: true, name: "Get", recv: "a.T", dir: "a"}
	mk := func(uniq bool) *class {
		return &class{basis: model.ClassReceiverSignature, key: "k", uniq: uniq, members: []cand{{sig: recvA}, {sig: recvA}}}
	}
	uniq, plain := mk(true), mk(false)
	breaks([]*class{uniq, plain}, nil, nil, []Absence{{Unit: 1, Dir: "c", Reason: model.ReasonInternalFailure},
		{Unit: 1, Dir: "c", Reason: model.ReasonMissingType}})
	var reasons []model.Reason
	for _, b := range uniq.breaks {
		require.Equal(t, model.SimilarityBreakAbsent, b.kind)
		reasons = append(reasons, b.reason)
	}
	require.ElementsMatch(t, []model.Reason{model.ReasonInternalFailure, model.ReasonMissingType}, reasons)
	require.Empty(t, plain.breaks, "control: c is outside a.T's directory")
}

// TestBreakListStoredOncePerScope: one directory holds 50 classes of two functions each and 40 functions whose
// shape is unknown. Each of the 40 may be a member of any class of its directory, so every class is open with the
// same 40 breaks. The record holds those 40 break rows once, every class naming them: not one copy per class
// (2,000 rows).
func TestBreakListStoredOncePerScope(t *testing.T) {
	const classes, unknown = 50, 40
	var sigs []sig
	node := uint32(0)
	for c := 0; c < classes; c++ {
		// class c: two functions of directory d taking c+1 ints
		params := make([]slot, c+1)
		for i := range params {
			params[i] = slot{{s: "int"}}
		}
		for m := 0; m < 2; m++ {
			sigs = append(sigs, sig{node: node, lang: 1, name: fmt.Sprintf("f%d_%d", c, m), dir: "d", params: params})
			node++
		}
	}
	first := node
	for u := 0; u < unknown; u++ {
		sigs = append(sigs, sig{node: node, lang: 1, name: fmt.Sprintf("u%d", u), dir: "d", why: model.ReasonMissingType})
		node++
	}
	r, _, err := assemble(int(node), sigs, nil, nil)
	require.NoError(t, err)
	require.Len(t, r.ClassBasis, classes)
	for i := range r.ClassBasis {
		require.Equal(t, model.ClassDirSignature, r.ClassBasis[i])
		require.Equal(t, model.CompletenessOpen, r.ClassCompl[i])
		sp := r.ClassBreak[i]
		require.Equal(t, uint32(unknown), sp.N, "class %d", i)
		for k := uint32(0); k < sp.N; k++ {
			require.Equal(t, model.SimilarityBreakShape, r.BreakKind[sp.Off+k])
			require.Equal(t, first+k, r.BreakNode[sp.Off+k], "class %d: its break %d stands at the unknown function", i, k)
			require.Equal(t, model.ReasonMissingType, r.BreakReason[sp.Off+k])
		}
	}
	require.Equal(t, unknown, len(r.BreakKind), "the directory's break list is stored once")
}

// TestSimilarityBreaks_linear: one directory of n classes of two functions each and n functions whose shape is
// unknown: every class has the directory's n breaks, and the run makes that list once, never once per class. The
// work grows by at most 2.5 per doubling of n (n² grows 4).
func TestSimilarityBreaks_linear(t *testing.T) {
	work := func(n int) int64 {
		var sigs []sig
		node := uint32(0)
		for c := 0; c < n; c++ {
			params := make([]slot, c+1)
			for i := range params {
				params[i] = slot{{s: "int"}}
			}
			for m := 0; m < 2; m++ {
				sigs = append(sigs, sig{node: node, lang: 1, name: fmt.Sprintf("f%d_%d", c, m), dir: "d", params: params})
				node++
			}
		}
		for u := 0; u < n; u++ {
			sigs = append(sigs, sig{node: node, lang: 1, name: fmt.Sprintf("u%d", u), dir: "d", why: model.ReasonMissingType})
			node++
		}
		_, w, err := assemble(int(node), sigs, nil, nil)
		require.NoError(t, err)
		return w
	}
	prev := work(16)
	for _, n := range []int{32, 64, 128} {
		w := work(n)
		require.LessOrEqual(t, float64(w)/float64(prev), 2.5, "n=%d: %d steps after %d", n, w, prev)
		prev = w
	}
}
