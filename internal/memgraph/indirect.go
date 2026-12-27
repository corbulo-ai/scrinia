package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Indirect calls. A call through a function value is resolved by the value's flow, never by a list of
// every function of its type:
//   - inside its function, by derive across's stored rows (AcrossFuncValues: the callable values made there that the
//     callee value can be), joined at load here to link's creation rows of those values: FamArg and FamRet rows of
//     kind EdgeKFuncValue, exactly as a dispatch node's candidates bind (localCallRows);
//   - across functions, per question, by the callee query from the call's callee operand (FlagIndirect calls: some
//     origin of the value comes from outside the function), and for a callable's callers through such calls by the
//     forward trajectory of its creations (indirect_edges.go). Nothing of either is stored.
//
// A method value binds its receiver where it is made: its receiver row is from the value it binds, at the call. A
// method expression's first argument is the receiver. A method read as a value unbound (FuncRefUnbound) binds no
// receiver: its receiver row is from the value op itself, marked AuxUnbound, so a question reaching the receiver
// from that call ends at a typed end ("unbound_method": this is undefined there) instead of a receiver.

// AuxUnbound marks a FamArg row into a method's receiver from an unbound method value (FuncRefUnbound) a call calls:
// no receiver is bound, the row's source is the value itself.
const AuxUnbound uint32 = 1 << 23

// localCallRows appends the FamArg and FamRet rows of the indirect calls of f that derive across resolved inside f.
// A row is exact when the call's value is one value made in f and nothing else, a closed set's member when it is
// one of several and nothing else, a candidate of an open set (Open) when it may also come from outside f or when
// the value is an interface method value whose dispatch node's candidate set is open (creationTargets).
func (gr *Graph) localCallRows(out []row, f *fnInfo, consumers func(call, slot uint32) []uint32,
	operand func(op, s uint32) (uint32, bool)) []row {
	x, b := f.x, f.b
	only := map[model.OpIx]bool{}
	why := map[model.OpIx]model.Reason{}
	for r, call := range x.Resolve.Call {
		only[call] = x.Resolve.Kinds[r] == model.ResolveLocal && x.Resolve.Reason[r] == model.ReasonInvalid
		why[call] = x.Resolve.Reason[r]
	}
	made := map[model.OpIx]int{}
	for _, call := range x.FuncValues.Call {
		made[call]++
	}
	for r, call := range x.FuncValues.Call {
		i, m := uint32(call), uint32(x.FuncValues.Made[r])
		v, mv := f.value(i), f.value(m)
		var targets []*fnInfo
		open := false
		gr.creationTargets(mv, func(t uint32, o bool) {
			targets = append(targets, gr.fns[t])
			open = open || o
		})
		compl := localValueCompl(only[call], open, made[call], len(targets))
		// an Open row is a value that may reach the call, not one that does (the callee value may also come from
		// outside the function, or a call in between may move another value there): it is an open row, so a
		// question binding the callee's parameter through it keeps the open_caller_set break of an open argument row
		// (common.json open-arg-break-in), never a closed answer from another function's arguments
		bit, reason := uint32(0), model.ReasonInvalid
		if !only[call] { // (an open target set keeps its own open_dispatch break: FlagOpenDispatch)
			bit = AuxOpenRow
			reason = why[call]
			if reason == model.ReasonInvalid {
				reason = model.ReasonNoPointsTo
			}
		}
		// the made value → the call it reaches as the callee (creation_calls.go), whatever its targets bind
		out = append(out, row{from: mv, to: v, fam: FamCreationCall, compl: compl, reason: reason})
		form := model.FuncRefInvalid
		if b.Ops.Kind[m] == model.OpFuncRef {
			form = model.FuncRefForm(b.Ops.Sub[m])
		}
		sh := shapeOf(b, i, false)
		for _, tf := range targets {
			if b.Ops.Kind[i] == model.OpIterNext {
				// a range over a function value: its one argument is the yield function, the iteration op itself
				if p, ok := tf.params[0]; ok {
					out = append(out, row{from: v, to: tf.value(p), fam: FamArg, slot: v, kind: model.EdgeKFuncValue, aux: bit, compl: compl, reason: reason})
				}
				continue
			}
			for j := uint32(0); j < tf.n[7]; j++ {
				for _, c := range consumers(i, j) {
					out = append(out, row{from: tf.off[7] + j, to: c, fam: FamRet, slot: v, kind: model.EdgeKFuncValue, aux: bit, compl: compl, reason: reason})
				}
			}
			shift := uint32(0)
			if tf.recv != model.NoIndex {
				switch form {
				case model.FuncRefMethodExpr:
					if len(sh.args) > 0 {
						if a, ok := operand(i, sh.args[0]); ok {
							out = append(out, row{from: a, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: model.EdgeKFuncValue, aux: bit, compl: compl, reason: reason})
						}
						shift = 1
					}
				case model.FuncRefMethodValue:
					if bv, ok := b.CallOperand(model.OpIx(m), 1); ok && uint32(bv) < uint32(len(b.Ops.Kind)) {
						out = append(out, row{from: f.value(uint32(bv)), to: tf.value(tf.recv), fam: FamArg, slot: v,
							kind: model.EdgeVReceiverParam, aux: bit, compl: compl, reason: reason})
					}
				case model.FuncRefUnbound:
					out = append(out, row{from: mv, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: model.EdgeKFuncValue,
						aux: AuxUnbound | bit, compl: compl, reason: reason})
				case model.FuncRefInvalid, model.FuncRefFunction, model.FuncRefMethod, model.FuncRefSuper:
				}
			}
			positionalBindings(&sh, tf, shift, func(pos, slot, elem uint32, candidate bool) {
				if a, ok := operand(i, slot); ok {
					out = append(out, row{from: a, to: tf.value(tf.params[pos]), fam: FamArg, slot: v, kind: model.EdgeKFuncValue,
						aux: elem | bit, compl: candidateCompl(compl, candidate), reason: reason})
				}
			})
		}
	}
	return out
}

// outsideValueCalls visits each indirect call of f some origin of whose callee value comes from outside f, or is not
// known (the calls indirectFlags marks FlagIndirect), read from f's stored facts.
func (f *fnInfo) outsideValueCalls(visit func(call uint32)) {
	if f.x == nil {
		return
	}
	for r, call := range f.x.Resolve.Call {
		if f.x.Resolve.Kinds[r] != model.ResolveLocal || f.x.Resolve.Reason[r] != model.ReasonInvalid {
			visit(uint32(call))
		}
	}
}

// indirectFlags marks FlagIndirect on the value of every indirect call of f some origin of whose callee value comes
// from outside f (or is not known): its callees are the callee query's. A call resolved inside f to an interface
// method value whose dispatch node's candidate set is open is marked FlagOpenDispatch: its rows are an open set's
// candidates (localCallRows), and the call keeps the open_dispatch break that names it.
func (gr *Graph) indirectFlags(f *fnInfo) {
	f.outsideValueCalls(func(call uint32) { gr.Flags[f.value(call)] |= FlagIndirect })
	for r, call := range f.x.FuncValues.Call {
		v := f.value(uint32(call))
		gr.creationTargets(f.value(uint32(f.x.FuncValues.Made[r])), func(_ uint32, open bool) {
			if open {
				gr.Flags[v] |= FlagOpenDispatch
				if gr.Why[v] == model.ReasonInvalid {
					gr.Why[v] = model.ReasonOpenDispatch
				}
			}
		})
	}
}

// paramOriginsAt are the parameter nodes operand slot of call node site can be, when it can be nothing else (derive
// across's origin row of that operand: every member a parameter or the receiver).
func (gr *Graph) paramOriginsAt(site, slot uint32) ([]uint32, bool) {
	f := gr.fns[gr.Owner[site]]
	if f == nil || f.absent {
		return nil, false
	}
	x, i := f.x, gr.Local(site)
	for r, op := range x.Origins.Op {
		if uint32(op) != i || x.Origins.Operand[r] != slot {
			continue
		}
		set := x.Origins.Set[r]
		if x.Sets.Reason[set] != model.ReasonInvalid || x.Sets.Root[set] == model.NoIndex {
			return nil, false
		}
		var out []uint32
		ok := true
		var walk func(nd uint32)
		walk = func(nd uint32) {
			if x.Sets.Left[nd] != model.NoIndex {
				walk(x.Sets.Left[nd])
				walk(x.Sets.Right[nd])
				return
			}
			o := x.Sets.Key[nd]
			if x.Objects.Kind[o] != model.ObjParam {
				ok = false
				return
			}
			out = append(out, f.value(uint32(x.Objects.Op[o])))
		}
		walk(x.Sets.Root[set])
		return out, ok
	}
	return nil, false
}
