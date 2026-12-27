package memgraph

import "github.com/corbulo-ai/scrinia/internal/query"

// Narrowing narrows a question (ticket 1.12): nodes of these kinds (empty: any), reached over the edges of rules
// with these vias (empty: any), where this predicate holds (nil: any). No narrowing is a number.
type Narrowing struct {
	Kinds     []Kind
	Vias      []string
	Where     *NodePred
	WhereText string // the predicate as written, for the Section's filters
}

// admits reports whether node n passes the question's narrowing of node kinds and attributes.
func (r *run) admits(n uint32) bool {
	nw := &r.d.Narrow
	return (len(nw.Kinds) == 0 || in(nw.Kinds, r.gr.Kinds[n])) && (nw.Where == nil || r.holds(nw.Where, n))
}

// filtersOf is the Section form of question d's filters: its scope, the node kinds it reaches or is narrowed to,
// the edge kinds it follows (narrowed), its attribute predicate.
func filtersOf(d *Desc, testCode bool) query.Filters {
	f := query.Filters{Scope: scopeText(d.Scope), NodeKinds: []query.NodeKind{}, EdgeKinds: []string{}, Direction: d.Direction,
		TestCode: testCode, Where: d.Narrow.WhereText, Barrier: d.BarrierText}
	kinds := d.NodeKinds
	if len(d.Narrow.Kinds) > 0 {
		kinds = d.Narrow.Kinds
	}
	for _, k := range kinds {
		f.NodeKinds = append(f.NodeKinds, sectionKind[k])
	}
	cflow := false
	for _, ru := range d.Rules {
		if len(d.Narrow.Vias) == 0 || in(d.Narrow.Vias, ru.Via) {
			f.EdgeKinds = appendOnce(f.EdgeKinds, ru.Via)
		}
		cflow = cflow || ru.Fam == FamCflow || ru.Fam == FamCflowCall || ru.Fam == FamCflowRet ||
			ru.Fam == FamCflowValueCall || ru.Fam == FamCflowValueRet
	}
	if cflow {
		f.Scope += "; control flow: a callee's raise is followed as derive stores it (a raise with no stored route is a break), " +
			"a deferred call runs at its registration"
	}
	return f
}
