package memgraph

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whether an invocation by a constant name nothing of the program registers is complete and empty: only when
// every registration of the program is known. A registration hands the library a function it calls later, under a
// name; one the generation does not state may sit:
//   - at a subscription or registration whose name is no constant (topicCall.dynamic): it may receive under any name;
//   - at one whose name is its handler's own (EffectHandlerName, EffectHandlerPath) whose handler did not resolve:
//     the name it receives under is not known;
//   - at one under the invocation's name whose handler did not resolve (no registration row, no receiving loop);
//   - behind a call whose callee did not resolve — an opaque call, a call through an open dispatch, a call with an
//     across gap no catalogue rule states (no library rows, effect roles or wiring items: an unresolved package's
//     function, a library callee no rule states) — that is handed a function (an argument that is a function value,
//     or whose origins hold a repository callable);
//   - in code not modelled where calls may be made (callsUnknown).
//
// Where one may, the invocation's answer stops at a typed break (registration_open), never a list of every such place
// of the program. A function handed as a member of an object (an options object) to a call whose callee did not
// resolve is not seen there: its origins are the object's.

// registrationsUnknown reports whether a registration the generation does not state may sit anywhere in the program
// under any name (the cases above every invocation shares). handled says, per subscription of subs, whether its
// handlers are known.
func (gr *Graph) registrationsUnknown(ctx context.Context, subs []topicCall, handled []bool) (bool, error) {
	for i, s := range subs {
		if s.dynamic || len(s.texts) == 0 && s.named != model.EffectRoleInvalid && !handled[i] {
			return true, nil
		}
	}
	for c := range gr.fns {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		f := gr.fns[c]
		if f == nil || f.absent || f.x == nil {
			continue
		}
		stated := statedCalls(f.x)
		for i, k := range f.b.Ops.Kind {
			if _, ok := callsUnknown(f.b, uint32(i)); ok {
				return true, nil
			}
			if (k == model.OpCall || k == model.OpOpaqueCall) && gr.unresolvedCall(f, uint32(i), stated) && gr.handsFunction(f, uint32(i)) {
				return true, nil
			}
		}
	}
	return false, nil
}

// unhandledUnder reports whether a subscription under one of invocation p's names (found in reach, the subscriptions'
// texts) has handlers that are not known (not handled): what it calls under that name is not known.
func unhandledUnder(p topicCall, reach *topicIndex, handled []bool) bool {
	for _, i := range reach.reach(p.proto, p.texts, nil) {
		if !handled[i] {
			return true
		}
	}
	return false
}

// statedCalls are the calls of a callable's across facts x a catalogue rule states something of: library rows,
// effect roles or wiring items (the item's call, and the call applying a decorator it registers at).
func statedCalls(x *model.AcrossFacts) map[model.OpIx]bool {
	out := map[model.OpIx]bool{}
	for _, op := range x.Library.Call {
		out[op] = true
	}
	for _, op := range x.Effects.Call {
		out[op] = true
	}
	for r, op := range x.Wiring.Op {
		// and the call applying the decorator a factory's call returns (HandlerOp), which the item registers at
		out[op], out[x.Wiring.HandlerOp[r]] = true, true
	}
	return out
}

// unresolvedCall reports whether call op i of f has a callee the index does not know: a call through an open dispatch,
// or one no catalogue rule states (stated) with an across gap (no facts of its callee's code) or an open callee set
// (an open call row, or an indirect call whose value's flow broke: its fallback node; calleeOpenBreaks' rows).
func (gr *Graph) unresolvedCall(f *fnInfo, i uint32, stated map[model.OpIx]bool) bool {
	v := f.value(i)
	if gr.Flags[v]&FlagOpenDispatch != 0 {
		return true
	}
	if stated[model.OpIx(i)] {
		return false
	}
	open := gr.Flags[v]&FlagGap != 0 || gr.hasFallback(v)
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		open = open || callKinds[gr.Fwd.Kind[e]] && callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation == 0 && gr.openCallRow(e)
	})
	return open
}

// handsFunction reports whether call op i of f is handed a function: an argument that is a function value
// (funcValued), or whose origins hold a repository callable (invokedCallables), or an object f makes (an options
// object, made in place or bound to a local the argument reads) a member of which f writes a function value into
// (memberFunction: kafkajs's run({ eachMessage: onOrder }), Temporal's Worker.create({ activities })).
func (gr *Graph) handsFunction(f *fnInfo, i uint32) bool {
	o := &f.b.Ops
	sp := o.Extra[i]
	for k, x := range f.b.Operands[sp.Off : sp.Off+sp.N] {
		if x == model.NoOperand || int(x) >= len(o.Kind) {
			continue
		}
		if gr.funcValued(f.value(uint32(x))) || gr.memberFunction(f, x) {
			return true
		}
		found := false
		gr.invokedCallables(f, i, uint32(3+k), func(*fnInfo) { found = true })
		if found {
			return true
		}
	}
	return false
}

// memberFunction reports whether operand x of f is an object f makes (a ConstructObject, through conversions, or a
// local a definition of which is one) a member of which f writes a function value into.
func (gr *Graph) memberFunction(f *fnInfo, x model.Operand) bool {
	o := &f.b.Ops
	through := func(x model.Operand) model.Operand {
		for steps := 0; steps < len(o.Kind) && o.Kind[x] == model.OpConvert && int(o.A[x]) < len(o.Kind); steps++ {
			x = o.A[x]
		}
		return x
	}
	x = through(x)
	objs := map[model.Operand]bool{}
	objs[x] = o.Kind[x] == model.OpConstructObject
	if o.Kind[x] == model.OpUse {
		for j, k := range o.Kind {
			if (k == model.OpDefine || k == model.OpAssign) && o.A[j] == o.A[x] && int(o.B[j]) < len(o.Kind) {
				if b := through(o.B[j]); o.Kind[b] == model.OpConstructObject {
					objs[b] = true
				}
			}
		}
	}
	for j, k := range o.Kind {
		if k == model.OpFieldWrite && objs[o.A[j]] && o.C[j] != model.NoOperand && int(o.C[j]) < len(o.Kind) && gr.funcValued(f.value(uint32(o.C[j]))) {
			return true
		}
	}
	return false
}
