package solidity

import (
	"math/big"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// yulBuiltin is a call of an EVM builtin (Solidity documentation, "EVM Dialect"): an operator, a read of the
// environment (3e's declarations), a storage access, a call or creation of outside code, an exit, or a builtin call
// of the yul receiver in the language's builtin package (memory, logs, the last call's return data, the pure word
// functions the catalogue states).
func (x *bx) yulBuiltin(c, fn treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	if k, ok := yulOps[name]; ok && len(args) == 2 {
		a, b := x.yulWord(args[0], x.yulExpr(args[0])), x.yulWord(args[1], x.yulExpr(args[1]))
		if name == "shl" || name == "shr" {
			a, b = b, a // shl(s, v) is v << s
		}
		t := tWord
		if k == model.OperatorLt || k == model.OperatorGt || k == model.OperatorEq {
			t = tBool
		}
		return x.typedV(x.b.Ops().Operator(x.head(c, t), k, a, b), t)
	}
	switch name {
	case "not":
		a := x.yulWord(args[0], x.yulExpr(args[0]))
		return x.typedV(x.b.Ops().Operator(x.head(c, tWord), model.OperatorBitNot, a, model.NoOp), tWord)
	case "iszero":
		a := x.yulWord(args[0], x.yulExpr(args[0]))
		zero := x.typedV(x.b.Ops().Literal(x.implicit(c, tWord), x.b.Lit(model.LitInt, 0, "0"), model.NoSym), tWord)
		return x.typedV(x.b.Ops().Operator(x.head(c, tBool), model.OperatorEq, a, zero), tBool)
	case "pop":
		x.yulExpr(args[0]) // evaluated, discarded
		return model.NoOp
	case "address":
		return x.yulSelf(c)
	case "selfbalance":
		return x.envRead(c, rYulCall, "address", "balance", tWord, x.yulSelf(c))
	case "sload", "tload", "sstore", "tstore":
		x.ctxRow(fn, rYulStorage)
		return x.yulStorage(c, fn, name, args)
	case "call", "callcode", "delegatecall", "staticcall", "create", "create2":
		x.ctxRow(fn, rYulCall)
		return x.yulOutside(c, name, args)
	case "revert":
		x.ctxRow(fn, rYulHalt)
		p, s := x.yulWord(args[0], x.yulExpr(args[0])), x.yulWord(args[1], x.yulExpr(args[1]))
		bt := elemT("bytes").withLoc("memory")
		data := x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: rYulHalt}, Kind: model.OpaqueValue,
			Reason: model.ReasonUnsafeAccess, Open: model.LayerValue, Site: x.site(c), Sym: model.NoSym, Type: x.p.intern(bt, x.b)},
			open(model.ReasonUnsafeAccess), p, s), bt)
		x.raise(c, data)
		x.b.Ensure()
		return model.NoOp
	case "invalid":
		x.ctxRow(fn, rYulHalt)
		x.raise(c, x.typedV(x.b.Ops().Zero(x.head(c, tEmptyData)), tEmptyData))
		x.b.Ensure()
		return model.NoOp
	}
	var vals []model.ValIx
	for _, a := range args {
		vals = append(vals, x.yulWord(a, x.yulExpr(a)))
	}
	if e, ok := yulEnv[name]; ok {
		return x.yulEnvCall(c, fn, e[0], e[1], vals)
	}
	if yulHalt[name] {
		x.ctxRow(fn, rYulHalt)
	}
	res := tWord
	if yulNoResult[name] {
		res = tVoid
	}
	return x.yulCallOf(c, fn, "yul", name, res, vals)
}

// yulEnvCall is an environment builtin: the call of the declaration a Solidity name reads (3e).
func (x *bx) yulEnvCall(c, fn treesitter.Node, recv, name string, vals []model.ValIx) model.ValIx {
	return x.yulCallOf(c, fn, recv, name, tWord, vals)
}

// yulCallOf is a builtin call recv.name(vals…) in the language's builtin package, the callee anchored at fn.
func (x *bx) yulCallOf(c, fn treesitter.Node, recv, name string, res *st, vals []model.ValIx) model.ValIx {
	ps := make([]*st, len(vals))
	for i, v := range vals {
		ps[i] = x.typeOf(v)
	}
	rs := []*st{}
	if res != tVoid {
		rs = []*st{res}
	}
	ch := chosen{ps: ps, rs: rs, vals: vals, ok: true}
	return x.callTo(c, fn, ch, translate.SymSpec{Kind: model.SymFunction, Pkg: BuiltinPackage, Recv: recv, Name: name},
		model.FuncRefFunction, model.NoOp, resolved, 0)
}

// yulSelf is address(): the contract's own address, the receiver converted as address(this) is; in a Yul function
// (no receiver) the builtin's call.
func (x *bx) yulSelf(c treesitter.Node) model.ValIx {
	this, ok := x.thisLocal()
	if !ok {
		return x.yulCallOf(c, c, "yul", "address", tWord, nil)
	}
	tv := x.typedV(x.b.Ops().Use(x.head(c, this.t), this.ix), this.t)
	return x.typedV(x.b.Ops().Convert(x.head(c, tAddress), model.ConvertTypeOnly, tv), tAddress)
}

// yulOutside is call, callcode, delegatecall, staticcall (the address their receiver; gas bound by GasLimit, the
// value by TransferValue; delegatecall and callcode run the code on this contract's storage: OpDelegated), create
// and create2 (TransferValue, Salt): opaque calls of outside code (Solidity documentation, "EVM Dialect"), their
// results words (success, or the new address).
func (x *bx) yulOutside(c treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	vals := make([]model.ValIx, len(args))
	for i, a := range args {
		vals[i] = x.yulWord(a, x.yulExpr(a))
	}
	recv := model.NoOp
	forms := map[int]model.ArgForm{}
	var flags model.OpFlags
	switch name {
	case "create":
		forms[0] = model.ArgTransferValue
	case "create2":
		forms[0], forms[3] = model.ArgTransferValue, model.ArgSalt
	default:
		if len(vals) < 2 {
			x.fail("line %d: %s with %d arguments", x.w.line(c.Start()), name, len(vals))
			return model.NoOp
		}
		recv, vals = vals[1], append([]model.ValIx{vals[0]}, vals[2:]...)
		forms[0] = model.ArgGasLimit
		if name == "call" || name == "callcode" {
			forms[1] = model.ArgTransferValue
		}
		if name == "delegatecall" || name == "callcode" {
			flags = model.OpDelegated
		}
	}
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: BuiltinPackage, Recv: "yul", Name: name})
	h := model.OpHead{Site: x.site(c), Prov: open(model.ReasonOutsideCode), Type: x.p.intern(tWord, x.b), Flags: flags}
	o := x.b.Ops().AddOpaque(model.OpaqueSpec{Kind: model.OpaqueCall, Reason: model.ReasonOutsideCode,
		Construct: model.ConstructID{Lang: ID, Row: rYulCall}, Open: model.LayerValue | model.LayerCall | model.LayerControl,
		Site: x.site(c), Sym: sym})
	v := x.typedV(x.b.Ops().OpaqueCall(h, model.CallPlain, o, recv, vals...), tWord)
	x.b.Ops().SetOpaqueOp(o, v)
	for i := range vals {
		if f, ok := forms[i]; ok {
			x.b.Ops().AddCallArg(v, uint32(i), f)
		}
	}
	return v
}

// yulStorage is sload/sstore (persistent storage) or tload/tstore (transient): the cell of the state variable the
// slot names when that is provable, else the instance's storage member the slot word names (Solidity documentation,
// "Layout of State Variables in Storage"; proof solidity-order-yul):
//   - x.slot of a variable filling its slot (32 bytes: alone in it in every contract's layout): its cell, Exact;
//   - x.slot of a value variable alone in its slot in this contract's layout, or a numeric slot holding one: its cell,
//     Open OutsideCode (a contract deriving from this one may pack another variable into the slot or lay storage
//     out differently);
//   - any other slot (computed, shared by variables, a mapping's or array's head, the other space's, none): the
//     member of this the word names, Open DynamicName.
func (x *bx) yulStorage(c, fn treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	transient := name == "tload" || name == "tstore"
	write := name == "sstore" || name == "tstore"
	this, ok := x.thisLocal()
	if !ok { // a Yul function, or code with no instance: the builtin's call
		vals := make([]model.ValIx, len(args))
		for i, a := range args {
			vals[i] = x.yulWord(a, x.yulExpr(a))
		}
		res := tWord
		if write {
			res = tVoid
		}
		return x.yulCallOf(c, fn, "yul", name, res, vals)
	}
	if slot, ok := x.proxySlot(args[0], transient); ok {
		base := x.typedV(x.b.Ops().Use(x.head(c, this.t), this.ix), this.t)
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: BuiltinPackage, Recv: slotRecv, Name: slot.Name})
		if write {
			val := x.yulWord(args[1], x.yulExpr(args[1]))
			x.b.Ops().FieldWrite(x.stmt(c, resolved), model.AssignCopy, base, sym, val)
			return model.NoOp
		}
		h := x.head(c, tWord)
		h.Prov = resolved
		return x.typedV(x.b.Ops().FieldRead(h, base, sym), tWord)
	}
	e, prov, cell := x.yulCell(args[0], transient)
	var key model.ValIx
	if !cell {
		key = x.yulWord(args[0], x.yulExpr(args[0]))
	}
	var val model.ValIx
	if write {
		val = x.yulWord(args[1], x.yulExpr(args[1]))
	}
	base := x.typedV(x.b.Ops().Use(x.head(c, this.t), this.ix), this.t)
	if cell {
		r := nameRef{kind: refState, owner: e.decl, v: x.varOf(e)}
		t := x.p.stText(r.v.Type, e.decl.file, e.decl.name, "storage")
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(e.decl.file), Recv: e.decl.name, Name: e.name})
		if write {
			h := x.stmt(c, prov)
			x.b.Ops().FieldWrite(h, model.AssignCopy, base, sym, x.yulAs(args[1], val, t))
			return model.NoOp
		}
		h := x.head(c, t)
		h.Prov = prov
		return x.typedV(x.b.Ops().FieldRead(h, base, sym), t)
	}
	dyn := open(model.ReasonDynamicName)
	if write {
		x.b.Ops().ElemWrite(x.stmt(c, dyn), model.StoreMember, base, key, val)
		return model.NoOp
	}
	h := x.head(c, tWord)
	h.Prov = dyn
	return x.typedV(x.b.Ops().ElemRead(h, model.ElemMember, base, key), tWord)
}

// proxySlot is the EIP-1967 slot a persistent storage access names (proxyslots.go): a literal word, or a
// constant whose value is one, equal to the implementation, admin or beacon slot's word. Such an access is that slot's
// own cell of the instance (solidity:builtin eip1967.<name>), Exact: the word is the same in every contract, so every
// read and write of it in the instance's code is one cell, and no state variable of the layout lies there (EIP-1967
// chose words with no known preimage; a contract whose own layout places a variable at the word is checked and is
// not read so). ok false for any other slot.
func (x *bx) proxySlot(arg treesitter.Node, transient bool) (proxySlotFact, bool) {
	if transient {
		return proxySlotFact{}, false
	}
	var w *big.Int
	switch x.w.kind(arg) {
	case "yul_decimal_number", "yul_hex_number":
		v, ok := new(big.Int).SetString(x.w.text(arg), 0)
		if !ok {
			return proxySlotFact{}, false
		}
		w = v
	case "yul_identifier", "yul_path":
		segs := x.yulSegs(arg)
		if len(segs) != 1 {
			return proxySlotFact{}, false
		}
		if _, local := x.lookupLocal(segs[0]); local {
			return proxySlotFact{}, false
		}
		r := x.lookup(segs[0])
		if r.kind != refConst || r.v == nil || r.v.Value == "" {
			return proxySlotFact{}, false
		}
		v, ok := new(big.Int).SetString(r.v.Value, 10)
		if !ok {
			return proxySlotFact{}, false
		}
		w = v
	default:
		return proxySlotFact{}, false
	}
	slot, ok := eip1967SlotOf(w)
	if !ok {
		return proxySlotFact{}, false
	}
	if x.tk.contract != "" {
		for _, e := range x.p.layout(ckey{x.f, x.tk.contract}).entries {
			if !e.transient && e.slot.Cmp(slot.Word) == 0 {
				return proxySlotFact{}, false
			}
		}
	}
	return slot, true
}

// yulCell is the state variable a slot argument names, and the provenance of the access: by x.slot or a numeric
// slot (yulStorage's rules); ok false for a storage member named by a word.
func (x *bx) yulCell(arg treesitter.Node, transient bool) (slotEntry, model.Provenance, bool) {
	if x.tk.contract == "" {
		return slotEntry{}, model.Provenance{}, false
	}
	lr := x.p.layout(ckey{x.f, x.tk.contract})
	if lr.why != model.ReasonInvalid {
		return slotEntry{}, model.Provenance{}, false
	}
	var e slotEntry
	byName := false
	switch x.w.kind(arg) {
	case "yul_path":
		segs := x.yulSegs(arg)
		if len(segs) != 2 || segs[1] != "slot" {
			return slotEntry{}, model.Provenance{}, false
		}
		if _, local := x.lookupLocal(segs[0]); local {
			return slotEntry{}, model.Provenance{}, false
		}
		var ok bool
		if e, ok = x.layoutOf(segs[0]); !ok {
			return slotEntry{}, model.Provenance{}, false
		}
		byName = true
	case "yul_decimal_number", "yul_hex_number":
		k, ok := new(big.Int).SetString(x.w.text(arg), 0)
		if !ok {
			return slotEntry{}, model.Provenance{}, false
		}
		found := false
		for _, c := range lr.entries {
			if c.transient == transient && c.slot.Cmp(k) == 0 && c.offset == 0 {
				e, found = c, true
			}
		}
		if !found {
			return slotEntry{}, model.Provenance{}, false
		}
	default:
		return slotEntry{}, model.Provenance{}, false
	}
	if e.transient != transient {
		return slotEntry{}, model.Provenance{}, false
	}
	v := x.varOf(e)
	sz, why := x.p.sizeOf(e.decl.file, e.decl.name, v.Type, map[*typeFact]bool{})
	if why != model.ReasonInvalid || !sz.value {
		return slotEntry{}, model.Provenance{}, false
	}
	for _, o := range lr.entries {
		if o.transient == e.transient && o.slot.Cmp(e.slot) == 0 && (o.decl != e.decl || o.name != e.name) {
			return slotEntry{}, model.Provenance{}, false // the slot holds another variable too
		}
	}
	if byName && sz.bytes == slotBytes {
		return e, resolved, true
	}
	return e, open(model.ReasonOutsideCode), true
}

// varOf is a layout entry's variable.
func (x *bx) varOf(e slotEntry) *varFact {
	cf := x.p.contractOf(e.decl)
	for i := range cf.Vars {
		if cf.Vars[i].Name == e.name {
			return &cf.Vars[i]
		}
	}
	x.fail("layout names %s.%s, which its contract does not declare", e.decl.name, e.name)
	return &varFact{Name: e.name}
}
