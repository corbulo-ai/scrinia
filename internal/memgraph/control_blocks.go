package memgraph

import (
	"cmp"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The control family (graphaccess.FamControl), the body's control edges re-shaped at load (spec 8 "join"; no fact
// is computed): every Body.Succs row as a block → its successor, Kind the row's kind (a Branch's CTrue then CFalse, a
// Select's CSelectArm per arm then CDefault, a jump's CNext, CBack, CBreak, CContinue, CGoto or CFallthrough), Slot
// its position among the block's successors, Exact; and, where the body's derived facts are present, every
// Derived.Edges row, Compl and Reason the row's:
//   - CControlDep: the deciding block → the block it decides; Slot the deciding successor's position, Aux its side
//     (the deciding block's Succs kind there, named by aux);
//   - CReturn: a return exit (or the recovered-return block) → the normal exit join;
//   - CPanic: a raising exit → the catcher block of the region protecting it (Aux the region), or → the callable
//     itself when the raise leaves the callable (the callable's raise exit has no node);
//   - CExit: a block cut by a call that never returns → that call (Aux its NoReturnKind);
//   - CCleanup: an exit → a deferred call that runs on it (Aux its position, last registered first);
//   - CRecover: a panic exit → a deferred call that may recover it (Aux the block control resumes in); the implicit
//     panic source (a failed assertion, a nil dereference, a callee's panic) is the callable itself.
var (
	controlKinds = func() []model.EdgeKind {
		var ks []model.EdgeKind
		for _, k := range model.EdgeKindValues() {
			if k.Family() == model.FamilyControl {
				ks = append(ks, k)
			}
		}
		return ks
	}()
	// derivedControlKinds are the kinds of Derived.Edges rows (model.Derived.Edges).
	derivedControlKinds = []model.EdgeKind{model.EdgeCControlDep, model.EdgeCReturn, model.EdgeCPanic, model.EdgeCExit,
		model.EdgeCCleanup, model.EdgeCRecover}
	// sideKinds are the successor kinds that are a side of a decision: a Branch's two, a Select's arms and default.
	sideKinds = []model.EdgeKind{model.EdgeCTrue, model.EdgeCFalse, model.EdgeCSelectArm, model.EdgeCDefault}
)

const (
	controlAux = "per kind: CControlDep the deciding side (aux names it); CPanic to a catcher its region; CExit the " +
		"call's NoReturnKind; CCleanup the deferred call's position, last registered first; CRecover the block control " +
		"resumes in; 0 otherwise"
	controlSlot = "the successor's position among its block's successors (CControlDep: the deciding successor's)"
)

// sideNames name control's CControlDep Aux values: the side kinds.
func sideNames() map[string]uint32 {
	m := map[string]uint32{}
	for _, k := range sideKinds {
		m[k.String()] = uint32(k)
	}
	return m
}

// succKind is the kind of block blk's successor at position i; EdgeInvalid when the body has no such successor
// (fnBlockRows fails the load on it).
func succKind(b *model.Body, blk model.BlockIx, i uint32) model.EdgeKind {
	if int(blk) >= len(b.Blocks.Succs) {
		return model.EdgeInvalid
	}
	sp := b.Blocks.Succs[blk]
	if i >= sp.N || int(sp.Off+i) >= len(b.Succs.Kind) {
		return model.EdgeInvalid
	}
	return b.Succs.Kind[sp.Off+i]
}

// fnBlockRows appends callable c's (facts f) control rows and checks its guard table (guard-of, guard_view.go): a
// stored row naming a block, successor or op the body does not have fails the load.
func (gr *Graph) fnBlockRows(out []row, c uint32, f *fnInfo, clock *famClock) ([]row, error) {
	clock.mark(graphaccess.FamControl)
	b := f.b
	nb, nops := uint32(len(b.Blocks.Exit)), uint32(len(b.Ops.Kind))
	bad := func(what string, args ...any) error {
		return fmt.Errorf("memgraph: callable %s: %s", gr.NodeID(c), fmt.Sprintf(what, args...))
	}
	for blk, sp := range b.Blocks.Succs {
		for i := range sp.N {
			if int(sp.Off+i) >= len(b.Succs.To) || uint32(b.Succs.To[sp.Off+i]) >= nb {
				return nil, bad("block %d's successor %d is no block of the body", blk, i)
			}
			out = append(out, row{from: f.block(model.BlockIx(blk)), to: f.block(b.Succs.To[sp.Off+i]), fam: graphaccess.FamControl,
				kind: b.Succs.Kind[sp.Off+i], slot: i, compl: model.CompletenessExact})
		}
	}
	clock.mark(FamTry)
	out, err := tryRows(out, f)
	if err != nil {
		return nil, bad("%v", err)
	}
	clock.mark(graphaccess.FamControl)
	if f.d.Head.Status != model.DeriveComplete {
		return out, nil // no derived control row is stored: the callable's absent derive status says so
	}
	clock.mark(FamTry)
	if out, err = resumeRows(out, f); err != nil {
		return nil, bad("%v", err)
	}
	clock.mark(graphaccess.FamControl)
	if err := guardTableCheck(b, &f.d.Guards); err != nil {
		return nil, bad("%v", err)
	}
	block := func(i uint32) (uint32, bool) { return f.block(model.BlockIx(i)), i < nb }
	op := func(i uint32) (uint32, bool) { return f.value(i), i < nops }
	e := &f.d.Edges
	for i, k := range e.Kind {
		r := row{fam: graphaccess.FamControl, kind: k, aux: e.Aux[i], compl: e.Prov[i].Compl, reason: cmp.Or(e.Reason[i], e.Prov[i].Why)}
		if !in(derivedControlKinds, k) {
			return nil, bad("derived edge row %d has kind %s, no control row", i, k)
		}
		from, to := block, op // CExit, CCleanup and CRecover go to an op
		if k == model.EdgeCControlDep {
			to = block
			r.slot = e.Aux[i]
			r.aux = uint32(succKind(b, model.BlockIx(e.From[i]), e.Aux[i]))
			if !in(sideKinds, model.EdgeKind(r.aux)) {
				return nil, bad("control dependence row %d names successor %d of block %d: no side of a decision", i, e.Aux[i], e.From[i])
			}
		}
		if k == model.EdgeCReturn {
			to = func(uint32) (uint32, bool) { return f.block(model.NoBlock), e.To[i] == model.NoIndex }
		}
		if k == model.EdgeCPanic {
			if to = block; e.To[i] == model.NoIndex {
				to = func(uint32) (uint32, bool) { return c, true }
			}
		}
		if k == model.EdgeCRecover && e.From[i] == model.NoIndex {
			from = func(uint32) (uint32, bool) { return c, true }
		}
		var okF, okT bool
		r.from, okF = from(e.From[i])
		r.to, okT = to(e.To[i])
		if !okF || !okT {
			return nil, bad("derived %s row %d (%d → %d) names no block or op of the body", k, i, e.From[i], e.To[i])
		}
		out = append(out, r)
	}
	return out, nil
}
