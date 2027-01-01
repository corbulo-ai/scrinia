package query

import (
	"cmp"
	"slices"
)

// Order sorts every list of s, so a Section has one text for one answer: every comparator compares every field,
// so two distinct items never tie and the order never follows the engine's.
func Order(s *Section) { s.sort() }

func (s *Section) sort() {
	slices.SortFunc(s.Nodes, func(a, b Node) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortStableFunc(s.Edges, CompareEdge)
	slices.Sort(s.Result)
	for i := range s.Breaks {
		slices.SortStableFunc(s.Breaks[i].Candidates, CompareEdge)
	}
	slices.SortFunc(s.Breaks, compareBreak)
	slices.SortFunc(s.Frontier, func(a, b Frontier) int {
		return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Handle, b.Handle), compareBool(a.Exact, b.Exact))
	})
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// CompareEdge is the order of an answer's edges: every field but the form, so two edges tie only where they are the same or
// where one rule states several forms of one operand (an argument that is a command line, or a command). Those keep the
// rule's order, which puts first what the operand is first of all: the sort is stable.
func CompareEdge(a, b Edge) int {
	// two operands of one operation are two edges between the same nodes, told apart by what sameEnds leaves out alone
	if c := sameEnds(a, b); c != 0 {
		return c
	}
	return cmp.Or(compareBool(a.HasSlot, b.HasSlot), cmp.Compare(a.Slot, b.Slot), compareBool(a.HasPart, b.HasPart), cmp.Compare(a.Part, b.Part),
		compareBool(a.Template, b.Template), compareBool(a.Creation, b.Creation), cmp.Compare(a.Crossed, b.Crossed),
		cmp.Compare(a.Exposure, b.Exposure), compareBool(a.Outside, b.Outside))
}

// sameEnds orders two edges by their nodes and what each is: two breaks are one where their candidates tie in it
// (SameBreak), whichever operand each names.
func sameEnds(a, b Edge) int {
	// the ends tell most edges apart: the rest is compared only where they do not (cmp.Or takes every comparison)
	if c := cmp.Compare(a.From, b.From); c != 0 {
		return c
	}
	if c := cmp.Compare(a.To, b.To); c != 0 {
		return c
	}
	return cmp.Or(cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Family, b.Family), cmp.Compare(a.EdgeKind, b.EdgeKind), compareBool(a.Against, b.Against),
		compareBool(a.Made, b.Made), cmp.Compare(a.Evidence, b.Evidence), cmp.Compare(a.Handle, b.Handle))
}

// compareBreak is the order of an answer's breaks. How many paths met one comes last: that depends on which fact the follow
// came to first, and the order of two breaks told apart by anything else may not.
func compareBreak(a, b Break) int {
	if c := cmp.Compare(a.At, b.At); c != 0 {
		return c
	}
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Reason, b.Reason),
		cmp.Compare(a.Detail, b.Detail), cmp.Compare(a.Far, b.Far), cmp.Compare(a.FarKey, b.FarKey), cmp.Compare(a.LinesLost, b.LinesLost),
		slices.CompareFunc(a.Candidates, b.Candidates, sameEnds), cmp.Compare(a.Paths, b.Paths))
}

// SameBreak reports whether a and b are one break: equal in every field.
func SameBreak(a, b Break) bool { return compareBreak(a, b) == 0 }

// BreakSet holds breaks once each, one as SameBreak tells them: a break is looked up only among the held breaks of
// its own key (every field compareBreak compares, the candidates as the text of their compared fields), so adding n
// breaks is linear in n. Looking each one up in the list of every break held so far was n squared: on a taint
// question's union of thousands of breaks it was more than half the run.
type BreakSet struct{ held map[breakKey][]Break }

type breakKey struct {
	at, kind, reason, detail, far, farKey string
	paths                                 int
	candidates                            string // every candidate's compared fields, each ended by a zero byte
}

// NewBreakSet is a set holding held.
func NewBreakSet(held []Break) *BreakSet {
	s := &BreakSet{held: make(map[breakKey][]Break, len(held))}
	for _, b := range held {
		s.Add(b)
	}
	return s
}

// Add holds b and reports whether it was not held yet.
func (s *BreakSet) Add(b Break) bool {
	k := keyOfBreak(b)
	if slices.ContainsFunc(s.held[k], func(x Break) bool { return SameBreak(x, b) }) {
		return false
	}
	s.held[k] = append(s.held[k], b)
	return true
}

func keyOfBreak(b Break) breakKey {
	var cands []byte
	for _, e := range b.Candidates { // the fields sameEnds compares, each ended so no two lists read alike by shifting
		for _, f := range []string{e.From, e.To, e.Kind, e.Family, e.EdgeKind, string(e.Evidence), e.Handle} {
			cands = append(append(cands, f...), 0)
		}
		cands = append(cands, boolByte(e.Against), boolByte(e.Made))
	}
	return breakKey{at: b.At, kind: b.Kind, reason: b.Reason, detail: b.Detail, far: b.Far, farKey: b.FarKey,
		paths: b.Paths, candidates: string(cands)}
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}
