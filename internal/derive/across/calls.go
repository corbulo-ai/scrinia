package across

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// gapRow is one gap: the op, why, and the callee it names.
type gapRow struct {
	op     model.OpIx
	reason model.Reason
	callee model.KeyHash
}

// gaps records, in op order, every live call or opaque op whose code the index has no facts of: a call
// whose Open link row names a callee (the row's reason); a library callee no catalogue rule describes
// (Library.Reason), or whose rule states events only and the call yields a value (nothing states its result), or
// whose rule is not applied (Library.Unapplied: NotBuilt); an opaque op (its record's reason, and the callee its record names, if any). An Open row naming a dispatch node is link's row,
// not a gap here. Identical rows of one op are one gap.
func (a *fn) gaps(calls Calls, lib *Library, out *model.AcrossGaps) error {
	o := &a.b.Ops
	seen := map[gapRow]bool{}
	add := func(g gapRow) {
		if !seen[g] {
			seen[g] = true
			out.Op, out.Reason, out.Callee = append(out.Op, g.op), append(out.Reason, g.reason), append(out.Callee, g.callee)
		}
	}
	for i, k := range o.Kind {
		a.w.Add(1)
		if !a.live[i] {
			continue
		}
		op := model.OpIx(i)
		if k == model.OpOpaqueCall || k == model.OpOpaqueStmt || k == model.OpOpaqueValue {
			r := uint32(o.A[i])
			if r >= uint32(len(a.b.Opaques.Reason)) {
				return fmt.Errorf("%w: opaque op %d names record %d of %d", store.ErrCorrupt, i, r, len(a.b.Opaques.Reason))
			}
			add(gapRow{op: op, reason: a.b.Opaques.Reason[r], callee: a.symKey(a.b.Opaques.Sym[r])})
			continue
		}
		if k != model.OpCall {
			continue
		}
		for _, row := range calls.Open[op] {
			a.w.Add(1)
			if row.Gap.Kind == GapCallee {
				add(gapRow{op: op, reason: lib.Reason(&row, false), callee: row.Gap.Ref})
			}
		}
		for _, key := range calls.LibCall[op] {
			a.w.Add(1)
			c, ok := calls.Callees[key]
			if !ok {
				return fmt.Errorf("%w: call op %d names library callee %x, which link's rows do not name", store.ErrCorrupt, i, key[:4])
			}
			for _, why := range a.ruledGaps(i, c, lib) {
				a.w.Add(1)
				add(gapRow{op: op, reason: why, callee: key})
			}
		}
	}
	return nil
}

// ruledGaps are the reasons call op i of library callee c is a gap although its rule applies (a closed row, or one
// decided by its receiver: decideGaps).
func (a *fn) ruledGaps(i int, c Callee, lib *Library) []model.Reason {
	var out []model.Reason
	// No rule, or a rule of events only for a call whose result is a value: nothing states what the result
	// is, so the call is a gap (spec 1 row 36). A summary that is not complete states known candidates
	// (its rows are stored) and not the whole boundary: the call is a gap too, outside code.
	rule, _ := lib.Rule(c.Name)
	switch {
	case lib.Unapplied(c.Name):
		// a rule of the callee states a form no row holds: not applied, the call's facts are not built
		out = append(out, model.ReasonNotBuilt)
	case rule == nil || rule.Summary == nil && a.b.Ops.Type[i] != model.NoType:
		out = append(out, lib.Reason(nil, c.Runtime))
	case rule.Summary != nil && rule.Summary.Reflects:
		// the code that runs is selected by reflection at run time: a typed gap
		out = append(out, model.ReasonReflection)
	case rule.Summary != nil && !rule.Summary.Complete:
		out = append(out, model.ReasonOutsideCode)
	}
	// The call site does not establish a form of the call a relation or a registration of the rule depends on
	// (the last function-valued argument, an argument's form): which of them hold here is not known.
	if rule != nil && a.formUndecided(i, rule) {
		out = append(out, model.ReasonMissingType)
	}
	// The rule says the library invokes an operand that is no function value and names no method of it:
	// which method runs is not stated (spec 5 row 38).
	if rule != nil && rule.Summary != nil && a.unstatedMethod(i, rule.Summary) {
		out = append(out, model.ReasonOpenDispatch)
	}
	return out
}

// callResult is the origins of a call's result, or of the OpExtract i of one slot of a call's results: the object
// the callee gives, named by op i. A call whose code the index has no facts of gives one too; its gap row says why.
// An OpCatch's given object is the same kind of object (caught), and so is the value an await settles to or a
// yield is resumed with.
func (a *fn) callResult(i int) setID {
	f := a.singleUnlessLoop(uint32(i)) | model.ObjGiven
	if a.freshResult(i) {
		f |= model.ObjFresh
	}
	return a.one(a.org.os.intern(model.ObjResult, uint32(i), f, emptySet, key{}))
}

// freshResult reports whether the object op i gives is fresh: a call's slot 0, or a call's slot an Extract takes,
// whose every callee's rule says the slot is fresh (libraryAliases), or a result returned by value (byValue: the
// object the result is, a copy the call makes for its caller, whatever the callee): no object the function names
// before the call is it.
func (a *fn) freshResult(i int) bool {
	ops := &a.b.Ops
	if k := ops.Kind[i]; (k == model.OpCall || k == model.OpOpaqueCall || k == model.OpExtract) && a.byValue(ops.Type[i]) {
		return true
	}
	if ops.Kind[i] == model.OpCall {
		return a.fresh[[2]uint32{uint32(i), 0}]
	}
	if x := ops.A[i]; ops.Kind[i] == model.OpExtract && a.valid(x) && ops.Kind[x] == model.OpCall {
		return a.fresh[[2]uint32{uint32(x), uint32(ops.B[i])}]
	}
	return false
}

// caught is the origins of the value OpCatch i receives: what each explicit raise whose EdgeCPanic row
// goes to its block raises (the panic exit's value), the rejection each await whose raise goes there reads of its
// promise (rejectionsCaught), and always the object given at the catch (callResult: whatever
// a callee, the runtime or a library raised, and what a caught cut's callee raised), so the set is never closed over
// the explicit raises alone.
func (a *fn) caught(i int) setID {
	o, b := a.org, a.b
	s := a.callResult(i)
	blk := uint32(a.opBlock[i])
	for _, from := range a.raisesInto(blk) {
		a.w.Add(1)
		if sp := b.Blocks.Args[from]; sp.N > 0 {
			s = o.ss.union(s, a.of(b.Operands[sp.Off]))
		}
	}
	return a.rejectionsCaught(s, blk) // and what an await it protects raises: its promise's rejection
}

// raisesInto is the blocks, in edge row order, whose explicit raise goes to block blk: the From of each EdgeCPanic
// row To blk whose block exits by a panic control reaches (a cut block's raise is its callee's: the given object
// stands for it). The rows are read once per body, at the first catch that asks, and indexed by block: each catch
// op, on every solve pass, reads its own block's raises, never every edge row.
func (a *fn) raisesInto(blk uint32) []uint32 {
	if a.raisesTo == nil {
		e, bl := &a.d.Edges, &a.b.Blocks
		a.raisesTo = make([][]uint32, len(bl.Exit))
		for r, k := range e.Kind {
			a.w.Add(1)
			from, to := e.From[r], e.To[r]
			if k != model.EdgeCPanic || to >= uint32(len(a.raisesTo)) || bl.Exit[from] != model.ExitPanic || !a.exits[from] {
				continue
			}
			a.raisesTo[to] = append(a.raisesTo[to], from)
		}
	}
	return a.raisesTo[blk]
}
