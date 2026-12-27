package derive

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Presence conditions of never-returning callees. A call names its callee by call key, without the
// presence condition, and the body holding the call is stored once for every configuration that compiles it. So a
// call cuts control flow only where the declaration it binds in the unit's view is present under every
// configuration that compiles the caller: when the callee's condition is implied by the caller's. Otherwise another
// declaration of the same key (or none) may be the one bound, and the call's status is unknown (Open, with
// ReasonBuildModeDependent): it cuts nothing.
//
// A condition is held as its conjuncts: the key (a StableKey naming only the condition) of each operand of its
// top-level conjunction, or of the condition itself when it is not a conjunction; none when there is no condition. The callee's condition is implied
// when each of its conjuncts is one of the caller's. That test is sound for any meaning the language gives the
// atoms, and it is incomplete (a caller under a implies a callee under a || b, which the test does not see): what it
// cannot prove stays Open, never a cut.

// Conds are the presence conditions of never-returning callees by call key, as conjuncts (sorted); a key it does not
// hold has no condition.
type Conds map[model.KeyHash][]model.KeyHash

// conjuncts is the conjunct form of condition ix of a fragment's condition table.
func conjuncts(c *model.Conds, s *model.Strings, ix model.CondIx) ([]model.KeyHash, error) {
	var out []model.KeyHash
	var walk func(ix model.CondIx) error
	walk = func(ix model.CondIx) error {
		switch {
		case ix == model.NoCond || c.Op[ix] == model.CondTrue:
		case c.Op[ix] == model.CondAnd:
			a := c.Args[ix]
			for _, ch := range c.Children[a.Off : a.Off+a.N] {
				if err := walk(ch); err != nil {
					return err
				}
			}
		default:
			cond, err := model.CanonicalCond(c, s, ix)
			if err != nil {
				return err
			}
			out = append(out, model.StableKey{Cond: cond}.Hash())
		}
		return nil
	}
	if err := walk(ix); err != nil {
		return nil, err
	}
	return normalConj(out), nil
}

// declConjuncts is the conjunct form of the presence condition of declaration d of fragment f: its file's and its
// own.
func declConjuncts(f *model.FileFragment, d model.DeclIx) ([]model.KeyHash, error) {
	file, err := conjuncts(&f.Conds, &f.Strings, f.Header.Cond)
	if err != nil {
		return nil, err
	}
	own, err := conjuncts(&f.Conds, &f.Strings, f.Decls.Cond[d])
	if err != nil {
		return nil, err
	}
	return normalConj(append(file, own...)), nil
}

// normalConj sorts a conjunct list and drops repeats.
func normalConj(cs []model.KeyHash) []model.KeyHash {
	sort.Slice(cs, func(i, j int) bool { return bytes.Compare(cs[i][:], cs[j][:]) < 0 })
	out := cs[:0]
	for i, c := range cs {
		if i == 0 || c != cs[i-1] {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// implies reports whether a caller under conjuncts caller always has the callee's declaration present: every
// conjunct of callee is one of caller's (both sorted).
func implies(caller, callee []model.KeyHash) bool {
	i := 0
	for _, c := range callee {
		for i < len(caller) && bytes.Compare(caller[i][:], c[:]) < 0 {
			i++
		}
		if i == len(caller) || caller[i] != c {
			return false
		}
	}
	return true
}

// unionConj is the conjuncts of both conditions: a callee several declarations share is implied only when all are.
func unionConj(a, b []model.KeyHash) []model.KeyHash {
	return normalConj(append(append([]model.KeyHash(nil), a...), b...))
}

// conjSpans appends conjunct lists as spans of one pool (the stored form).
func conjSpans(spans []model.Span, pool, cs []model.KeyHash) ([]model.Span, []model.KeyHash) {
	spans = append(spans, model.Span{Off: uint32(len(pool)), N: uint32(len(cs))})
	return spans, append(pool, cs...)
}

// conjAt is the conjunct list of a span of a pool (nil when empty).
func conjAt(sp model.Span, pool []model.KeyHash) []model.KeyHash {
	if sp.N == 0 {
		return nil
	}
	return append([]model.KeyHash(nil), pool[sp.Off:sp.Off+sp.N]...)
}
