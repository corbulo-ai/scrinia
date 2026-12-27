package link

import (
	"sort"
)

// partials are the types that may implement the interface of runs without being in every run: a type whose method
// set may hold methods it does not list (MethodPostings.Open) and holds at least one of the interface's — the
// missing ones may be the unlisted ones. A type holding none of them is no partial implementer (its unknown methods
// are not every interface's). impls are the join's types (in every run: implementers whatever they hide). Ordered
// by type package, name and owner, no rows where absent.
func partials(runs []postingRun, impls []implementer, work *int64) []implementer {
	type id struct {
		pkg, typ string
		owner    unitID
	}
	full := map[id]bool{}
	for _, im := range impls {
		*work++
		full[id{im.pkg, im.typ, im.owner}] = true
	}
	at := map[id]int{}
	var out []implementer
	for k, r := range runs {
		refs := r.refs()
		for x, rf := range refs {
			*work++
			if rf.p.Open[rf.i] == 0 {
				continue
			}
			pkg, typ, owner := postingType(rf.p, rf.i)
			ix := id{pkg, typ, owner}
			if full[ix] {
				continue
			}
			j, ok := at[ix]
			if !ok {
				j = len(out)
				at[ix] = j
				out = append(out, implementer{pkg: pkg, typ: typ, owner: owner, rows: make([][]int, len(runs)), open: 1,
					decl: rf.p.TypeDecl[rf.i], tkey: rf.p.TypeKey[rf.i]})
			}
			out[j].rows[k] = append(out[j].rows[k], x)
			out[j].ptr |= rf.p.Ptr[rf.i]
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return typeCmp(a.pkg, a.typ, a.owner, b.pkg, b.typ, b.owner) < 0
	})
	return out
}
