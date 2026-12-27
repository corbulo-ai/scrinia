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
	slices.SortFunc(s.Edges, CompareEdge)
	slices.Sort(s.Result)
	for i := range s.Breaks {
		slices.SortFunc(s.Breaks[i].Candidates, CompareEdge)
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

// CompareEdge is the order of an answer's edges.
func CompareEdge(a, b Edge) int {
	return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind),
		cmp.Compare(a.Family, b.Family), cmp.Compare(a.EdgeKind, b.EdgeKind), compareBool(a.Against, b.Against),
		compareBool(a.Made, b.Made), cmp.Compare(a.Evidence, b.Evidence), cmp.Compare(a.Handle, b.Handle))
}

func compareBreak(a, b Break) int {
	return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Reason, b.Reason),
		cmp.Compare(a.Detail, b.Detail), cmp.Compare(a.Paths, b.Paths), cmp.Compare(a.Far, b.Far),
		cmp.Compare(a.FarKey, b.FarKey), slices.CompareFunc(a.Candidates, b.Candidates, CompareEdge))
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
	for _, e := range b.Candidates { // the fields CompareEdge compares, each ended so no two lists read alike by shifting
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
