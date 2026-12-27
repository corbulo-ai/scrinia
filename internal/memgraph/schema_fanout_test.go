package memgraph

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
)

// programWideDebt are the families declared ProgramWide: each stores, today, a set that grows with the program at a
// node that does not. The list only shrinks: the change fixing a family declares its class and removes
// it here. Each names its shape, from the null inventory's M rows.
var programWideDebt = map[graphaccess.Family]string{
	FamBinds:          "dispatch: bindsRowAt per candidate inside callFlowRows (M10)",
	FamCflowCall:      "dispatch: a call's flow rows per candidate (M10)",
	FamCflowRet:       "dispatch: a call's flow rows per candidate (M10)",
	FamCflowValueCall: "a hub's creations × calls through the creation-call rows (M14; the field join M13 is gone, FJ-1)",
	FamCflowValueRet:  "a hub's creations × calls through the creation-call rows (M14; the field join M13 is gone, FJ-1)",
	FamCflowInline:    "a hub's creations × calls through the creation-call rows (M14; the field join M13 is gone, FJ-1)",
	FamCreationCall:   "hubs: identity-shaped callables' creations × calls (M14, NL-16; the field join M13 is gone, FJ-1)",
	FamCalleeValue:    "per question; inherits the creation-call rows' hubs (M14)",
	FamNetwork:        "a client call × routes matched by suffix and name forms (M17)",
	FamPayload:        "an open DI key × every provider; publications × subscriptions by topic text (M1, M18)",
	FamEvent:          "a declaration-grain root × every instance (M26)",
	FamCellCaller:     "per question: an implementation × every call of every dispatch node naming it (M23)",
	FamCellSegment:    "per question: an implementation × every call of every dispatch node naming it (M23)",
	FamReadEntry:      "per question: an implementation × every call of every dispatch node naming it (M23)",
	FamCellWrites:     "per question: writes × readers with open anchors (M22)",
}

// TestFamilyFanoutDeclared: every family with pairs declares a fan-out class, and the families declared ProgramWide
// are exactly programWideDebt (a new one fails here; a fixed one is removed there).
func TestFamilyFanoutDeclared(t *testing.T) {
	t.Parallel()
	var undeclared, wide []string
	for f, d := range familyDecls {
		if len(d.Pairs) == 0 {
			continue
		}
		if !d.Fanout.Declared() {
			undeclared = append(undeclared, FamilyName(f))
		}
		if d.Fanout == ProgramWide {
			wide = append(wide, FamilyName(f))
		}
	}
	require.Empty(t, undeclared, "families declaring no fan-out class")
	var debt []string
	for f := range programWideDebt {
		debt = append(debt, FamilyName(f))
	}
	sort.Strings(wide)
	sort.Strings(debt)
	require.Equal(t, debt, wide, "the families declared ProgramWide are the stated debt")
}

// TestCheckFanout: CheckSchema's fan-out pass fails on a node of a Bounded family over its bound (made, Bounded(1): a
// value made two objects), and on an edge of a family declaring no class; a node at its bound passes.
func TestCheckFanout(t *testing.T) {
	t.Parallel()
	gr := &Graph{Kinds: []Kind{KindValue, KindObject, KindObject, KindValue}}
	gr.Fwd = Adj{Off: []uint32{0, 2, 2, 2, 3}, To: []uint32{1, 2, 1}, Fam: []graphaccess.Family{FamMade, FamMade, FamMade}}
	check := func(n, k uint32, d famDecl) []string {
		var got []string
		gr.checkFanout(n, k, d, func(key, _ string, _ ...any) { got = append(got, key) })
		return got
	}
	require.Equal(t, []string{"fanout bound made"}, check(0, 0, familyDecls[FamMade]))
	require.Empty(t, check(3, 2, familyDecls[FamMade]))
	undeclared := familyDecls[FamMade]
	undeclared.Fanout = Fanout{}
	require.Equal(t, []string{"fanout made"}, check(3, 2, undeclared))
}
