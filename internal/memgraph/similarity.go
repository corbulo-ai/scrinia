package memgraph

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The generation's similarity layer, held: the stored record's
// classes as class nodes (KindClass with no owner callable, id "sc:<row>", after the declaration nodes), each with a
// member edge (FamMember) to every member — a callable, or an op's value — and the attributes basis, key, count and
// complete; and each callable's signature shape key as the attribute shape. The load joins the record and decides
// nothing: a class's completeness and breaks are the record's, and an answer that reaches a class carries its breaks.

// simHeld is the held similarity record: nil when the generation has none (or its run failed: absent and detail say
// why), and the first class node.
type simHeld struct {
	r      *model.SimilarityRecord
	absent model.Reason
	detail string
	base   uint32
	// unheld are, per class whose member op a per-scope load does not hold, the unit of its first such member: the
	// class's members in this load are not all of its stored members (classBreaks, complete)
	unheld map[int]uint32
}

// loadSimilarity holds the generation's similarity record, if it has one (none until publication stores it). A run
// that failed at publication (an Absent record) is held as no record, its reason and detail kept for the
// generation's absence.
func (gr *Graph) loadSimilarity(ctx context.Context) error {
	r, ok, err := gr.g.Similarity(ctx, similarityCode)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if r.Head.Absent != model.ReasonInvalid {
		gr.sim.absent, gr.sim.detail = r.Head.Absent, r.Strings.At(0)
		return nil
	}
	if int(r.Head.Nodes) != len(gr.cl.Nodes.Unit) {
		return fmt.Errorf("%w: the similarity record holds %d nodes, the call layer %d", store.ErrCorrupt, r.Head.Nodes, len(gr.cl.Nodes.Unit))
	}
	gr.sim.r = r
	return nil
}

// similarityBases places the class nodes after the first n nodes and returns the node count with them.
func (gr *Graph) similarityBases(n int) int {
	gr.sim.base = uint32(n)
	if gr.sim.r != nil {
		n += len(gr.sim.r.ClassBasis)
	}
	return n
}

// similarityColumns fills the class nodes' columns.
func (gr *Graph) similarityColumns() {
	if gr.sim.r == nil {
		return
	}
	for i := range gr.sim.r.ClassBasis {
		gr.Kinds[gr.sim.base+uint32(i)], gr.Owner[gr.sim.base+uint32(i)] = KindClass, model.NoIndex
	}
}

// similarityRows appends each class's member rows: its node → each member callable's node, or the value of each
// member op. An op of a unit this load does not hold (a per-scope load) has no node: its row is left out, and the
// class is held as not whole (sim.unheld), so an answer reaching it is incomplete and its count no exact count.
func (gr *Graph) similarityRows(rows []row) ([]row, error) {
	r := gr.sim.r
	if r == nil {
		return rows, nil
	}
	for i, sp := range r.ClassMember {
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			c, op := r.MemberNode[k], r.MemberOp[k]
			to := c
			if op != model.NoIndex {
				f := gr.fns[c]
				if f == nil {
					if gr.sim.unheld == nil {
						gr.sim.unheld = map[int]uint32{}
					}
					if _, ok := gr.sim.unheld[i]; !ok {
						gr.sim.unheld[i] = gr.cl.Nodes.Unit[c]
					}
					continue
				}
				if op >= uint32(len(f.b.Ops.Kind)) {
					return nil, fmt.Errorf("%w: similarity class %d names op %d of callable %d's %d ops", store.ErrCorrupt, i, op, c, len(f.b.Ops.Kind))
				}
				to = f.value(op)
			}
			rows = append(rows, row{from: gr.sim.base + uint32(i), to: to, fam: FamMember})
		}
	}
	return rows, nil
}

// layerClass is node n's row in the similarity record, if n is one of its class nodes.
func (gr *Graph) layerClass(n uint32) (int, bool) {
	if gr.sim.r == nil || n < gr.sim.base || n >= gr.sim.base+uint32(len(gr.sim.r.ClassBasis)) {
		return 0, false
	}
	return int(n - gr.sim.base), true
}

// layerClassID is a class node's id, "sc:<row>": its row in the generation's record.
func layerClassID(i int) string { return "sc:" + strconv.Itoa(i) }

// layerClassOf is the class node an "sc:<row>" id names.
func (gr *Graph) layerClassOf(id string) (uint32, bool) {
	s, ok := strings.CutPrefix(id, "sc:")
	if !ok || gr.sim.r == nil {
		return 0, false
	}
	i, err := strconv.ParseUint(s, 10, 32)
	if err != nil || i >= uint64(len(gr.sim.r.ClassBasis)) {
		return 0, false
	}
	return gr.sim.base + uint32(i), true
}

// layerClassName is a class node's Section name: its basis and key.
func (gr *Graph) layerClassName(i int) string {
	r := gr.sim.r
	return r.ClassBasis[i].Name() + " " + r.Strings.At(r.ClassKey[i])
}

// similarityScope keys a class's scope breaks (classBreaks): one break per place and kind for every class of an
// answer, never one per class.
const similarityScope = "similarity scope"

// classBreaks records the stored breaks of class node n, when it is a layer class that is not complete: kind absent
// (a run unit failed alone: at its unit's node, or the generation's) or shape_unknown (a callable of its scope has an
// unknown shape: at that callable), so an answer reaching the class is incomplete and a difference over it a lower
// bound.
func (r *run) classBreaks(n uint32) {
	gr := r.gr
	i, ok := gr.layerClass(n)
	if !ok {
		return
	}
	rec := gr.sim.r
	sp := rec.ClassBreak[i]
	for k := sp.Off; k < sp.Off+sp.N; k++ {
		at := gr.genNode
		switch {
		case rec.BreakNode[k] != model.NoIndex:
			at = rec.BreakNode[k]
		case rec.BreakUnit[k] != model.NoIndex:
			at = gr.unitBase + rec.BreakUnit[k]
		}
		detail := "a run unit failed alone: members of the class's scope may be missing"
		if rec.BreakKind[k] == model.SimilarityBreakShape {
			detail = "the callable's shape is not known: it may be a member of the classes of its scope"
		}
		// one break per scope break, whatever number of classes of the answer it applies to (Paths counts them):
		// a callable of unknown shape stands in the scope of every class of its directory or receiver, and stating
		// it once per class multiplies the answer's gaps by the classes, not by what is missing
		r.brkKey(similarityScope, ResBreak{At: at, Kind: rec.BreakKind[k].Name(), Reason: rec.BreakReason[k], Detail: detail, Far: at})
	}
	if u, ok := gr.sim.unheld[i]; ok {
		at := gr.unitBase + u
		r.brkKey(similarityScope, ResBreak{At: at, Kind: "absent", Reason: model.ReasonNotBuilt,
			Detail: "this per-scope load does not hold every unit of the class's members: members may be missing", Far: at})
	}
}

// The similarity layer's held attributes: on a class node its basis (a value class's: value), its key (a layer
// class's) and whether it is complete; on a callable its signature shape key (unknown where the record states no key
// for it, or the generation has no record). A class's count is held_agg.go's count attribute.
func init() {
	registerAttrs(
		&heldAttr{Name: "basis", Carriers: kinds(KindClass), Vocab: classBasisVocab, Valid: func(v uint32) bool { _, ok := classBasisNames()[v]; return ok },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] != KindClass {
					return
				}
				if i, ok := gr.layerClass(n); ok {
					visit(uint32(gr.sim.r.ClassBasis[i]))
					return
				}
				visit(valueBasis)
			}},
		&heldAttr{Name: "complete", Carriers: kinds(KindClass), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] != KindClass {
					return
				}
				if i, ok := gr.layerClass(n); ok {
					if _, unheld := gr.sim.unheld[i]; unheld || gr.sim.r.ClassCompl[i] != model.CompletenessExact {
						visit(2)
						return
					}
				}
				visit(1) // a value class is one callable's stored facts, whole
			}},
		&heldAttr{Name: "shape", Carriers: kinds(KindCallable), Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindCallable && gr.Fn(n) },
			Unknown: func(gr *Graph, n uint32) model.Reason {
				if gr.Kinds[n] != KindCallable || !gr.Fn(n) {
					return model.ReasonInvalid
				}
				switch {
				case gr.sim.absent != model.ReasonInvalid:
					return gr.sim.absent
				case gr.sim.r == nil:
					return model.ReasonNotBuilt
				case gr.sim.r.SignatureBasis[n] == model.SignatureUnknown:
					return gr.sim.r.ShapeWhy[n]
				}
				return model.ReasonInvalid
			},
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if gr.Kinds[n] != KindCallable || gr.sim.r == nil {
					return
				}
				if k := gr.sim.r.ShapeKey[n]; k != model.NoStr {
					visit(gr.sim.r.Strings.At(k))
				}
			}},
	)
}

// valueBasis is a value class's basis value: past every layer basis.
const valueBasis = uint32(model.ClassDirArity) + 1

// classBasisNames are the basis values by number: the layer's (model.ClassBasis) and value.
func classBasisNames() map[uint32]string {
	m := map[uint32]string{valueBasis: "value"}
	for b := model.ClassReceiverSignature; b <= model.ClassDirArity; b++ {
		m[uint32(b)] = b.Name()
	}
	return m
}

func classBasisVocab() map[string]uint32 {
	out := map[string]uint32{}
	for v, n := range classBasisNames() {
		out[n] = v
	}
	return out
}

// classCount is a class node's member count: a layer class's stored members, a value class's ops.
func (gr *Graph) classCount(n uint32) (uint32, bool) {
	if gr.Kinds[n] != KindClass {
		return 0, false
	}
	if i, ok := gr.layerClass(n); ok {
		return gr.sim.r.ClassMember[i].N, true
	}
	f := gr.fns[gr.Owner[n]]
	return f.x.Values.Members[gr.Local(n)].N, true
}

// classKey visits a layer class node's key (a value class has none: a value number means nothing across functions).
func (gr *Graph) classKey(n uint32, visit func(string)) {
	if i, ok := gr.layerClass(n); ok {
		visit(gr.sim.r.Strings.At(gr.sim.r.ClassKey[i]))
	}
}
