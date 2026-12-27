package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The network run's reading of a client call's operand, or of a member of the object it is (an init's method, a
// config's url), in the callable the call is in: the object found by the operand's parameter-bounded origins
// (queries/endpoint-origins.json) wherever it is made (the call's callable, a callee that returns it), its member the
// one written there, or copied into it from another object ({...options, headers}: the copied object's member, read
// the same way). An object that is a parameter of the callable is a hole: each call site fills it with what it
// passes (network_template.go).

// valAlt is one way an operand (or its member) is made: the value node, reached under stack (the sites entered from
// the operand's callable down to the node's, outermost first), and the operand it is there (site: the call's own
// operand, or the value operand of the member's write); or no member (absent: the object states none); or a value
// not known; or a hole: the parameter whose OpParam op is at (with member: that member of it) of the operand's
// callable.
type valAlt struct {
	node            uint32
	site            operandSite
	stack           []uint32
	absent, unknown bool
	hole            bool
	fn              uint32
	at              model.OpIx
	member          string
}

// operandSite is operand slot of op op of callable fn (model.Body.CallOperand numbering).
type operandSite struct {
	fn   uint32
	op   model.OpIx
	slot uint32
}

// under is va reached through stack, outside its own.
func (va valAlt) under(stack []uint32) valAlt {
	if len(stack) > 0 {
		va.stack = append(append([]uint32{}, stack...), va.stack...)
	}
	return va
}

// texts is the shape of the text alternative va holds, in the operand's callable: a node's text read in its own
// callable, its holes filled through the sites the alternative was reached under, innermost first.
func (nr *networkRun) texts(va valAlt) (texpr, error) {
	switch {
	case va.hole:
		return nr.ex.hole(va.fn, va.at, va.member), nil
	case va.unknown || va.absent:
		return valueText, nil
	}
	e, err := nr.text(va.node)
	if err != nil {
		return 0, err
	}
	for i := len(va.stack) - 1; i >= 0; i-- {
		if e, _, err = nr.fillShape(e, va.stack[i]); err != nil {
			return 0, err
		}
	}
	return e, nil
}

// receiverMemberWrite is the argument library call op c of f writes into member (the key of a field path) of its
// receiver, as the call's rule states it (an EndMemory row through operand slot 1 naming the member, of the argument's
// own value): its operand slot and value. ok false where no row, or more than one, writes the member.
func receiverMemberWrite(f *fnInfo, c uint32, member model.KeyHash) (slot uint32, v model.Operand, ok bool) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, c)
	n := -1
	for r := lo; r < hi; r++ {
		if l.End[r] != model.EndMemory || l.To[r] != 1 || l.Flags[r]&model.LibFieldPath == 0 || l.Flags[r]&model.LibFieldFrom != 0 ||
			l.Field[r] != member {
			continue
		}
		if n >= 0 || l.Pass[r] != model.PassValue || l.From[r] == model.NoIndex {
			return 0, 0, false
		}
		n = r
	}
	if n < 0 {
		return 0, 0, false
	}
	v, ok = f.b.CallOperand(model.OpIx(c), l.From[n])
	return l.From[n], v, ok && int(v) < len(f.b.Ops.Kind)
}

// resultMemberSlot is the operand slot of the argument whose value the library call that value node n is the result
// of (the call itself, or the Extract of its result 0) writes into the result's member name, as the call's rule states
// it (one EndResult row to result 0 naming the member, of the argument's own value); NoIndex for any other node.
func (nr *networkRun) resultMemberSlot(n uint32, name string) uint32 {
	gr := nr.gr
	call := n
	if rc := gr.resultCall(n); rc != model.NoIndex {
		call = rc
	}
	f, op, ok := gr.opOf(call)
	if !ok || f.b.Ops.Kind[op] != model.OpCall {
		return model.NoIndex
	}
	member := catalog.Key("field:" + name)
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, op)
	slot := model.NoIndex
	for r := lo; r < hi; r++ {
		if l.End[r] != model.EndResult || l.To[r] != 0 || l.Flags[r]&model.LibFieldPath == 0 || l.Flags[r]&model.LibFieldFrom != 0 ||
			l.Field[r] != member {
			continue
		}
		if slot != model.NoIndex || l.Pass[r] != model.PassValue || l.From[r] == model.NoIndex {
			return model.NoIndex
		}
		slot = l.From[r]
	}
	return slot
}

// valueAlts are the ways operand slot s of call op c of f is made, or, with field, the member of that name of the
// object the operand is.
func (nr *networkRun) valueAlts(f *fnInfo, c model.OpIx, s uint32, field model.StrIx) ([]valAlt, error) {
	if s == model.NoIndex {
		return []valAlt{{unknown: true}}, nil
	}
	v, ok := nr.operand(f, c, s)
	if !ok {
		return []valAlt{{unknown: true}}, nil
	}
	if field == model.NoStr {
		return []valAlt{{node: v, site: operandSite{fn: nr.gr.Owner[v], op: c, slot: s}}}, nil
	}
	return nr.memberAlts(v, f.x.Strings.At(field), map[uint32]bool{})
}

// fieldWriteValue is the operand slot of a FieldWrite op that is the value written (its C).
const fieldWriteValue = 2

// memberSearch is one member search (memberAlts): the object value node and the member's name.
type memberSearch struct {
	v    uint32
	name string
}

// memberAlts are the ways member name of the object value node v is made: per object v's parameter-bounded origins
// reach, its member there (objectMember); a parameter of v's own callable is a hole of that member; any other origin
// is not known. onPath are the objects being read (an object copied into itself: not known).
//
// A search's answer is shared with every later search of the same value and member, unless a search under it was cut
// because its object was already being read on the path (a cycle): that answer depends on the path and is computed
// again each time. Without sharing, an object made of two spreads of objects each made of two spreads of the level
// below was searched once per path: 2ⁿ⁺¹+1 origin questions through n levels. Sharing changes no answer
// (TestNetworkMembers_sharedIsWhole).
func (nr *networkRun) memberAlts(v uint32, name string, onPath map[uint32]bool) ([]valAlt, error) {
	ms := memberSearch{v: v, name: name}
	if nr.members != nil {
		if out, ok := nr.members[ms]; ok {
			return slices.Clone(out), nil
		}
	}
	cuts := nr.memberCuts
	out, err := nr.searchMembers(v, name, onPath)
	if err == nil && nr.members != nil && nr.memberCuts == cuts {
		nr.members[ms] = slices.Clone(out)
	}
	return out, err
}

// searchMembers is memberAlts' search.
func (nr *networkRun) searchMembers(v uint32, name string, onPath map[uint32]bool) ([]valAlt, error) {
	gr := nr.gr
	sp, err := nr.originPaths(v, originObject)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the origins of the object at %s: %w", gr.NodeID(v), err)
	}
	var out []valAlt
	ends := sp.paths
	// the library calls whose rule writes the member into their result: the origins run on into their inputs, which
	// the member read accounts for (the argument the member is), so an input of one is no end of its own here
	made := map[uint32]bool{}
	for _, end := range ends {
		if gr.Kinds[end.node] == KindValue && nr.resultMemberSlot(end.node, name) != model.NoIndex {
			made[end.node] = true
		}
	}
	input := func(n uint32) bool {
		in := false
		gr.Fwd.Edges(n, graphaccess.FamOperand, func(k uint32) { in = in || made[gr.Fwd.To[k]] })
		return in
	}
	// the objects made where the origins end (ConstructObject): a value written into a member of one is an end too
	// (the origins of an object run into what is written into it), which objectMember accounts for, as the member's
	// write (Go's kafka.ReaderConfig{Topic: "orders"}: the literal "orders" is the member, no other way it is made)
	objects := map[uint32]bool{}
	for _, end := range ends {
		if gr.Kinds[end.node] == KindValue && gr.Op[end.node] == model.OpConstructObject {
			objects[end.node] = true
		}
	}
	member := func(n uint32) bool {
		in := false
		gr.Fwd.Edges(n, graphaccess.FamOperand, func(k uint32) {
			g, i, ok := gr.opOf(gr.Fwd.To[k])
			if ok && g.b.Ops.Kind[i] == model.OpFieldWrite && g.b.Ops.C[i] != model.NoOperand && g.value(uint32(g.b.Ops.C[i])) == n &&
				objects[g.value(uint32(g.b.Ops.A[i]))] {
				in = true
			}
		})
		return in
	}
	for _, end := range ends {
		n := end.node
		if !made[n] && len(made) > 0 && input(n) || len(objects) > 0 && !objects[n] && member(n) {
			continue
		}
		switch {
		case gr.Kinds[n] == KindValue && gr.Op[n] == model.OpConstructObject:
			alts, err := nr.objectMember(n, name, onPath)
			if err != nil {
				return nil, err
			}
			for _, a := range alts {
				out = append(out, a.under(end.stack))
			}
		case made[n]:
			// the result of a library call whose rule writes the member from an argument (asynq.NewTask's typename)
			call := n
			if rc := gr.resultCall(n); rc != model.NoIndex {
				call = rc
			}
			f, op, _ := gr.opOf(call)
			alts, err := nr.valueAlts(f, model.OpIx(op), nr.resultMemberSlot(n, name), model.NoStr)
			if err != nil {
				return nil, err
			}
			for _, a := range alts {
				out = append(out, a.under(end.stack))
			}
		case len(end.stack) == 0 && gr.isHoleEnd(sp, n):
			_, op, _ := gr.opOf(n)
			out = append(out, valAlt{hole: true, fn: gr.Owner[n], at: model.OpIx(op), member: name})
		case len(sp.ends[n]) > 0:
			out = append(out, valAlt{unknown: true})
		}
	}
	return out, nil
}

// objectMember is the member name of the object made at node obj (a ConstructObject), in the callable that makes
// it: its uses there write members (a FieldWrite), copy every member of another object into it (a CopyMembers of
// form All) or hand it to calls; in op order, a write of the member gives its value and a copy gives the copied
// object's member where that object has one (memberAlts), the earlier one where it has none. Written twice, or
// used otherwise (another write may set the member), it is not known; written and copied by none, it is absent.
func (nr *networkRun) objectMember(obj uint32, name string, onPath map[uint32]bool) ([]valAlt, error) {
	gr := nr.gr
	if onPath[obj] {
		nr.memberCuts++
		return []valAlt{{unknown: true}}, nil
	}
	onPath[obj] = true
	defer delete(onPath, obj)
	f, x, ok := gr.opOf(obj)
	if !ok {
		return []valAlt{{unknown: true}}, nil
	}
	o := &f.b.Ops
	type use struct {
		op    uint32
		write bool
		value uint32 // the value written (FieldWrite's operand slot 2, C, or a call's argument), or the object copied
		slot  uint32 // the operand slot of op the value written is
	}
	var uses []use
	known, writes := true, 0
	member := catalog.Key("field:" + name)
	// visit reads one use of the object, held by value node base (the object's own op, or a read of the one local
	// it is bound to)
	var objectUse func(i uint32, ok bool, x uint32)
	var visit func(base uint32, x uint32) func(k uint32)
	visit = func(base uint32, x uint32) func(k uint32) {
		return func(k uint32) {
			_, i, ok := gr.opOf(gr.Fwd.To[k])
			if ok && o.Kind[i] == model.OpDefine && o.B[i] == model.Operand(x) && base == obj {
				// bound to a local: the object's uses are the local's reads and the uses of its address (&w, as
				// origins follows it to the local's cells), when the local is bound once and nothing else reaches its
				// storage (a closure capturing it)
				l, onlyDef := uint32(o.A[i]), true
				var reads []uint32 // the local's reads and its addresses (&w: a pointer-receiver call's receiver), whose uses are the object's
				for j, kd := range o.Kind {
					switch {
					case kd == model.OpAddrLocal && uint32(o.A[j]) == l:
						reads = append(reads, uint32(j))
					case (kd == model.OpDefine || kd == model.OpAssign) && uint32(o.A[j]) == l && uint32(j) != i:
						onlyDef = false
					case kd == model.OpClosure && slices.Contains(f.b.Operands[o.Extra[j].Off:o.Extra[j].Off+o.Extra[j].N], model.Operand(l)):
						onlyDef = false
					case kd == model.OpUse && uint32(o.A[j]) == l:
						reads = append(reads, uint32(j))
					}
				}
				if !onlyDef {
					known = false
					return
				}
				for _, j := range reads {
					gr.Fwd.Edges(f.value(j), graphaccess.FamOperand, visit(f.value(j), j))
				}
				return
			}
			objectUse(i, ok, x)
		}
	}
	objectUse = func(i uint32, ok bool, x uint32) {
		switch {
		case !ok:
			known = false
		case o.Kind[i] == model.OpCall && o.B[i] == model.Operand(x):
			// the object is the receiver of a library call whose rule writes the member from an argument (a
			// constructor storing what it is given: new Event(type) writes type, new Queue(name) name): that argument
			if slot, v, ok := receiverMemberWrite(f, i, member); ok {
				writes++
				uses = append(uses, use{op: i, write: true, value: f.value(uint32(v)), slot: slot})
			}
		case o.Kind[i] == model.OpCall || o.Kind[i] == model.OpOpaqueCall:
		case o.Kind[i] == model.OpFieldWrite && o.A[i] == model.Operand(x):
			sym := uint32(o.B[i])
			if sym < uint32(len(f.b.Syms.Name)) && f.b.Syms.Name[sym] != model.NoStr && f.b.Strings.At(f.b.Syms.Name[sym]) == name {
				writes++
				uses = append(uses, use{op: i, write: true, value: f.value(uint32(o.C[i])), slot: fieldWriteValue})
			}
		case o.Kind[i] == model.OpCopyMembers && o.A[i] == model.Operand(x) && o.Sub[i] == uint8(model.CopyAll):
			uses = append(uses, use{op: i, value: f.value(uint32(o.B[i]))})
		case o.Kind[i] == model.OpCopyMembers && o.B[i] == model.Operand(x):
		default:
			known = false // the object is used otherwise: another write may set the member
		}
	}
	gr.Fwd.Edges(obj, graphaccess.FamOperand, visit(obj, x))
	if !known || writes > 1 {
		return []valAlt{{unknown: true}}, nil
	}
	slices.SortFunc(uses, func(a, b use) int { return int(a.op) - int(b.op) })
	state := []valAlt{{absent: true}}
	for _, u := range uses {
		if u.write {
			state = []valAlt{{node: u.value, site: operandSite{fn: gr.Owner[obj], op: model.OpIx(u.op), slot: u.slot}}}
			continue
		}
		copied, err := nr.memberAlts(u.value, name, onPath)
		if err != nil {
			return nil, err
		}
		var next []valAlt
		for _, c := range copied {
			if !c.absent {
				next = append(next, c)
				continue
			}
			next = append(next, state...) // the copied object has no such member: the earlier one
		}
		state = next
	}
	return state, nil
}
