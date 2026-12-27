package gql

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// claimRole begins the name of an effect role that says what an assertion claims of its operand (model.EffectClaim…),
// expectedRole is the role of the operand it is compared with, and toleranceRole begins those of the operand saying how far
// from it the claim lets the value be, the rest being what kind of number that is (none: a difference).
const (
	claimRole     = "EffectClaim"
	expectedRole  = "EffectExpected"
	toleranceRole = "EffectTolerance"
)

// claimsOf answers Op.claims for op node n: the claims its effect-operand edges state, in operand order. An assertion
// with none is one whose claim is not known (nil); any other operation has none.
func (e *Engine) claimsOf(ctx context.Context, n *query.Node) (any, error) {
	if !slices.Contains(attrs(n, "labels"), "Assert") {
		return []*obj{}, nil
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{n.Handle}, Family: "effect-operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	return claimRows(wrap(s), e.opRow), nil
}

// claimRows are the claims the effect-operand edges of an assertion's section w state; nil where none is stated.
func claimRows(w *section, row rowFunc) any {
	eds := slices.Clone(w.Edges)
	slices.SortStableFunc(eds, func(a, b query.Edge) int { return cmp.Compare(a.Slot, b.Slot) })
	var expected, tolerance *obj
	var by any
	for _, ed := range eds {
		v, ok := w.byID[ed.To]
		if !ok {
			continue
		}
		if ed.Form == expectedRole {
			expected = row(v, w)
		}
		if kind, ok := strings.CutPrefix(ed.Form, toleranceRole); ok {
			tolerance, by = row(v, w), cmp.Or(kind, "Difference")
		}
	}
	var out []*obj
	for _, ed := range eds {
		v, ok := w.byID[ed.To]
		kind, claims := strings.CutPrefix(ed.Form, claimRole)
		if !ok || !claims {
			continue
		}
		c := newObj("Claim")
		c.vals["claim"], c.vals["of"], c.vals["expected"] = kind, row(v, w), expected
		c.vals["tolerance"], c.vals["toleranceIs"] = tolerance, by
		out = append(out, c)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// claimedBy answers Op.claimedBy for op node n: the assertion calls its value reaches at an operand they
// claim something of, or compare that one with (the stored claimed-by question: reach, ended there).
func (e *Engine) claimedBy(ctx context.Context, n *query.Node) (any, error) {
	starts, err := e.valuesOf(ctx, n.Handle)
	if err != nil {
		return nil, err
	}
	q := wholeFlow(storedQuery("claimed-by"), "Op.claimedBy lists every assertion the value goes to")
	q["keepEnds"] = []string{"target"}
	s, err := queryStep(q, starts, true)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, recipe{s}, "Op", e.opRow)
	if err != nil || e.rn.rd.ClaimsRecorded(attr(n, "language")) {
		return o, err
	}
	o.vals["complete"] = false
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return append(e.gaps(o.page.sec), notRecorded("the generation does not record what the assertions of this language claim")), nil
	}
	return o, nil
}
