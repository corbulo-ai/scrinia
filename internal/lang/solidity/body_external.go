package solidity

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// option is one call option written on a call ({value: v, gas: g, salt: s}).
type option struct {
	name string
	n    treesitter.Node
}

// optVal is an evaluated call option: its value and the argument form it binds by (model.ArgForm).
type optVal struct {
	v    model.ValIx
	form model.ArgForm
}

// optionForms are the argument forms of Solidity's call options (Solidity documentation, "External Function
// Calls": value and gas; "Salted contract creations": salt).
var optionForms = map[string]model.ArgForm{"value": model.ArgTransferValue, "gas": model.ArgGasLimit, "salt": model.ArgSalt}

// optionsCall is f{value: v, gas: g, salt: s}(…): the call of what the options are written on, the options
// evaluated after its receiver and passed after its arguments, each bound by its form (model.CallArgs).
func (x *bx) optionsCall(n, callee treesitter.Node) model.ValIx {
	fn, _ := callee.Field(x.fl.typ)
	saved := x.opts
	x.opts = nil
	for _, c := range x.named(callee) {
		if x.w.kind(c) == "struct_field_assignment" {
			nm, _ := c.Field(x.fl.name)
			v, _ := c.Field(x.fl.value)
			x.opts = append(x.opts, option{name: x.w.text(nm), n: v})
		}
	}
	x.ctxRow(n, rCallOptions)
	v := x.callOf(n, x.unwrap(fn))
	if x.opts != nil {
		x.fail("line %d: call options on a call that takes none", x.w.line(n.Start()))
	}
	x.opts = saved
	return v
}

// takeOptions evaluates the options written on the call being translated (none: nil). They are taken before
// any is evaluated: an option's value may itself be a call (value: fees.quote()), which takes the options
// written on it, never these again.
func (x *bx) takeOptions() []optVal {
	var out []optVal
	opts := x.opts
	x.opts = nil
	for _, o := range opts {
		form, ok := optionForms[o.name]
		if !ok {
			x.fail("line %d: call option %s", x.w.line(o.n.Start()), o.name)
			continue
		}
		w := tUint256
		if form == model.ArgSalt {
			w = elemT("bytes32")
		}
		out = append(out, optVal{v: x.exprWant(o.n, w), form: form})
	}
	x.opts = nil
	return out
}

// withOptions appends the options to a call's arguments and states their forms on the call op.
func (x *bx) withOptions(call model.ValIx, nargs int, opts []optVal) {
	for i, o := range opts {
		x.b.Ops().AddCallArg(call, uint32(nargs+i), o.form)
	}
}

// optValues are the options' values.
func optValues(opts []optVal) []model.ValIx {
	out := make([]model.ValIx, len(opts))
	for i, o := range opts {
		out[i] = o.v
	}
	return out
}

// memberCall is recv.f(…) (Solidity documentation, "Function Calls", "Members of Addresses", "Using For",
// "Libraries"): push and pop of an array; wrap and unwrap of a value type; a struct or error of a contract; abi.*,
// bytes.concat and string.concat (builtins); super.f; B.f of a base (that implementation, internally); L.f of a
// library; the address members (low-level calls); this.f and c.f on a contract value (external calls); a using-for
// function of the receiver's type.
func (x *bx) memberCall(n, callee treesitter.Node) model.ValIx {
	obj, _ := callee.Field(x.fl.object)
	prop, _ := callee.Field(x.fl.property)
	name := x.w.text(prop)
	ou := x.unwrap(obj)
	if x.w.kind(ou) == "primitive_type" { // bytes.concat, string.concat
		t := elemT(elementaryName(x.w.text(ou)))
		return x.builtinCall(n, callee, t.name, name, t.withLoc("memory"), x.argList(n))
	}
	if x.w.kind(ou) == "identifier" && !x.isValue(ou) {
		on := x.w.text(ou)
		r := x.lookup(on)
		switch r.kind {
		case refBuiltin:
			switch on {
			case "abi":
				return x.abiCall(n, callee, name)
			case "super":
				return x.superCall(n, callee, name)
			}
		case refType:
			switch {
			case r.ty.kind == declValueType && (name == "wrap" || name == "unwrap"):
				return x.wrap(n, r.ty, name == "wrap")
			case r.ty.kind == declLibrary:
				if m, ok := x.memberTypeOf(r.ty, name); ok {
					return x.typeCall(n, m) // a struct or error of the library
				}
				return x.libraryCall(n, callee, r.ty, name, nil)
			case r.ty.kind == declContract || r.ty.kind == declAbstract:
				if m, ok := x.memberTypeOf(r.ty, name); ok {
					return x.typeCall(n, m)
				}
				return x.baseCall(n, callee, r.ty, name)
			}
			if m, ok := x.memberTypeOf(r.ty, name); ok {
				return x.typeCall(n, m)
			}
		case refUnit:
			if bs := x.p.globals[r.ty.file][name]; len(bs) > 0 {
				if g := x.globalRef(bs); g.kind == refType {
					return x.typeCall(n, g.ty)
				}
			}
		case refUnknown: // a name that does not resolve (a missing import, a member of a missing base): its record, and
			// an opaque call with why — its options bound by their forms, protected when it is a try's call
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Name: on})
			x.b.Unresolved(model.UnresolvedCallee, on+"."+name, r.why, x.site(callee), sym, model.NoOp)
			opts := x.takeOptions()
			args := x.callArgs(n)
			var vals []model.ValIx
			for _, a := range args {
				vals = append(vals, x.expr(a.n))
			}
			if key, ok := x.importedCallee(name, args, vals); ok && r.pkg != "" && r.name != "" {
				// L.f(…) of a library L imported by name from a unit the checkout does not hold: the opaque call
				// names the function its arguments' types select (catalogue rules of the library match it)
				sym = x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Recv: r.name, Name: key})
			}
			return x.openCall(n, rMemberCall, sym, r.why, model.NoOp, vals, opts)
		case refLocal, refState, refConst, refFuncs:
		}
		return x.pendingCall(n, callee, rMemberCall, nil, model.NoOp)
	}
	bv := x.expr(obj)
	t := x.typeOf(bv)
	if why := x.untyped(bv, t); why != model.ReasonInvalid {
		// v.f(…) on a value whose type is not known for why (a name a missing base or import declares, a type that
		// does not resolve): which f it calls — a member of the type, a function using-for attaches to it — is
		// not known; the call names f, Open for why, its receiver, arguments and options kept
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: name})
		x.b.Unresolved(model.UnresolvedCallee, name, why, x.site(callee), sym, model.NoOp)
		opts := x.takeOptions()
		var vals []model.ValIx
		for _, a := range x.callArgs(n) {
			vals = append(vals, x.expr(a.n))
		}
		return x.openCall(n, rMemberCall, sym, why, bv, vals, opts)
	}
	switch {
	case t == nil:
	case (t.k == kArray && t.n < 0 || t.is("bytes")) && (name == "push" || name == "pop") && t.loc != "memory" && t.loc != "calldata":
		// the array members push and pop exist on storage arrays only: on a memory or calldata array the name is a
		// function a using-for directive attaches (below)
		return x.pushPop(n, bv, name)
	case t.isAddress() && lowLevel[name] || t.isAddress() && (name == "send" || name == "transfer"):
		return x.lowLevelCall(n, callee, bv, name)
	case t.k == kUser && (t.ref.kind == declContract || t.ref.kind == declAbstract || t.ref.kind == declInterface):
		self, made := x.w.text(ou) == "this", x.madeHere(ou, t)
		if cands := x.contractFuncs(t.ref, name); len(cands) > 0 {
			return x.externalCall(n, callee, bv, cands, self, made)
		}
		if g, ok := x.getterOf(t.ref, name); ok {
			return x.getterCall(n, callee, bv, g, self || made)
		}
	}
	if t != nil {
		if cands := x.usingFuncs(t, name); len(cands) > 0 {
			return x.attachedCall(n, callee, bv, cands)
		}
		if ms := x.missingAttachments(t); len(ms) > 0 {
			return x.missingAttachedCall(n, callee, bv, name, ms)
		}
	}
	return x.pendingCall(n, callee, rMemberCall, nil, bv)
}

// missingAttachedCall is v.f(…) where no member of v's type and no function a resolved using-for directive
// attaches is f, but directives ms name libraries that do not resolve: f is one of theirs (solc refuses the call
// otherwise), with v as its first argument. The call names the library's f when one library is missing (Open for
// its lookup's reason: MissingDependency for a library of a package not in the checkout), f alone when several are.
func (x *bx) missingAttachedCall(n, callee treesitter.Node, bv model.ValIx, name string, ms []attachment) model.ValIx {
	spec := translate.SymSpec{Kind: model.SymUnknown, Name: name}
	why := ms[0].why
	if len(ms) == 1 {
		spec.Pkg, spec.Name = ms[0].missing.pkg, ms[0].written+"."+name
	}
	for _, a := range ms[1:] {
		if a.why != why {
			why = model.ReasonMissingType // libraries missing for different reasons: the callee's type is not known
		}
	}
	sym := x.b.Sym(spec)
	x.b.Unresolved(model.UnresolvedCallee, spec.Name, why, x.site(callee), sym, model.NoOp)
	opts := x.takeOptions()
	vals := []model.ValIx{bv}
	for _, a := range x.callArgs(n) {
		vals = append(vals, x.expr(a.n))
	}
	return x.openCall(n, rMemberCall, sym, why, model.NoOp, vals, opts)
}

// openCall is a call whose callee is not known for why: an opaque call on row naming sym (its unresolved record is
// the caller's), on recv, of its argument values, its options bound by their forms.
func (x *bx) openCall(n treesitter.Node, row uint16, sym model.SymIx, why model.Reason, recv model.ValIx, vals []model.ValIx, opts []optVal) model.ValIx {
	x.ctxRow(n, row)
	x.enterCall(n)
	v := x.typedV(x.b.OpaqueCall(translate.OpaqueSpec{Row: translate.Row{No: row}, Kind: model.OpaqueCall,
		Reason: why, Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: sym,
		Type: x.p.intern(nil, x.b)}, open(why), model.CallPlain, recv, append(vals, optValues(opts)...)...), nil)
	x.withOptions(v, len(vals), opts)
	return v
}

// untyped is why value v (of type t) has no known type: the reason of a type that does not resolve, or of the
// opaque value v is (opaqueWhy); Invalid when its type is known, or unknown for no recorded reason.
func (x *bx) untyped(v model.ValIx, t *st) model.Reason {
	switch {
	case t != nil && t.k == kUnres:
		return t.why
	case t == nil:
		return x.whyUntyped[v]
	}
	return model.ReasonInvalid
}

// argList is a call's arguments.
func (x *bx) argList(n treesitter.Node) []arg { return x.callArgs(n) }

// contractFuncs are the functions of name a contract or interface (and its bases, by its linearisation) declares, those
// a member access reaches: a private one is called by its bare name only.
func (x *bx) contractFuncs(ref typeRef, name string) []fnRef {
	k := ckey{ref.file, ref.name}
	var out []fnRef
	for _, c := range x.p.linearize(k).declaring(k) {
		cf := x.p.contractOf(c)
		if cf == nil {
			continue
		}
		for _, f := range x.p.funcsOf(c.file, c.name, name) {
			if f.Kind == fnFunction && f.Vis != "private" {
				out = append(out, fnRef{owner: c, kind: cf.Kind, f: f})
			}
		}
	}
	return out
}

// externalCall is c.f(…) on a contract or interface value (Solidity documentation, "External Function Calls"): the
// callee is the function the value's type declares (FuncRefMethod naming it, receiver c). The code at c's address
// is outside code — a contract of the program or any other — so the call is Open OutsideCode; which contracts may
// answer is link's (nominal dispatch). this.f(…) calls the instance itself in a new frame: the function's
// resolution is the internal call's: Resolved on this, a virtual function dispatched by link over the instances'
// linearisations (a nominal contract's node), as an internal call of it is. On a contract created here (made:
// madeHere) the instance's contract is exactly the value's: the function its linearisation selects, Resolved. An
// overload carries SymOverload (link resolves that one); call options bind by their forms.
func (x *bx) externalCall(n, callee treesitter.Node, recv model.ValIx, cands []fnRef, self, made bool) model.ValIx {
	opts := x.takeOptions()
	ch := x.resolveArgs(n, cands, x.callArgs(n), nil)
	if !ch.ok {
		return x.unselected(n, callee, append(ch.vals, optValues(opts)...))
	}
	c := ch.c
	prov := open(model.ReasonOutsideCode)
	if self || made {
		prov = resolved
	}
	nargs := len(ch.vals)
	ch.vals = append(ch.vals, optValues(opts)...)
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(c.owner.file), Recv: c.owner.name, Name: c.f.Name, Ord: x.p.funcOrd(c)}
	x.overloadSym(&sym, c)
	if x.file.outside[x.ix] == nil {
		x.file.outside[x.ix] = map[model.Site]bool{}
	}
	x.file.outside[x.ix][x.site(callee)] = true
	v := x.callTo(n, callee, ch, sym, model.FuncRefMethod, recv, prov, 0)
	x.withOptions(v, nargs, opts)
	return v
}

// superCall is super.f(…) (Solidity documentation, "Inheritance": super calls the function in the next contract of
// the most derived contract's linearisation): the function resolveArgs selects among those named f of the contracts
// after this one in its linearisation, named by FuncRefSuper on this, Resolved: which contract follows is the
// instance's, and link builds the super node over each instance's linearisation (proof dispatch-nominal). An
// overloaded name carries its ordinal and SymOverload.
func (x *bx) superCall(n, callee treesitter.Node, name string) model.ValIx {
	k := ckey{x.f, x.tk.contract}
	lr := x.p.linearize(k)
	var cands []fnRef
	// a linearisation not all known (a base that does not resolve) is searched over its known part: a function of
	// a repository base is still the one called unless the missing base declares one (the call is Open for why)
	for _, c := range lr.declaring(k) {
		if c == k {
			continue
		}
		cf := x.p.contractOf(c)
		if cf == nil {
			continue
		}
		for _, f := range x.p.funcsOf(c.file, c.name, name) {
			if f.Kind == fnFunction && f.Vis != "private" {
				cands = append(cands, fnRef{owner: c, kind: cf.Kind, f: f})
			}
		}
	}
	ch := x.resolveArgs(n, cands, x.callArgs(n), nil)
	this, ok := x.thisLocal()
	if !ch.ok || !ok || lr.fail != "" {
		return x.unselected(n, callee, ch.vals)
	}
	c := ch.c
	prov := resolved
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(c.owner.file), Recv: c.owner.name, Name: c.f.Name, Ord: x.p.funcOrd(c)}
	x.overloadSym(&sym, c)
	if lr.why != model.ReasonInvalid {
		prov = open(lr.why)
	}
	tv := x.typedV(x.b.Ops().Use(x.head(callee, this.t), this.ix), this.t)
	x.ctxRow(n, rSuper)
	return x.callTo(n, callee, ch, sym, model.FuncRefSuper, tv, prov, 0)
}

// baseCall is B.f(…) of a base contract B (Solidity documentation, "Inheritance": an explicitly named base's
// function runs that implementation, internally, on this): the f of B or, when B declares none, the first in B's
// linearisation. Resolved Exact unless overloaded; Open where a base of B that is not known may declare f first.
func (x *bx) baseCall(n, callee treesitter.Node, ref typeRef, name string) model.ValIx {
	ch := x.resolveArgs(n, x.contractFuncs(ref, name), x.callArgs(n), nil)
	this, ok := x.thisLocal()
	if !ch.ok || !ok {
		return x.unselected(n, callee, ch.vals)
	}
	tv := x.typedV(x.b.Ops().Use(x.head(callee, this.t), this.ix), this.t)
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(ch.c.owner.file), Recv: ch.c.owner.name, Name: name, Ord: x.p.funcOrd(ch.c)}
	x.overloadSym(&sym, ch.c)
	sym.Flags |= model.SymStatic // B's own, whatever replaces it in the instance
	return x.callTo(n, callee, ch, sym, model.FuncRefMethod, tv, x.throughBase(ref, ch.c), 0)
}

// throughBase is how sure a member named through base ref is the one of c: open where c is a base of ref and another
// base, which is not known, may come before it.
func (x *bx) throughBase(ref typeRef, c fnRef) model.Provenance {
	k := ckey{ref.file, ref.name}
	if why := x.p.linearize(k).why; c.owner != k && why != model.ReasonInvalid {
		return open(why)
	}
	return resolved
}

// libraryCall is L.f(…), or a using-for call with pre the receiver (Solidity documentation, "Libraries"): the
// library's function the arguments select. An internal (or private) one is an internal call; a public or external
// one runs in the deployed library by DELEGATECALL — the library's code on the caller's storage: the call is flagged
// OpDelegated. Resolved Exact unless overloaded.
func (x *bx) libraryCall(n, callee treesitter.Node, ref typeRef, name string, pre []model.ValIx) model.ValIx {
	var cands []fnRef
	for _, f := range x.p.funcsOf(ref.file, ref.name, name) {
		if f.Kind == fnFunction {
			cands = append(cands, fnRef{owner: ckey{ref.file, ref.name}, kind: declLibrary, f: f})
		}
	}
	return x.libraryChosen(n, callee, x.resolveArgs(n, cands, x.callArgs(n), pre))
}

// libraryChosen emits a call of a library or free function chosen for the arguments.
func (x *bx) libraryChosen(n, callee treesitter.Node, ch chosen) model.ValIx {
	if !ch.ok {
		return x.unselected(n, callee, ch.vals)
	}
	c := ch.c
	var flags model.OpFlags
	if c.kind == declLibrary && c.f.Vis != "internal" && c.f.Vis != "private" {
		flags = model.OpDelegated
	}
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: x.p.pkg(c.owner.file), Recv: c.owner.name, Name: c.f.Name, Ord: x.p.funcOrd(c)}
	x.overloadSym(&sym, c)
	return x.callTo(n, callee, ch, sym, model.FuncRefFunction, model.NoOp, resolved, flags)
}

// attachedCall is x.f(…) of a function a using-for directive attaches to x's type: x is the first argument.
func (x *bx) attachedCall(n, callee treesitter.Node, recv model.ValIx, cands []fnRef) model.ValIx {
	return x.libraryChosen(n, callee, x.resolveArgs(n, cands, x.callArgs(n), []model.ValIx{recv}))
}

// importedCallee is the identity of the function f of a library whose declarations the checkout does not hold, as
// the call's arguments select it (Solidity documentation, "Function Overloading"): f with its arguments' canonical
// types (CallableName). ok is false when an argument is named, a literal (its type is decided by the overload it is
// converted to), or of a type other than an elementary one or an array of one: the call then names no function.
func (x *bx) importedCallee(f string, args []arg, vals []model.ValIx) (string, bool) {
	types := make([]string, 0, len(args))
	for i, a := range args {
		if a.name != "" || strings.HasSuffix(x.w.kind(x.unwrap(a.n)), "_literal") {
			return "", false
		}
		t := x.typeOf(vals[i])
		for t != nil && t.k == kArray {
			t = t.elem
		}
		if t == nil || t.k != kElem {
			return "", false
		}
		types = append(types, abiText(x.typeOf(vals[i])))
	}
	return CallableName(f, types), true
}

// abiText is an elementary type or an array of one as a declaration's canonical type spells it.
func abiText(t *st) string {
	if t.k == kArray {
		n := ""
		if t.n >= 0 {
			n = strconv.FormatInt(t.n, 10)
		}
		return abiText(t.elem) + "[" + n + "]"
	}
	return t.name
}
