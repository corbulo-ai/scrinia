package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// refKind is what a name in a body denotes.
type refKind uint8

const (
	refLocal   refKind = iota + 1 // a local variable, parameter, result or the receiver
	refState                      // a state variable of the contract (or a base): a field of the instance
	refConst                      // a constant (a contract's or the file's)
	refFuncs                      // functions (a contract's and its bases', a library's, free functions)
	refType                       // a type: struct, enum, value type, contract, interface, library
	refUnit                       // a unit an import aliases
	refBuiltin                    // a name the language declares (msg, block, require, keccak256, …)
	refUnknown                    // nothing: the reason says why
)

// fnRef is one function a name may call: its owner (file and contract; contract "" for a free function) and its
// signature.
type fnRef struct {
	owner ckey
	kind  declKind // the owner's kind (0 for a free function)
	f     *funcFact
}

// nameRef is what a name denotes.
type nameRef struct {
	kind  refKind
	l     local
	owner ckey // refState, refConst: the declaring contract (name "" for a file-level constant)
	v     *varFact
	fns   []fnRef
	ty    typeRef
	why   model.Reason
	pkg   string
	name  string // refUnknown: the name the unit it is imported from declares ("" when not known)
}

// builtins are the names Solidity declares in every scope (Solidity documentation, "Units and Globally Available
// Variables"), shadowed by any declaration of the same name.
var builtins = map[string]bool{"msg": true, "tx": true, "block": true, "abi": true, "now": true, "this": true, "super": true,
	"require": true, "assert": true, "revert": true, "selfdestruct": true, "suicide": true, "keccak256": true, "sha3": true,
	"sha256": true, "ripemd160": true, "ecrecover": true, "addmod": true, "mulmod": true, "blockhash": true, "blobhash": true,
	"gasleft": true, "type": true, "bytes": true, "string": true, "_": true}

// lookup resolves a name used in the body (Solidity documentation, "Scoping and Declarations"): its locals, then
// the contract's members and its bases' (by the linearisation, most derived first; the known part of the hierarchy
// when a base is missing), then the file's global names, then the language's. A name nothing declares is unknown
// for the file's missing imports or the contract's missing bases when there are any, else solc refuses it.
func (x *bx) lookup(name string) nameRef {
	if l, ok := x.lookupLocal(name); ok {
		return nameRef{kind: refLocal, l: l}
	}
	if x.tk.contract != "" {
		if r, ok := x.memberRef(ckey{x.f, x.tk.contract}, name); ok {
			return r
		}
	}
	if bs := x.p.globals[x.f][name]; len(bs) > 0 {
		return x.globalRef(bs)
	}
	if builtins[name] {
		return nameRef{kind: refBuiltin}
	}
	why := x.p.incomplete[x.f]
	if why == model.ReasonInvalid && x.tk.contract != "" {
		why = x.p.linearize(ckey{x.f, x.tk.contract}).why // a missing base may declare it
	}
	if why == model.ReasonInvalid {
		why = model.ReasonTypeCheckError
	}
	return nameRef{kind: refUnknown, why: why}
}

// memberRef resolves name among contract k's members and its bases' (a state variable or constant of the first
// contract declaring it, every function of the name in any of them, a member type). A private member of a base is not
// visible in k, so it is passed over (Solidity documentation, "Visibility and Getters"): the name is another base's,
// or the file's.
func (x *bx) memberRef(k ckey, name string) (nameRef, bool) {
	lin := x.p.linearize(k)
	var fns []fnRef
	var unstated *nameRef // the first variable of a base whose header does not say whether k sees it
	for _, c := range lin.declaring(k) {
		cf := x.p.contractOf(c)
		if cf == nil {
			continue
		}
		for i := range cf.Vars {
			v := &cf.Vars[i]
			if v.Name != name || len(fns) > 0 || c != k && v.Sight == sightPrivate {
				continue
			}
			r := nameRef{kind: refState, owner: c, v: v}
			if v.Space == spaceConstant {
				r.kind = refConst
			}
			switch {
			case unstated != nil:
				return nameRef{kind: refUnknown, why: model.ReasonNotBuilt}, true
			case c != k && v.Sight == sightUnstated:
				unstated = &r
			default:
				return r, true
			}
		}
		for _, f := range x.p.funcsOf(c.file, c.name, name) {
			if f.Kind == fnFunction && (c == k || f.Vis != "private") {
				fns = append(fns, fnRef{owner: c, kind: cf.Kind, f: f})
			}
		}
	}
	if unstated != nil {
		if _, typed, _ := x.p.memberType(k, name); typed || len(fns) > 0 || len(x.p.globals[x.f][name]) > 0 || builtins[name] {
			return nameRef{kind: refUnknown, why: model.ReasonNotBuilt}, true
		}
		return *unstated, true // nothing else has the name, so the program compiles only if k sees it
	}
	if len(fns) > 0 {
		r := nameRef{kind: refFuncs, fns: fns}
		if lin.why != model.ReasonInvalid {
			r.why = lin.why // a base is not known: a function of it may also be named so
		}
		return r, true
	}
	if t, ok, _ := x.p.memberType(k, name); ok {
		return nameRef{kind: refType, ty: t}, true
	}
	return nameRef{}, false
}

// globalRef is what a global name of the file denotes.
func (x *bx) globalRef(bs []binding) nameRef {
	var fns []fnRef
	for _, b := range bs {
		if b.known() && b.kind == declFunction {
			for _, f := range x.p.funcsOf(b.file, "", b.name) {
				fns = append(fns, fnRef{owner: ckey{b.file, ""}, f: f})
			}
		}
	}
	if len(fns) > 0 {
		return nameRef{kind: refFuncs, fns: fns}
	}
	if len(bs) > 1 {
		return nameRef{kind: refUnknown, why: model.ReasonNotBuilt}
	}
	b := bs[0]
	switch {
	case !b.known():
		return nameRef{kind: refUnknown, why: b.reason, pkg: b.pkg, name: b.name}
	case b.unit():
		return nameRef{kind: refUnit, ty: typeRef{file: b.file}}
	case b.kind == declConstant:
		return nameRef{kind: refConst, owner: ckey{b.file, ""}, v: x.p.constOf(b.file, b.name)}
	case b.kind == declEvent:
		return nameRef{kind: refUnknown, why: model.ReasonNotBuilt} // named only by emit (order 3d)
	}
	return nameRef{kind: refType, ty: typeRef{file: b.file, name: b.name, kind: b.kind}}
}

// ident reads a name: a local's value, a state variable's field of the instance, a constant; a name of a later
// order (an environment variable, a function as a value, the modifier placeholder) is pending; a name that
// denotes nothing has its unresolved record.
func (x *bx) ident(n treesitter.Node) model.ValIx {
	name := x.w.text(n)
	if name == placeholder && x.tk.fn == fnModifier && x.tk.kind == taskCallable {
		return x.placeholderCall(n)
	}
	r := x.lookup(name)
	switch r.kind {
	case refLocal:
		return x.typedV(x.b.Ops().Use(x.head(n, r.l.t), r.l.ix), r.l.t)
	case refState:
		return x.read(x.statePlace(n, r), n)
	case refConst:
		return x.constRead(n, r)
	case refFuncs:
		return x.funcValue(n, r, false)
	case refBuiltin:
		switch name {
		case "this":
			return x.envRead(n, rEnvironment, "", "this", tAddress) // a library's this: the address its code runs at
		case "_":
			return x.opaque(n, rPlaceholder, nil)
		case "now":
			return x.envRead(n, rEnvironment, "block", "timestamp", tUint256) // before 0.7, block.timestamp
		}
		return x.opaque(n, rEnvironment, nil)
	case refUnknown:
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Name: name})
		x.b.Unresolved(model.UnresolvedMember, name, r.why, x.site(n), sym, model.NoOp)
		return x.opaqueWhy(n, r.why)
	case refType, refUnit:
	}
	x.fail("line %d: the type %s used as a value", x.w.line(n.Start()), name)
	return model.NoOp
}

// funcValue is a function named as a value (Solidity documentation, "Function Types"): an internal function value
// of the one function the name denotes. A contract's function is bound to this (FuncRefMethodValue, as a method
// value: the code runs on the instance the value was made on), a library's or a free function is the function
// (FuncRefFunction); either is Resolved, so link names the function, and a call of the value is resolved through
// its origins as other languages' function values are. A name solc resolves by the target type (an overloaded
// one), a function a derived contract may override (virtual: an unqualified name is looked up in the instance's
// linearisation, which link does not dispatch for a value) and a name under a base that is not known stay an
// opaque value (S9, §5.11).
//
// static: the function is named through a base (B.f), which is B's own whatever replaces it.
func (x *bx) funcValue(n treesitter.Node, r nameRef, static bool) model.ValIx {
	c := r.fns[0] // the most derived of the name's slot
	if r.why != model.ReasonInvalid || !sameParams(r.fns) || x.overloaded(c) || c.f.Virtual && !static || c.f.Kind != fnFunction {
		return x.opaque(n, rDispatchedCall, nil)
	}
	ps := make([]*st, 0, len(c.f.Params))
	for _, p := range c.f.Params {
		ps = append(ps, x.p.stText(p.Type, c.owner.file, c.owner.name, p.Loc))
	}
	rs := make([]*st, 0, len(c.f.Results))
	for _, p := range c.f.Results {
		rs = append(rs, x.p.stText(p.Type, c.owner.file, c.owner.name, p.Loc))
	}
	ft := &st{k: kFunc, mems: append(ps, rs...), nres: len(rs)}
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: x.p.pkg(c.owner.file), Recv: c.owner.name, Name: c.f.Name, Ord: x.p.funcOrd(c)}
	x.overloadSym(&sym, c)
	recv, form := model.NoOp, model.FuncRefFunction
	if c.kind == declContract || c.kind == declAbstract {
		this, ok := x.thisLocal()
		if !ok {
			x.fail("line %d: a contract's function %s named outside its members", x.w.line(n.Start()), c.f.Name)
			return model.NoOp
		}
		sym.Kind, form = model.SymMethod, model.FuncRefMethodValue
		if static {
			sym.Flags |= model.SymStatic
		}
		recv = x.typedV(x.b.Ops().Use(x.head(n, this.t), this.ix), this.t)
	}
	return x.typedV(x.b.Ops().FuncRef(model.OpHead{Site: x.site(n), Prov: resolved, Type: x.p.intern(ft, x.b)}, form, x.b.Sym(sym), recv), ft)
}

// constRead reads a constant (its value is set by the file's initialiser of its declaring file).
func (x *bx) constRead(n treesitter.Node, r nameRef) model.ValIx {
	t := x.p.stText(r.v.Type, r.owner.file, r.owner.name, "")
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymConstant, Pkg: x.p.pkg(r.owner.file), Recv: r.owner.name, Name: r.v.Name})
	return x.typedV(x.b.Ops().GlobalRead(x.head(n, t), sym), t)
}

// opaqueWhy is an opaque value whose reason is not NotBuilt (a name that does not resolve).
func (x *bx) opaqueWhy(n treesitter.Node, why model.Reason) model.ValIx {
	v := x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: x.w.rowOf[n.Kind()]}, Kind: model.OpaqueValue,
		Reason: why, Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym,
		Type: x.p.intern(nil, x.b)}, open(why)), nil)
	x.whyUntyped[v] = why
	return v
}
