package link

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// postingRun is the method-posting rows of one key: rows [lo, hi) of a range part (p nil: the key has no rows), and
// rows [glo, ghi) of the part holding its match key's generic run (g nil: none; genericPostingKey), the methods whose
// signatures name a type parameter, which an instance may have with the key's signature. absent is the reason a
// range part is missing (its range unit failed): its rows are unknown.
type postingRun struct {
	p        *model.MethodPostings
	lo, hi   int
	g        *model.MethodPostings
	glo, ghi int
	absent   model.Reason
}

// postingRef is one row of a posting part.
type postingRef struct {
	p *model.MethodPostings
	i int
}

// generic reports whether ref is a row of r's generic run.
func (r postingRun) generic(ref postingRef) bool {
	return r.g != nil && ref.p == r.g && ref.i >= r.glo && ref.i < r.ghi
}

// refs are the run's rows, its key's and its generic run's, merged in type order (package, name, owner).
func (r postingRun) refs() []postingRef {
	var a, b []postingRef
	if r.p != nil {
		for i := r.lo; i < r.hi; i++ {
			a = append(a, postingRef{r.p, i})
		}
	}
	if r.g != nil {
		for i := r.glo; i < r.ghi; i++ {
			b = append(b, postingRef{r.g, i})
		}
	}
	if len(b) == 0 {
		return a
	}
	out := make([]postingRef, 0, len(a)+len(b))
	for len(a) > 0 && len(b) > 0 {
		ap, at, ao := postingType(a[0].p, a[0].i)
		bp, bt, bo := postingType(b[0].p, b[0].i)
		if typeCmp(bp, bt, bo, ap, at, ao) < 0 {
			out, b = append(out, b[0]), b[1:]
		} else {
			out, a = append(out, a[0]), a[1:]
		}
	}
	return append(append(out, a...), b...)
}

// join intersects runs (each sorted by type package, name and owner) by a k-way merge: the types present in every
// run, in that order, with all their rows in each. It reads each row once at most,
// holds one cursor per run and adds every row it reads to *work, so its cost is the sum of the runs' sizes, whatever
// the repository's size.
func join(runs []postingRun, work *int64) []implementer {
	if len(runs) == 0 {
		return nil
	}
	refs := make([][]postingRef, len(runs))
	for k, r := range runs {
		if refs[k] = r.refs(); len(refs[k]) == 0 {
			return nil
		}
	}
	at := func(k, c int) (string, string, unitID) { return postingType(refs[k][c].p, refs[k][c].i) }
	cur := make([]int, len(runs))
	var out []implementer
	for {
		// The largest current type: every other cursor advances to it.
		mp, mt, mo := at(0, cur[0])
		for k := 1; k < len(runs); k++ {
			p, t, o := at(k, cur[k])
			if typeCmp(p, t, o, mp, mt, mo) > 0 {
				mp, mt, mo = p, t, o
			}
		}
		all := true
		for k := range runs {
			for {
				p, t, o := at(k, cur[k])
				c := typeCmp(p, t, o, mp, mt, mo)
				if c >= 0 {
					all = all && c == 0
					break
				}
				cur[k]++
				*work++
				if cur[k] == len(refs[k]) {
					return out
				}
			}
		}
		if !all {
			continue
		}
		im := implementer{pkg: mp, typ: mt, owner: mo, rows: make([][]int, len(runs))}
		end := false
		for k := range runs {
			for cur[k] < len(refs[k]) {
				p, t, o := at(k, cur[k])
				if typeCmp(p, t, o, mp, mt, mo) != 0 {
					break
				}
				im.rows[k] = append(im.rows[k], cur[k])
				im.ptr |= refs[k][cur[k]].p.Ptr[refs[k][cur[k]].i]
				cur[k]++
				*work++
			}
			end = end || cur[k] == len(refs[k])
		}
		out = append(out, im)
		if end {
			return out
		}
	}
}

// requestKeys are the methods (match and signature keys) whose postings node request q reads. A fallback node reads
// no posting: it stores the value-posting keys of its rule (fallbackPostings), never their rows.
func requestKeys(r *model.NodeRequests, q int) (methods []methodSig) {
	switch r.Kind[q] {
	case model.RequestInterface:
		sp := r.Methods[q]
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			methods = append(methods, methodSig{r.Strings.At(r.MMatch[m]), r.MSig[m]})
		}
	case model.RequestStructural:
		methods = append(methods, methodSig{r.Strings.At(r.Match[q]), r.Sig[q]})
	case model.RequestInvalid, model.RequestFallback, model.RequestCalled, model.RequestVirtual, model.RequestNominal,
		model.RequestNominalVirtual, model.RequestNominalSuper: // a virtual or nominal node reads hierarchy postings

	}
	return methods
}

// methodSig is a method's (match key, signature key): its posting run is its posting key's rows and its match key's
// generic run (methodRun).
type methodSig struct {
	match string
	sig   model.KeyHash
}

// keys are the posting keys of m's run.
func (m methodSig) keys() []model.KeyHash {
	return []model.KeyHash{postingKey(m.match, m.sig), genericPostingKey(m.match)}
}

// instantiable keeps of impls the implementers some instance of whose type has every method of the interface (ms,
// in run order): a method from a run's generic rows (a generic type's method, joined by its match key alone) is the
// interface's only when its signature pattern unifies with the interface method's signature tree, all of the type's
// methods under one substitution of its type parameters (sigUnify). An implementer left without a row of some
// method is no implementer. unproved reports a kept implementer whose substitution binds a constrained parameter.
// A tree that does not decode is an error: the stored rows are corrupt.
func instantiable(runs []postingRun, impls []implementer, ms []ifaceMethod) (out []implementer, unproved bool, err error) {
	trees := make([]*sigNode, len(ms))
	refs := make([][]postingRef, len(runs))
	for j := range runs {
		refs[j] = runs[j].refs()
	}
	concrete := func(j int) (*sigNode, error) {
		if trees[j] == nil {
			if ms[j].tree == "" {
				return nil, fmt.Errorf("%w: interface method %s without a signature tree", store.ErrCorrupt, ms[j].name)
			}
			t, err := decodeSigTree([]byte(ms[j].tree))
			if err != nil {
				return nil, err
			}
			trees[j] = t
		}
		return trees[j], nil
	}
	for _, im := range impls {
		b := &sigBinding{to: map[string]model.KeyHash{}}
		kept, ok := im, true
		kept.rows, kept.ptr = make([][]int, len(im.rows)), 0
		for j, rows := range im.rows {
			for _, x := range rows {
				r := refs[j][x]
				if runs[j].generic(r) {
					c, err := concrete(j)
					if err != nil {
						return nil, false, err
					}
					p, err := decodeSigTree([]byte(optAt(&r.p.Strings, r.p.Tree[r.i])))
					if err != nil {
						return nil, false, err
					}
					if !sigUnify(p, c, b) {
						continue
					}
				}
				kept.rows[j] = append(kept.rows[j], x)
				kept.ptr |= r.p.Ptr[r.i]
			}
			ok = ok && len(kept.rows[j]) > 0
		}
		if ok {
			out = append(out, kept)
			unproved = unproved || b.constrained
		}
	}
	return out, unproved, nil
}
