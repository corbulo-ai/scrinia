package python

import (
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The method resolution order (MRO) of a class: Python's C3 linearisation of its bases (Python documentation, "The
// Python 2.3 Method Resolution Order"; Objects/typeobject.c mro_implementation), computed by model.Linearise.
//
// A base the unit cannot fix is a node of unknown bases: a library class the run does not read (its dotted path), a
// base the source computes (an expression), or the bases of a class stating keywords (a metaclass, which may give
// the class an MRO of its own). The linearisation is then known only up to the first class whose place an unknown
// base's own linearisation could change (model.Linearise's known part), where a library class not read never holds a
// class of the repository: library code names no repository class.

// mroNode is one node of a linearisation: a class of the unit (or of a library module read), or an unknown base.
type mroNode struct {
	class   *class
	unknown string // the unknown base's identity: "lib:" and its dotted path, or "?" and the class and position stating it
	lib     bool   // the unknown base is a library class not read
}

// mroResult is a class's MRO as far as it is known (lin: the classes of its known part, the class first) and whether
// that part is the whole MRO (known: every base of the hierarchy is fixed and C3 merges them).
type mroResult struct {
	lin   []*class
	known bool
}

// mro is class qn's MRO as far as it is known (the file's comment above); a class the unit does not have has none.
func (u *unit) mro(qn string) (lin []*class, known bool) {
	if r, ok := u.mros[qn]; ok {
		return r.lin, r.known
	}
	c := u.class(qn)
	if c == nil {
		return nil, false
	}
	r := u.linearise(c)
	if u.mros == nil {
		u.mros = map[string]mroResult{}
	}
	u.mros[qn] = r
	return r.lin, r.known
}

// mroBases are class c's bases as MRO nodes, in declaration order.
func (u *unit) mroBases(c *class) []mroNode {
	if len(c.node.List("keywords")) > 0 {
		return []mroNode{{unknown: "?" + c.qn + "#keywords"}} // a metaclass may give the class an MRO of its own
	}
	var out []mroNode
	for i, b := range c.bases {
		if bc := u.class(b); bc != nil {
			out = append(out, mroNode{class: bc})
			continue
		}
		if slices.Contains(c.libBases, b) { // a library class the run does not read
			out = append(out, mroNode{unknown: "lib:" + b, lib: true})
			continue
		}
		out = append(out, mroNode{unknown: "?" + c.qn + "#" + strconv.Itoa(i)})
	}
	return out
}

// linearise computes class c's MRO as far as it is known (mro): a class C3 refuses (Python raises TypeError) has its
// own definitions only.
func (u *unit) linearise(c *class) mroResult {
	lin, known, ok := model.Linearise(mroNode{class: c},
		func(n mroNode) []mroNode { return u.mroBases(n.class) },
		func(n mroNode) bool { return n.class != nil },
		func(x, n mroNode) bool { return !x.lib || n.class.mod.lib != nil }) // a library class holds no repository class
	if !ok {
		return mroResult{lin: []*class{c}}
	}
	out := make([]*class, known)
	for i, n := range lin[:known] {
		out[i] = n.class
	}
	return mroResult{lin: out, known: known == len(lin)}
}
