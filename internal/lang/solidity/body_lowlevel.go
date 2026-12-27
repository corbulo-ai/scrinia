package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// lowLevelCall is a.call(d), a.delegatecall(d), a.staticcall(d), a.send(v), a.transfer(v) (Solidity documentation,
// "Members of Addresses"): code at an address, outside code — an opaque call (OutsideCode) naming the address
// member, the address its receiver, the options and send's or transfer's amount bound by their forms. call,
// delegatecall and staticcall yield (bool success, bytes data), send yields success; delegatecall runs the code on
// this contract's storage (OpDelegated). transfer reverts when the call fails, forwarding the callee's revert data
// (solc --ir: `if iszero(call(…)) { revert_forward_1() }`): its failure is the exceptional exit raising that data.
func (x *bx) lowLevelCall(n, _ treesitter.Node, recv model.ValIx, name string) model.ValIx {
	opts := x.takeOptions()
	var vals []model.ValIx
	forms := map[int]model.ArgForm{}
	for _, a := range x.callArgs(n) {
		if name == "send" || name == "transfer" {
			forms[len(vals)] = model.ArgTransferValue
			vals = append(vals, x.exprWant(a.n, tUint256))
			continue
		}
		vals = append(vals, x.exprWant(a.n, elemT("bytes").withLoc("memory")))
	}
	for _, o := range opts {
		forms[len(vals)] = o.form
		vals = append(vals, o.v)
	}
	data := elemT("bytes").withLoc("memory")
	t := &st{k: kTuple, mems: []*st{tBool, data}}
	if name == "send" {
		t = tBool
	}
	var flags model.OpFlags
	if name == "delegatecall" || name == "callcode" {
		flags = model.OpDelegated
	}
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: BuiltinPackage, Recv: "address", Name: name})
	h := model.OpHead{Site: x.site(n), Prov: open(model.ReasonOutsideCode), Type: x.p.intern(t, x.b), Flags: flags}
	o := x.b.Ops().AddOpaque(model.OpaqueSpec{Kind: model.OpaqueCall, Reason: model.ReasonOutsideCode,
		Construct: model.ConstructID{Lang: ID, Row: rLowLevel}, Open: model.LayerValue | model.LayerCall | model.LayerControl,
		Site: x.site(n), Sym: sym})
	v := x.typedV(x.b.Ops().OpaqueCall(h, model.CallPlain, o, recv, vals...), t)
	x.b.Ops().SetOpaqueOp(o, v)
	for i := range vals {
		if f, ok := forms[i]; ok {
			x.b.Ops().AddCallArg(v, uint32(i), f)
		}
	}
	x.ctxRow(n, rLowLevel)
	if name != "transfer" {
		return v
	}
	okv := x.typedV(x.b.Ops().Extract(x.head(n, tBool), v, 0), tBool)
	cont, fail := x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(n), syn, okv, cont, fail)
	x.b.Start(fail)
	x.raise(n, x.typedV(x.b.Ops().Extract(x.head(n, data), v, 1), data))
	x.b.Start(cont)
	return model.NoOp
}

// create is new C{salt: s, value: v}(…) (Solidity documentation, "Creating Contracts via new"): a fresh instance of
// C (ConstructObject.New), its constructor run on it with the arguments and the options (value, salt) bound by their
// forms — resolved Exact when C has a constructor (written, or the default one for its initialisers or bases);
// a contract with none runs no code of its own. The instance is the expression's value.
func (x *bx) create(n, callee treesitter.Node, t *st) model.ValIx {
	opts := x.takeOptions()
	obj := x.typedV(x.b.Ops().ConstructObject(x.head(callee, t), model.ObjectNew), t)
	var cands []fnRef
	for _, f := range x.p.funcsOf(t.ref.file, t.ref.name, "constructor") {
		if f.Kind == fnConstructor {
			cands = append(cands, fnRef{owner: ckey{t.ref.file, t.ref.name}, kind: t.ref.kind, f: f})
		}
	}
	args := x.callArgs(n)
	var ch chosen
	switch {
	case len(cands) > 0:
		ch = x.resolveArgs(n, cands, args, nil)
	case x.p.hasCtor(ckey{t.ref.file, t.ref.name}):
		ch = chosen{ok: len(args) == 0}
	default:
		// No constructor runs. A salt only chooses the instance's address (CREATE2), which no code of C reads, so
		// it binds nothing; any other option (value) on a contract without a payable constructor does not compile.
		for _, o := range opts {
			if o.form != model.ArgSalt {
				x.fail("line %d: options on the creation of %s, which has no constructor (%v)", x.w.line(n.Start()), t.ref.name, o.form)
			}
		}
		return obj
	}
	if !ch.ok {
		x.unselected(n, callee, ch.vals)
		return obj
	}
	nargs := len(ch.vals)
	ch.vals = append(ch.vals, optValues(opts)...)
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(t.ref.file), Recv: t.ref.name, Name: "constructor"}
	v := x.callTo(n, callee, ch, sym, model.FuncRefMethod, obj, resolved, 0)
	x.withOptions(v, nargs, opts)
	return obj
}

// hasCtor reports a contract with a constructor callable: written, or the default one a contract with initialisers
// or a contract base has (body_tasks.go prologue).
func (p *plan) hasCtor(k ckey) bool {
	for _, f := range p.funcsOf(k.file, k.name, "constructor") {
		if f.Kind == fnConstructor {
			return true
		}
	}
	if c := p.contractOf(k); c != nil {
		for _, v := range c.Vars {
			if v.Init && v.Space != spaceConstant {
				return true
			}
		}
	}
	return p.hasContractBase(k)
}
