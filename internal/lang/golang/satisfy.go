package golang

import (
	"fmt"
	"go/build/constraint"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// constraintWork is the work budget of one file's satisfiability search (capacity.ConstraintWork, a fuse); tests
// lower it.
var constraintWork = uint64(capacity.Constant(capacity.ConstraintWork))

// tri is a three-valued truth: an atom not yet assigned is unknown.
type tri uint8

const (
	triUnknown tri = iota
	triFalse
	triTrue
)

// search is a satisfiability search over a constraint's atoms, charging its work.
type search struct {
	expr   constraint.Expr
	atoms  []string        // the atoms branched on, in order
	assign map[string]bool // the atoms assigned so far (forced or branched)
	work   uint64
	max    uint64
}

// tripped reports whether the search passed its budget.
func (s *search) tripped() bool { return s.work > s.max }

// eval is e under the partial assignment: an assigned atom has its value; an atom not branched on (one the leaf
// decides, such as an OS or architecture) and an unassigned one are unknown (Kleene logic: false only when false
// for every completion).
func (s *search) eval(e constraint.Expr) tri {
	s.work++
	switch e := e.(type) {
	case *constraint.TagExpr:
		if v, ok := s.assign[e.Tag]; ok {
			if v {
				return triTrue
			}
			return triFalse
		}
		return triUnknown
	case *constraint.NotExpr:
		switch s.eval(e.X) {
		case triTrue:
			return triFalse
		case triFalse:
			return triTrue
		}
		return triUnknown
	case *constraint.AndExpr:
		x := s.eval(e.X)
		if x == triFalse {
			return triFalse
		}
		y := s.eval(e.Y)
		switch {
		case y == triFalse:
			return triFalse
		case x == triTrue && y == triTrue:
			return triTrue
		}
		return triUnknown
	case *constraint.OrExpr:
		x := s.eval(e.X)
		if x == triTrue {
			return triTrue
		}
		y := s.eval(e.Y)
		switch {
		case y == triTrue:
			return triTrue
		case x == triFalse && y == triFalse:
			return triFalse
		}
		return triUnknown
	}
	return triUnknown
}

// forced assigns the branched atoms a top-level conjunct fixes: a positive atom is true and a negated one false in
// every satisfying assignment. It reports false when two conjuncts contradict.
func (s *search) forced(e constraint.Expr, branched map[string]bool) bool {
	s.work++
	switch e := e.(type) {
	case *constraint.AndExpr:
		return s.forced(e.X, branched) && s.forced(e.Y, branched)
	case *constraint.TagExpr:
		return s.fix(e.Tag, true, branched)
	case *constraint.NotExpr:
		if t, ok := e.X.(*constraint.TagExpr); ok {
			return s.fix(t.Tag, false, branched)
		}
	}
	return true
}

func (s *search) fix(tag string, v bool, branched map[string]bool) bool {
	if !branched[tag] {
		return true
	}
	if old, ok := s.assign[tag]; ok {
		return old == v
	}
	s.assign[tag] = v
	return true
}

// first finds the lexicographically first minimum-size set of the atoms (in their order) that are true in a
// satisfying assignment the leaf accepts: iterative deepening on the number of true atoms k = 0..n, atoms
// branching true first under a cardinality of exactly k, pruned where the partial evaluation is false. That is the
// first set an enumeration of subsets by size, then in lexicographic order of index sets, accepts. ok is false when
// none exists; the search stops when it passes its budget (s.tripped).
func (s *search) first(leaf func(set []string) bool) bool {
	branched := map[string]bool{}
	for _, a := range s.atoms {
		branched[a] = true
	}
	if !s.forced(s.expr, branched) {
		return false
	}
	minK := 0
	for _, a := range s.atoms {
		if s.assign[a] {
			minK++
		}
	}
	var open []string // the atoms the search branches on
	for _, a := range s.atoms {
		if _, ok := s.assign[a]; !ok {
			open = append(open, a)
		}
	}
	for k := minK; k <= minK+len(open) && !s.tripped(); k++ {
		if s.branch(open, 0, k-minK, leaf) {
			return true
		}
	}
	return false
}

// branch assigns open[i:] with exactly want of them true.
func (s *search) branch(open []string, i, want int, leaf func(set []string) bool) bool {
	s.work++
	if s.tripped() || want < 0 || len(open)-i < want || s.eval(s.expr) == triFalse {
		return false
	}
	if i == len(open) {
		var set []string
		for _, a := range s.atoms {
			if s.assign[a] {
				set = append(set, a)
			}
		}
		return leaf(set)
	}
	a := open[i]
	for _, v := range []bool{true, false} {
		s.assign[a] = v
		n := want
		if v {
			n--
		}
		if s.branch(open, i+1, n, leaf) {
			delete(s.assign, a)
			return true
		}
	}
	delete(s.assign, a)
	return false
}

// newSearch prepares the search over atoms of the constraint expr.
func newSearch(expr string, atoms []string) (*search, error) {
	e, err := constraint.Parse("//go:build " + expr)
	if err != nil {
		return nil, fmt.Errorf("parsing constraint %q: %w", expr, err)
	}
	return &search{expr: e, atoms: atoms, assign: map[string]bool{}, max: constraintWork}, nil
}
