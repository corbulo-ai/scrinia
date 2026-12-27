package link

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// rowHash accumulates a canonical digest of rows: strings and unit identities by value, never by table row.
type rowHash struct{ b []byte }

func (h *rowHash) str(s string) {
	h.b = binary.LittleEndian.AppendUint32(h.b, uint32(len(s)))
	h.b = append(h.b, s...)
}
func (h *rowHash) key(k model.KeyHash) { h.b = append(h.b, k[:]...) }
func (h *rowHash) u32(v uint32)        { h.b = binary.LittleEndian.AppendUint32(h.b, v) }
func (h *rowHash) unit(id unitID) {
	h.str(id.path)
	h.str(id.config)
	h.str(id.variant)
	h.str(id.dir)
	h.b = append(h.b, byte(id.kind))
}
func (h *rowHash) sum() model.KeyHash {
	s := sha256.Sum256(h.b)
	var k model.KeyHash
	copy(k[:], s[:])
	return k
}

// methodUnit is the identity of unit row r of a method-posting table; NoIndex is the zero identity.
func methodUnit(p *model.MethodPostings, r uint32) unitID {
	if r == model.NoIndex {
		return unitID{}
	}
	return unitAt(&p.Units, &p.Strings, r)
}

// rowsDigest is the digest of rows [lo, hi) of structure s of portion view v: what a nodes unit's key holds of a
// key's run in a range part, and, one row at a time, what a portion's cumulative digests sum.
func rowsDigest(v *portionView, s structure, lo, hi int) model.KeyHash {
	h := &rowHash{}
	for i := lo; i < hi; i++ {
		switch s {
		case structMethods:
			p := v.methods
			h.key(p.Key[i])
			h.str(p.Strings.At(p.Match[i]))
			h.key(p.Sig[i])
			h.unit(methodUnit(p, p.Owner[i]))
			h.str(p.Strings.At(p.Pkg[i]))
			h.str(p.Strings.At(p.Type[i]))
			h.unit(methodUnit(p, p.Unit[i]))
			h.key(p.Decl[i])
			h.key(p.TypeDecl[i])
			h.str(optAt(&p.Strings, p.Recv[i]))
			h.str(optAt(&p.Strings, p.Name[i]))
			h.b = append(h.b, p.Ptr[i], p.Open[i])
			h.str(optAt(&p.Strings, p.Tree[i]))
		case structValues:
			p := v.values
			h.key(p.Sig[i])
			h.unit(unitAt(&p.Units, &p.Strings, p.Unit[i]))
			h.key(p.Key[i])
		case structRequests:
			p := v.reqs
			h.key(p.Key[i])
			h.b = append(h.b, byte(p.Kind[i]), byte(p.Compl[i]), byte(p.Reason[i]))
			for _, x := range []model.StrIx{p.Pkg[i], p.Type[i], p.Name[i], p.Match[i]} {
				h.str(optAt(&p.Strings, x))
			}
			h.key(p.Sig[i])
			h.key(p.Class[i])
			h.b = append(h.b, p.Structural[i])
			h.key(p.Target[i])
			h.b = append(h.b, byte(p.Basis[i]))
			h.u32(p.Arity[i])
			sp := p.Methods[i]
			h.u32(sp.N)
			h.str(optAt(&p.Strings, p.Seal[i]))
			for m := sp.Off; m < sp.Off+sp.N; m++ {
				h.str(p.Strings.At(p.MName[m]))
				h.str(p.Strings.At(p.MMatch[m]))
				h.key(p.MSig[m])
				h.str(optAt(&p.Strings, p.MTree[m]))
			}
		case structIndex:
			h.key(v.keys.Key[i])
			h.b = append(h.b, v.keys.Kind[i])
		case structLayouts:
			p := v.layouts
			h.key(p.Type[i])
			h.key(p.Member[i])
			h.b = append(h.b, byte(p.Reason[i]))
		case structConsts:
			p := v.consts
			h.key(p.Type[i])
			h.unit(unitAt(&p.Units, &p.Strings, p.Unit[i]))
			h.key(p.Const[i])
			h.b = append(h.b, byte(p.Kind[i]), byte(p.Compl[i]), byte(p.Reason[i]))
		case structHierarchy:
			p := v.hier
			h.key(p.Key[i])
			h.b = append(h.b, byte(p.Kind[i]), p.NoBody[i], p.Hides[i], byte(p.Reason[i]))
			h.unit(unitAt(&p.Units, &p.Strings, p.Unit[i]))
			h.key(p.Sub[i])
			h.key(p.Owner[i])
			h.b = binary.LittleEndian.AppendUint32(h.b, p.Order[i])
			h.key(p.TypeKey[i])
		case structCount:
		}
	}
	return h.sum()
}

// mergeMethods merges the method-posting rows of range r: rows of one key by the type's package and name, then
// owner in canonical order (portion order is canonical unit order).
func mergeMethods(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.MethodPostings {
	out := &model.MethodPostings{}
	in := model.NewInterner(&out.Strings)
	ut := newUnitTable(&out.Units, in)
	tie := func(ap, ar, bp, br int) bool {
		a, b := vs[ap].methods, vs[bp].methods
		if x, y := a.Strings.At(a.Pkg[ar]), b.Strings.At(b.Pkg[br]); x != y {
			return x < y
		}
		if x, y := a.Strings.At(a.Type[ar]), b.Strings.At(b.Type[br]); x != y {
			return x < y
		}
		return ap < bp
	}
	store.MergeRange(keys, r, tie, func(pi, i int) {
		p := vs[pi].methods
		unit := model.NoIndex
		if p.Unit[i] != model.NoIndex {
			unit = ut.row(methodUnit(p, p.Unit[i]))
		}
		out.Key, out.Match, out.Sig = append(out.Key, p.Key[i]), append(out.Match, in.Intern(p.Strings.At(p.Match[i]))), append(out.Sig, p.Sig[i])
		out.Owner, out.Pkg = append(out.Owner, ut.row(methodUnit(p, p.Owner[i]))), append(out.Pkg, in.Intern(p.Strings.At(p.Pkg[i])))
		out.Type, out.Unit, out.Decl = append(out.Type, in.Intern(p.Strings.At(p.Type[i]))), append(out.Unit, unit), append(out.Decl, p.Decl[i])
		out.TypeKey, out.TypeDecl = append(out.TypeKey, p.TypeKey[i]), append(out.TypeDecl, p.TypeDecl[i])
		out.Recv, out.Name = append(out.Recv, optStr(in, optAt(&p.Strings, p.Recv[i]))), append(out.Name, optStr(in, optAt(&p.Strings, p.Name[i])))
		out.Ptr, out.Open = append(out.Ptr, p.Ptr[i]), append(out.Open, p.Open[i])
		out.Tree = append(out.Tree, optStr(in, optAt(&p.Strings, p.Tree[i])))
	})
	return out
}

// mergeValues merges the value-posting rows of range r, each (signature, callable key) once: the first in canonical
// unit order.
func mergeValues(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.ValuePostings {
	out := &model.ValuePostings{}
	in := model.NewInterner(&out.Strings)
	ut := newUnitTable(&out.Units, in)
	id := func(pi, i int) unitID { p := vs[pi].values; return unitAt(&p.Units, &p.Strings, p.Unit[i]) }
	tie := func(ap, ar, bp, br int) bool {
		a, b := id(ap, ar), id(bp, br)
		if idLess(a, b) || idLess(b, a) {
			return idLess(a, b)
		}
		ka, kb := vs[ap].values.Key[ar], vs[bp].values.Key[br]
		if ka != kb {
			return string(ka[:]) < string(kb[:])
		}
		return ap < bp
	}
	seen := map[model.KeyHash]bool{} // callable keys of the current signature
	store.MergeRange(keys, r, tie, func(pi, i int) {
		p := vs[pi].values
		if n := len(out.Sig); n == 0 || out.Sig[n-1] != p.Sig[i] {
			clear(seen)
		}
		if seen[p.Key[i]] {
			return
		}
		seen[p.Key[i]] = true
		out.Sig, out.Unit, out.Key = append(out.Sig, p.Sig[i]), append(out.Unit, ut.row(id(pi, i))), append(out.Key, p.Key[i])
	})
	return out
}

// mergeRequests merges the node requests of range r, each key once: the first portion's in canonical unit order.
func mergeRequests(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.NodeRequests {
	out := &model.NodeRequests{}
	in := model.NewInterner(&out.Strings)
	store.MergeRange(keys, r, nil, func(pi, i int) {
		p := vs[pi].reqs
		if n := len(out.Key); n > 0 && out.Key[n-1] == p.Key[i] {
			return
		}
		s := func(x model.StrIx) model.StrIx { return optStr(in, optAt(&p.Strings, x)) }
		out.Key, out.Kind = append(out.Key, p.Key[i]), append(out.Kind, p.Kind[i])
		out.Pkg, out.Type, out.Name, out.Match = append(out.Pkg, s(p.Pkg[i])), append(out.Type, s(p.Type[i])), append(out.Name, s(p.Name[i])), append(out.Match, s(p.Match[i]))
		out.Sig, out.Compl, out.Reason = append(out.Sig, p.Sig[i]), append(out.Compl, p.Compl[i]), append(out.Reason, p.Reason[i])
		out.Seal = append(out.Seal, s(p.Seal[i]))
		out.Class, out.Target, out.Structural = append(out.Class, p.Class[i]), append(out.Target, p.Target[i]), append(out.Structural, p.Structural[i])
		out.Basis, out.Arity = append(out.Basis, p.Basis[i]), append(out.Arity, p.Arity[i])
		sp := p.Methods[i]
		first := uint32(len(out.MName))
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			out.MName, out.MMatch, out.MSig = append(out.MName, in.Intern(p.Strings.At(p.MName[m]))), append(out.MMatch, in.Intern(p.Strings.At(p.MMatch[m]))), append(out.MSig, p.MSig[m])
			out.MTree = append(out.MTree, optStr(in, optAt(&p.Strings, p.MTree[m])))
		}
		out.Methods = append(out.Methods, model.Span{Off: first, N: uint32(len(out.MName)) - first})
	})
	return out
}

// mergeIndex merges the index keys of range r into key → the generation units with postings for it (portion order is
// generation unit order).
func mergeIndex(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.GenIndex {
	gi := &model.GenIndex{}
	store.MergeRange(keys, r, func(ar, arow, br, brow int) bool {
		return vs[ar].keys.Kind[arow] < vs[br].keys.Kind[brow]
	}, func(u, row int) {
		k := vs[u].keys
		n := len(gi.Key)
		if n == 0 || gi.Key[n-1] != k.Key[row] || gi.Kind[n-1] != k.Kind[row] {
			gi.Key, gi.Kind = append(gi.Key, k.Key[row]), append(gi.Kind, k.Kind[row])
			gi.First, gi.Count = append(gi.First, uint32(len(gi.Units))), append(gi.Count, 0)
			n++
		}
		gi.Units = append(gi.Units, uint32(u))
		gi.Count[n-1]++
	})
	return gi
}

// laneAdd adds (sub false) or subtracts digest b to a, lane-wise modulo 2^64.
func laneAdd(a, b model.KeyHash, sub bool) model.KeyHash {
	var out model.KeyHash
	for l := 0; l < len(out)/8; l++ {
		x, y := binary.LittleEndian.Uint64(a[8*l:]), binary.LittleEndian.Uint64(b[8*l:])
		if sub {
			x -= y
		} else {
			x += y
		}
		binary.LittleEndian.PutUint64(out[8*l:], x)
	}
	return out
}

// cumulative is the cumulative row digests of structure s of portion view v (model.PortionDigests).
func cumulative(v *portionView, s structure) []model.KeyHash {
	n := len(portionKeys(v, s))
	out := make([]model.KeyHash, n+1)
	for i := 0; i < n; i++ {
		out[i+1] = laneAdd(out[i], rowsDigest(v, s, i, i+1), false)
	}
	return out
}

// digestsOf are portion view v's cumulative digests of structure s.
func digestsOf(v *portionView, s structure) []model.KeyHash {
	switch s {
	case structMethods:
		return v.digests.Methods
	case structValues:
		return v.digests.Values
	case structRequests:
		return v.digests.Requests
	case structIndex:
		return v.digests.Index
	case structLayouts:
		return v.digests.Layouts
	case structConsts:
		return v.digests.Consts
	case structHierarchy:
		return v.digests.Hierarchy
	case structCount:
	}
	return nil
}

// rangeDigest is what a range unit's key holds of rows [lo, hi) of structure s of portion view v: their row count
// and the difference of the cumulative digests at hi and lo.
func rangeDigest(v *portionView, s structure, lo, hi int) []byte {
	c := digestsOf(v, s)
	d := laneAdd(c[hi], c[lo], true)
	return binary.LittleEndian.AppendUint32(append([]byte(nil), d[:]...), uint32(hi-lo))
}

// mergeLayouts merges the layout rows of range r: rows of one type by member key, each (type, member) once, the
// first portion's in canonical unit order (units that state one type's layout state the same rows).
func mergeLayouts(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.LayoutPostings {
	out := &model.LayoutPostings{}
	tie := func(ap, ar, bp, br int) bool {
		if c := bytes.Compare(vs[ap].layouts.Member[ar][:], vs[bp].layouts.Member[br][:]); c != 0 {
			return c < 0
		}
		return ap < bp
	}
	store.MergeRange(keys, r, tie, func(pi, i int) {
		p := vs[pi].layouts
		if n := len(out.Type); n > 0 && out.Type[n-1] == p.Type[i] && out.Member[n-1] == p.Member[i] {
			return
		}
		out.Type, out.Member, out.Reason = append(out.Type, p.Type[i]), append(out.Member, p.Member[i]), append(out.Reason, p.Reason[i])
	})
	return out
}

// mergeConsts merges the constant-posting rows of range r: rows of one type by kind (the type's own row first),
// then unit in canonical order, then constant key.
func mergeConsts(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.ConstPostings {
	out := &model.ConstPostings{}
	in := model.NewInterner(&out.Strings)
	ut := newUnitTable(&out.Units, in)
	id := func(pi, i int) unitID { p := vs[pi].consts; return unitAt(&p.Units, &p.Strings, p.Unit[i]) }
	tie := func(ap, ar, bp, br int) bool {
		pa, pb := vs[ap].consts, vs[bp].consts
		if pa.Kind[ar] != pb.Kind[br] {
			return pa.Kind[ar] < pb.Kind[br]
		}
		a, b := id(ap, ar), id(bp, br)
		if idLess(a, b) || idLess(b, a) {
			return idLess(a, b)
		}
		if ka, kb := pa.Const[ar], pb.Const[br]; ka != kb {
			return string(ka[:]) < string(kb[:])
		}
		return ap < bp
	}
	store.MergeRange(keys, r, tie, func(pi, i int) {
		p := vs[pi].consts
		out.Type, out.Kind, out.Unit = append(out.Type, p.Type[i]), append(out.Kind, p.Kind[i]), append(out.Unit, ut.row(id(pi, i)))
		out.Const, out.Compl, out.Reason = append(out.Const, p.Const[i]), append(out.Compl, p.Compl[i]), append(out.Reason, p.Reason[i])
	})
	return out
}

// mergeHierarchy merges the hierarchy-posting rows of range r: rows of one key by kind, then in canonical unit order
// (portion order), each portion's rows in its own order (by sub-declaration).
func mergeHierarchy(vs []*portionView, keys [][]model.KeyHash, r store.KeyRange) *model.HierarchyPostings {
	out := &model.HierarchyPostings{}
	in := model.NewInterner(&out.Strings)
	ut := newUnitTable(&out.Units, in)
	tie := func(ap, ar, bp, br int) bool {
		if a, b := vs[ap].hier.Kind[ar], vs[bp].hier.Kind[br]; a != b {
			return a < b
		}
		return ap < bp
	}
	store.MergeRange(keys, r, tie, func(pi, i int) {
		p := vs[pi].hier
		out.Key, out.Kind, out.Unit = append(out.Key, p.Key[i]), append(out.Kind, p.Kind[i]), append(out.Unit, ut.row(unitAt(&p.Units, &p.Strings, p.Unit[i])))
		out.Sub, out.Owner, out.NoBody = append(out.Sub, p.Sub[i]), append(out.Owner, p.Owner[i]), append(out.NoBody, p.NoBody[i])
		out.Hides, out.Order, out.TypeKey = append(out.Hides, p.Hides[i]), append(out.Order, p.Order[i]), append(out.TypeKey, p.TypeKey[i])
		out.Reason = append(out.Reason, p.Reason[i])
	})
	return out
}
