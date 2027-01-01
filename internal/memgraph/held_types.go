package memgraph

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The type relations the link stores outside its link rows (a load join, no
// decision):
//   - FamImplements is an implementer type's declaration → each contract its language satisfies by method set
//     (NodePortion.Implementers: Go interfaces), Flag 1 when only a pointer to the type implements it. The declared
//     implements, inherits and overrides rows are link rows, held as FamLink (EdgeTImplements, EdgeTInherits,
//     EdgeTOverrides); HierarchyPostings' Sub, Override and Computed rows are those link rows ordered by the
//     declaration they lead to, and are not held twice.
//   - FamClassMethod is a class's declaration → each method it declares itself (HierarchyPostings' Method rows), Flag
//     1 when the method has no body (abstract).
//   - the subtypes attribute is a contract's or class's subtype-set completeness, from the one record that states it
//     (Implementers.Reason for a contract satisfied by method set, the HierarchyPostings Contract row for every other):
//     "Closed", or the reason it is open. On both records ReasonInvalid means CLOSED (model/postings.go) — never the
//     reason-less open break of 2.5a — so subtypeValue maps it explicitly. A declaration with no such row (an absent
//     portion, a type that is no contract) holds no value: it is neither closed nor open.
//
// Both families end on the declaration nodes the link rows use (DeclKey: the repository unit and key, sub 0; an
// outside unit's kind and path), so a type's declared and computed relations meet on one node.
const (
	FamImplements graphaccess.Family = 74 + iota
	FamClassMethod
)

// setClosed is the value of a closed set in an attribute whose other values are the reasons a set is open (subtypes,
// writers, readers: heldAttr.Reasons): outside the Reason values (TestSubtypesVocab).
const setClosed = uint32(1) << 16

func init() {
	Families = append(Families, FamImplements, FamClassMethod)
	familyNames[FamImplements] = "implements"
	familyNames[FamClassMethod] = "class-method"
	registerAttrs(&heldAttr{Name: "subtypes", Carriers: kinds(KindDecl), Vocab: subtypesVocab, Reasons: true,
		Valid: func(v uint32) bool { return v == setClosed || model.Reason(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if v, ok := gr.subtypes[n]; ok && gr.Kinds[n] == KindDecl {
				visit(v)
			}
		}})
}

// subtypesVocab names the subtypes values: "Closed", and each open Reason by its name (ReasonValues has no Invalid).
func subtypesVocab() map[string]uint32 {
	m := enumVocab(model.ReasonValues())()
	m["Closed"] = setClosed
	return m
}

// subtypeValue is the subtypes value of a stored completeness Reason: ReasonInvalid on these records means closed.
func subtypeValue(r model.Reason) uint32 {
	if r == model.ReasonInvalid {
		return setClosed
	}
	return uint32(r)
}

// postingRows are the rows of the generation-wide postings, read beside the units' stored rows: the layout
// postings, then the type relations.
func (gr *Graph) postingRows(ctx context.Context, rows *[]row) error {
	if err := gr.layoutRows(ctx, rows); err != nil {
		return err
	}
	return gr.typeRelationRows(ctx, rows)
}

// typeRelationRows are the generation's FamImplements and FamClassMethod rows, and the subtypes values; a contract
// whose completeness two rows state differently fails the load.
func (gr *Graph) typeRelationRows(ctx context.Context, rows *[]row) error {
	ur := &unitRows{}
	compl := map[DeclKey]model.Reason{}
	var contracts []DeclKey // in the order the records state them: the interning order is the load's, never a map's
	setCompl := func(k DeclKey, r model.Reason) error {
		was, ok := compl[k]
		if ok && was != r {
			return fmt.Errorf("memgraph: contract %x of unit %d states two subtype-set completenesses (%v, %v)", k.Key, k.Unit, was, r)
		}
		if !ok {
			compl[k] = r
			contracts = append(contracts, k)
		}
		return nil
	}
	gr.candFromElsewhere = map[uint32]bool{}
	gr.candRecv, gr.candNoBody, gr.candAbsent = map[[2]uint32][]model.KeyHash{}, map[uint32][]model.KeyHash{}, map[uint32][]absentCand{}
	gr.candUntyped = map[[2]uint32]bool{}
	_, err := gr.g.EachNodePortion(ctx, func(p *model.NodePortion) error {
		if err := gr.holdCandRecv(ctx, p); err != nil {
			return err
		}
		im := &p.Implementers
		for c := range im.Decl {
			ck, err := gr.postingDecl(&p.Units, &p.Strings, im.Unit[c], im.Decl[c])
			if err != nil {
				return err
			}
			if err := setCompl(ck, im.Reason[c]); err != nil {
				return err
			}
			for x := im.Impl[c].Off; x < im.Impl[c].Off+im.Impl[c].N; x++ {
				ik, err := gr.postingDecl(&p.Units, &p.Strings, im.ImplUnit[x], im.ImplDecl[x])
				if err != nil {
					return err
				}
				ur.add(row{from: ur.pend(ik), to: ur.pend(ck), fam: FamImplements, flag: im.ImplPtr[x]})
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("memgraph: implementers: %w", err)
	}
	_, err = gr.g.EachHierarchyPostings(ctx, func(p *model.HierarchyPostings) error {
		for r, kind := range p.Kind {
			switch kind {
			case model.HierarchyContract:
				k, err := gr.postingDecl(&p.Units, &p.Strings, p.Unit[r], p.Key[r])
				if err != nil {
					return err
				}
				if err := setCompl(k, p.Reason[r]); err != nil {
					return err
				}
			case model.HierarchyMethod:
				class, err := gr.postingDecl(&p.Units, &p.Strings, p.Unit[r], p.Owner[r])
				if err != nil {
					return err
				}
				method, err := gr.postingDecl(&p.Units, &p.Strings, p.Unit[r], p.Sub[r])
				if err != nil {
					return err
				}
				ur.add(row{from: ur.pend(class), to: ur.pend(method), fam: FamClassMethod, flag: p.NoBody[r]})
			case model.HierarchySub, model.HierarchyOverride, model.HierarchyComputed:
				// the link rows (EdgeTInherits, EdgeTOverrides) ordered by what they lead to: held as FamLink
			case model.HierarchyHidden:
				k, err := gr.postingDecl(&p.Units, &p.Strings, p.Unit[r], model.KeyHash{})
				if err != nil {
					return err
				}
				if k.Unit != model.NoIndex {
					gr.hiddenUnits = append(gr.hiddenUnits, k.Unit)
				}
			case model.HierarchyBase, model.HierarchyBefore, model.HierarchyMember, model.HierarchySlot, model.HierarchyImpl:
				// a nominal type's bases and members as the nodes step reads them: its nodes are what is held
			default:
				return fmt.Errorf("memgraph: hierarchy posting row %d has kind %d", r, kind)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("memgraph: hierarchy postings: %w", err)
	}
	ids := make([]uint32, len(ur.pending))
	for i, k := range ur.pending {
		ids[i] = gr.intern(k)
	}
	for _, r := range ur.rows {
		r.from, r.to = ids[r.from&^pendingBit], ids[r.to&^pendingBit]
		*rows = append(*rows, r)
	}
	gr.subtypes = make(map[uint32]uint32, len(contracts))
	for _, k := range contracts {
		gr.subtypes[gr.intern(k)] = subtypeValue(compl[k])
	}
	return nil
}

// holdCandRecv holds portion p's candidate implementer type keys (DispatchCandidates.Recv) by (dispatch node,
// repository candidate callable): a stored column, held as stored. A node no call of the generation names is not in
// the call layer and has no call to narrow; a library candidate has no body a traversal enters: it is not held.
//
// A repository candidate that is no call-layer callable is a declaration without a body: in Go, the method a type
// promotes from an embedded interface field (type T struct{ J }: T.M is J.M), whose call runs whatever the field
// holds. The call layer holds no callable to enter for it (link's calls step skips it), so it is held in candNoBody
// by its implementer type, and a call that may dispatch to it is open (bodilessFlags). The unit's directory proves
// the declaration has no callable; a key it does not declare, or declares as a callable the call layer lacks, is an
// identity mismatch and fails the load.
func (gr *Graph) holdCandRecv(ctx context.Context, p *model.NodePortion) error {
	nd, cs := &p.Nodes, &p.Candidates
	for i := range nd.Key {
		if nd.Kind[i] == model.DispatchFallback {
			continue // a fallback node stores no candidate (fallback.go)
		}
		x, ok := gr.ext[extKey{kind: model.LinkUnitDispatch, key: nd.Key[i]}]
		if !ok {
			continue
		}
		for c := nd.Cand[i].Off; c < nd.Cand[i].Off+nd.Cand[i].N; c++ {
			untyped := cs.Recv[c] == (model.KeyHash{})
			u := cs.Unit[c]
			if int(u) >= len(p.Units.Kind) {
				return fmt.Errorf("memgraph: dispatch candidate row %d names unit row %d of %d", c, u, len(p.Units.Kind))
			}
			if p.Units.Kind[u] != model.LinkUnitRepo {
				continue
			}
			k, err := gr.postingDecl(&p.Units, &p.Strings, u, cs.Key[c])
			if err != nil {
				return err
			}
			callee, ok := gr.repo[unitKey{k.Unit, cs.Key[c]}]
			if untyped {
				// a candidate stored with no implementer row (link's candidate of a class whose type key its
				// language states nowhere: Python's): no narrowed type selects it or excludes it
				if ok {
					gr.candUntyped[[2]uint32{x, callee}] = true
				}
				continue
			}
			if r := gr.g.LinkAbsent(k.Unit); !ok && r != model.ReasonInvalid {
				ac := absentCand{recv: cs.Recv[c], reason: r}
				if !slices.Contains(gr.candAbsent[x], ac) {
					gr.candAbsent[x] = append(gr.candAbsent[x], ac)
				}
				continue
			}
			if !ok {
				if err := gr.declaredWithoutBody(ctx, k.Unit, cs.Key[c]); err != nil {
					return err
				}
				if cs.Key[c] != gr.methodDecl(x) {
					gr.candFromElsewhere[x] = true
				}
				if !slices.Contains(gr.candNoBody[x], cs.Recv[c]) {
					gr.candNoBody[x] = append(gr.candNoBody[x], cs.Recv[c])
				}
				continue
			}
			key := [2]uint32{x, callee}
			if !slices.Contains(gr.candRecv[key], cs.Recv[c]) {
				gr.candRecv[key] = append(gr.candRecv[key], cs.Recv[c])
			}
		}
	}
	return nil
}

// declaredWithoutBody fails unless unit u declares key with no callable (UnitDecls.Callable NoIndex): a dispatch
// candidate the call layer does not hold must be such a declaration.
func (gr *Graph) declaredWithoutBody(ctx context.Context, u uint32, key model.KeyHash) error {
	ds, err := gr.g.Directories(ctx, u)
	if err != nil {
		return fmt.Errorf("memgraph: dispatch candidate %x of unit %d: %w", key, u, err)
	}
	for _, d := range ds {
		k := &d.Decls
		i, found := slices.BinarySearchFunc(k.Key, key, func(a, b model.KeyHash) int { return bytes.Compare(a[:], b[:]) })
		if !found {
			continue
		}
		if c := k.Callable[i]; c != model.NoIndex {
			return fmt.Errorf("memgraph: dispatch candidate %x of unit %d is callable %d, which the call layer does not hold", key, u, c)
		}
		return nil
	}
	return fmt.Errorf("memgraph: dispatch candidate %x of unit %d is no declaration of its unit", key, u)
}

// methodDecl is the declaration key of the method that dispatch node x is of, as the type itself declares it with no build condition of its
// own. One that it has from a type it embeds, or under such a condition, has another key.
func (gr *Graph) methodDecl(x uint32) model.KeyHash {
	n, ss := &gr.cl.Nodes, &gr.cl.Strings
	if n.Pkg[x] == model.NoStr || n.Recv[x] == model.NoStr || n.Name[x] == model.NoStr {
		return model.KeyHash{}
	}
	return model.StableKey{Package: ss.At(n.Pkg[x]), Name: ss.At(n.Name[x]), Receiver: ss.At(n.Recv[x])}.Hash()
}

// absentCand is a dispatch candidate in a unit whose link facts are absent: its implementer type key and the
// unit's failure reason.
type absentCand struct {
	recv   model.KeyHash
	reason model.Reason
}

// bodilessFlags marks open (FlagOpenDispatch, FlagBodilessCandidate) each call that may dispatch to a candidate
// without a body (candNoBody): through a node holding one whose implementer type the call's stored narrowed types
// (FamNarrow) include, or any when the call has none. The call layer holds no callable for such a candidate, so no
// candidate set the reader can name is the call's: the call keeps its open_dispatch break, whatever its receiver's
// origins. A call with no other reason states ReasonDeclarationWithoutBody. A call that may dispatch to a candidate
// of a failed unit (candAbsent) is open the same way (FlagOpenDispatch, FlagAbsentCandidate), with the unit's failure reason.
func (gr *Graph) bodilessFlags() {
	if len(gr.candNoBody) == 0 && len(gr.candAbsent) == 0 {
		return
	}
	for n, k := range gr.Kinds {
		if k != KindValue {
			continue
		}
		v := uint32(n)
		var types []model.KeyHash
		gr.Fwd.Edges(v, graphaccess.FamNarrow, func(e uint32) {
			if d, held := gr.Decl(gr.Fwd.To[e]); held {
				types = append(types, d.Key)
			}
		})
		gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
			x := gr.Fwd.To[e]
			if !callKinds[gr.Fwd.Kind[e]] || gr.Kinds[x] != KindCallable || gr.Fn(x) {
				return
			}
			for _, ac := range gr.candAbsent[x] {
				if len(types) == 0 || slices.Contains(types, ac.recv) {
					gr.Flags[v] |= FlagOpenDispatch | FlagAbsentCandidate
					if gr.Why[v] == model.ReasonInvalid {
						gr.Why[v] = ac.reason
					}
					break
				}
			}
			for _, t := range gr.candNoBody[x] {
				if len(types) == 0 || slices.Contains(types, t) {
					gr.Flags[v] |= FlagOpenDispatch | FlagBodilessCandidate
					if gr.Why[v] == model.ReasonInvalid {
						gr.Why[v] = model.ReasonDeclarationWithoutBody
					}
					return
				}
			}
		})
	}
}

// postingDecl is the declaration node key of key in row u of a posting's unit table, as the link rows key it: a
// repository unit's declaration by its generation unit, any other by the unit's kind and path.
func (gr *Graph) postingDecl(lu *model.LinkUnits, ss *model.Strings, u uint32, key model.KeyHash) (DeclKey, error) {
	if int(u) >= len(lu.Path) {
		return DeclKey{}, fmt.Errorf("memgraph: a posting row names unit row %d of %d", u, len(lu.Path))
	}
	k := DeclKey{Unit: model.NoIndex, Key: key, Plane: KindDecl}
	if lu.Kind[u] != model.LinkUnitRepo {
		k.Ext, k.Path = lu.Kind[u], ss.At(lu.Path[u])
		return k, nil
	}
	path := ss.At(lu.Path[u])
	gu, ok := gr.g.UnitOfDir(path, ss.At(lu.Config[u]), ss.At(lu.Variant[u]), ss.At(lu.Dir[u]))
	if !ok {
		return DeclKey{}, fmt.Errorf("memgraph: a posting names unit %q, which the generation does not hold", path)
	}
	k.Unit = gu
	return k, nil
}
