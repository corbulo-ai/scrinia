package solidity

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// baseArgs are the arguments a contract gives one base's constructor, written in its `is` list (is B(a)) or on its
// constructor (constructor() B(a)).
type baseArgs struct {
	ref  typeRef
	args []arg
	pos  int // the base's position in the contract's linearisation (len: not found)
}

// ordered sorts base arguments by their base's position in the contract's linearisation, most derived first (solc's
// order of evaluation: proof solidity-order-3c), written order kept among equal positions.
func (x *bx) ordered(bs []baseArgs) { x.p.orderBases(ckey{x.f, x.tk.contract}, bs) }

func (p *plan) orderBases(self ckey, bs []baseArgs) {
	lin := p.linearize(self).declaring(self) // the known part where it is not all known
	for i := range bs {
		bs[i].pos = len(lin)
		for j, c := range lin {
			if c.file == bs[i].ref.file && c.name == bs[i].ref.name {
				bs[i].pos = j
			}
		}
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].pos < bs[j].pos })
}

// baseVal is the value of one base argument, with the base and the position of the parameter it is written for.
type baseVal struct {
	v     model.ValIx
	ref   typeRef
	param uint32
}

// evalBaseArgs evaluates base arguments, each wanted as its base constructor's parameter.
func (x *bx) evalBaseArgs(bs []baseArgs) []baseVal {
	var vals []baseVal
	for _, b := range bs {
		ps := x.p.ctorParams(b.ref)
		for i, a := range b.args {
			var w *st
			if i < len(ps) {
				w = x.p.stText(ps[i].Type, b.ref.file, b.ref.name, ps[i].Loc)
			}
			vals = append(vals, baseVal{x.exprWant(a.n, w), b.ref, uint32(i)})
		}
	}
	return vals
}

// isArgValues evaluates the base arguments of contract n's `is` list (the body of <bases>), in the linearisation's
// order of their bases.
func (x *bx) isArgValues(n treesitter.Node) []model.ValIx {
	specs, refs := x.p.isArgs(x.w, x.f, n)
	var bs []baseArgs
	for k, s := range specs {
		var args []arg
		for _, a := range x.named(s) {
			if x.w.kind(a) == "call_argument" {
				x.roots = append(x.roots, a)
				args = append(args, arg{n: a})
			}
		}
		bs = append(bs, baseArgs{ref: refs[k], args: args})
	}
	x.ordered(bs)
	var vals []model.ValIx
	for _, b := range x.evalBaseArgs(bs) {
		vals = append(vals, b.v)
	}
	return vals
}

// callSuper runs the rest of the creation (Solidity documentation, "Constructors", "Arguments for Base
// Constructors"; solc's order, proof solidity-order-3c): the arguments this contract gives its bases are evaluated —
// those written on the constructor, then (calling <bases>) those of the `is` list, each set in the order of its
// bases in the linearisation — then the constructor that follows this contract in the instance's linearisation runs
// (FuncRefSuper of constructor, on this), before the contract's initialisers and own code. Which constructor follows is
// the instance's: link's super node finds it, and the call is Open only where the linearisation is not all known. For
// which base each argument is written is the source's: the call carries them all, each with its base's constructor and
// parameter (model.ArgBaseConstructor), and none binds the constructor that runs next by its position.
func (x *bx) callSuper(n treesitter.Node) {
	var given []baseVal
	if x.tk.kind == taskCallable {
		_, invs := x.p.invocations(x.w, x.f, x.tk.contract, n)
		var bs []baseArgs
		for _, inv := range invs {
			x.roots = append(x.roots, inv)
			ref, _ := x.p.lookupType(x.f, x.tk.contract, x.w.invocationName(inv))
			bs = append(bs, baseArgs{ref: ref, args: x.callArgs(inv)})
		}
		x.ordered(bs)
		given = x.evalBaseArgs(bs)
	}
	if c, ok := x.node(x.tk.cstart, x.tk.cend); ok {
		if specs, refs := x.p.isArgs(x.w, x.f, c); len(specs) > 0 {
			bs := make([]baseArgs, len(specs)) // in the order <bases> returns their values (isArgValues)
			for k, s := range specs {
				bs[k].ref = refs[k]
				for _, a := range x.named(s) {
					if x.w.kind(a) == "call_argument" {
						bs[k].args = append(bs[k].args, arg{n: a})
					}
				}
			}
			x.ordered(bs)
			var rs []*st
			var of []baseVal
			for _, b := range bs {
				ps := x.p.ctorParams(b.ref)
				for i := range b.args {
					var t *st
					if i < len(ps) {
						t = x.p.stText(ps[i].Type, b.ref.file, b.ref.name, ps[i].Loc)
					}
					rs, of = append(rs, t), append(of, baseVal{ref: b.ref, param: uint32(i)})
				}
			}
			res := resultType(rs)
			this := x.typedV(x.b.Ops().Use(x.head(n, x.this.t), x.this.ix), x.this.t)
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(x.f), Recv: x.tk.contract, Name: basesName})
			ft := &st{k: kFunc, mems: rs, nres: len(rs)}
			fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(n), Prov: resolved, Type: x.p.intern(ft, x.b)}, model.FuncRefMethod, sym, model.NoOp)
			h := x.head(n, res)
			h.Prov, h.Flags = resolved, model.OpImplicit
			v := x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, this), res)
			for i, t := range rs {
				of[i].v = v
				if len(rs) > 1 {
					of[i].v = x.typedV(x.b.Ops().Extract(x.head(n, t), v, uint32(i)), t)
				}
			}
			given = append(given, of...)
		}
	}
	// the call names the constructor that follows this contract in its own linearisation (the known part when it is
	// not all known): link's super node resolves it per instance; this contract's own when none follows
	self := ckey{x.f, x.tk.contract}
	next := self
	lr := x.p.linearize(self)
	for _, c := range lr.declaring(self) {
		// a stub base's declarations hold no initialisers, so whether it has a constructor is not known: the call
		// names the stub's (a library's code, Open)
		if c != self && (x.p.hasConstructor(c) || x.p.isStub(c.file)) {
			next = c
			break
		}
	}
	if next == self && lr.why == model.ReasonInvalid && lr.fail == "" {
		return // no contract after this one declares a constructor (a default one does nothing): none runs
	}
	vals := make([]model.ValIx, len(given))
	for i, g := range given {
		vals[i] = g.v
	}
	prov := resolved
	if lr.why != model.ReasonInvalid {
		prov = open(lr.why)
	}
	this := x.typedV(x.b.Ops().Use(x.head(n, x.this.t), x.this.ix), x.this.t)
	if next == self {
		// a base that does not resolve may declare the constructor that runs next: the call names none, Open for why
		why := lr.why
		if why == model.ReasonInvalid {
			why = model.ReasonTypeCheckError // solc refuses the hierarchy
		}
		x.enterCall(n)
		call := x.typedV(x.b.OpaqueCall(translate.OpaqueSpec{Row: translate.Row{No: rDispatchedCall}, Kind: model.OpaqueCall, Reason: why,
			Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym, Type: x.p.intern(tVoid, x.b)},
			open(why), model.CallPlain, this, vals...), tVoid)
		x.baseArgRows(call, given)
		return
	}
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(next.file), Recv: next.name, Name: "constructor"})
	fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(n), Prov: prov, Type: x.p.intern(&st{k: kFunc}, x.b)}, model.FuncRefSuper, sym, this)
	h := x.head(n, tVoid)
	h.Prov, h.Flags = prov, model.OpImplicit
	x.baseArgRows(x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, this, vals...), tVoid), given)
}

// baseArgRows records for which base's constructor, and for which of its parameters, each argument of call is written.
func (x *bx) baseArgRows(call model.ValIx, given []baseVal) {
	for i, g := range given {
		ctor := model.NoSym
		if g.ref.name != "" {
			ctor = x.b.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(g.ref.file), Recv: g.ref.name, Name: "constructor"})
		}
		x.b.Ops().AddBaseArg(call, uint32(i), ctor, g.param)
	}
}

// hasConstructor reports a contract that declares a constructor: a written one (a function named like its contract
// before solc 0.5), or the one a contract without one has when it has initialisers or a contract base (prologue).
func (p *plan) hasConstructor(k ckey) bool {
	cf := p.contractOf(k)
	if cf == nil || cf.Kind != declContract && cf.Kind != declAbstract {
		return false
	}
	for _, f := range p.headers[k.file].Funcs {
		if f.Owner == k.name && (f.Kind == fnConstructor || f.Kind == fnFunction && f.Name == k.name) {
			return true
		}
	}
	if p.hasContractBase(k) {
		return true
	}
	for _, v := range cf.Vars {
		if v.Init && v.Space != spaceConstant {
			return true
		}
	}
	return false
}
