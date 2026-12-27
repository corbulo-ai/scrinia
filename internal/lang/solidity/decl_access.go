package solidity

import (
	"math/big"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// visibilities are the model's visibilities of Solidity's keywords.
var visibilities = map[string]model.Visibility{"public": model.VisibilityPublic, "external": model.VisibilityExternal,
	"internal": model.VisibilityInternal, "private": model.VisibilityPrivate}

// effects are the model's state effects of Solidity's mutability keywords (`constant` is the pre-0.5 view); a
// function without one may write state (nonpayable).
var effects = map[string]model.StateEffect{"pure": model.StateEffectPure, "view": model.StateEffectView,
	"constant": model.StateEffectView, "payable": model.StateEffectPayable, "": model.StateEffectMutating}

// locations are the model's data-location type flags of Solidity's location keywords.
var locations = map[string]model.TypeFlags{"storage": model.TypeLocStorage, "memory": model.TypeLocMemory,
	"calldata": model.TypeLocCalldata}

// visibility states a declaration's visibility (written, or the language's default the caller passes).
func (dw *declWriter) visibility(d model.DeclIx, vis string) {
	if v, ok := visibilities[vis]; ok {
		dw.fb.AddVisibility(d, v)
	}
}

// located is type ix with a data location: the same row with the location flag.
func (dw *declWriter) located(ix model.TypeIx, loc string) model.TypeIx {
	flag, ok := locations[loc]
	if !ok || ix == model.NoType {
		return ix
	}
	f := dw.fb.Fragment()
	t, m := &f.Types, &f.TypeMembers
	sp := model.TypeSpec{Kind: t.Kind[ix], Basic: t.Basic[ix], Bits: t.Bits[ix], Flags: t.Flags[ix] | flag, Elem: t.Elem[ix],
		Key: t.Key[ix], Sym: t.Sym[ix], Len: t.Len[ix], Lit: t.Lit[ix]}
	span := t.Members[ix]
	for j := span.Off; j < span.Off+span.N; j++ {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: m.Kind[j], Name: m.Name[j], Type: m.Type[j], Tag: m.Tag[j], Flags: m.Flags[j]})
	}
	return dw.fb.Type(sp)
}

// overrides states the bases an override specifier names (none named: one row without a base).
func (dw *declWriter) overrides(d model.DeclIx, n treesitter.Node) {
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if !ok || dw.w.kind(c) != "override_specifier" {
			continue
		}
		named := false
		for j := range c.NamedChildCount() {
			x, ok := c.NamedChild(j)
			if !ok || dw.w.kind(x) != "user_defined_type" {
				continue
			}
			named = true
			t, err := dw.w.typeOf(x)
			if err != nil {
				continue
			}
			dw.fb.AddOverride(d, dw.baseSym(t.name))
		}
		if !named {
			dw.fb.AddOverride(d, model.NoSym)
		}
	}
}

// baseSym is the symbol of a contract named in the file's scope; one that does not resolve is an unknown symbol
// with an unresolved record.
func (dw *declWriter) baseSym(path string) model.SymIx {
	ref, why := dw.p.globalType(dw.f, strings.Split(path, "."))
	if why != model.ReasonInvalid {
		sym := dw.fb.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: ref.pkg, Name: path})
		dw.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedType, Name: dw.fb.String(path), Reason: why,
			Site: dw.site, Sym: sym, Op: model.NoOp})
		return sym
	}
	return dw.fb.Sym(translate.SymSpec{Kind: model.SymType, Pkg: dw.p.pkg(ref.file), Recv: ref.owner, Name: ref.name})
}

// slots states a contract's whole layout: one row per variable it holds, inherited ones included, storage then
// transient, each in solc's order; a layout that is not known is one row with the reason.
func (dw *declWriter) slots(d model.DeclIx, k ckey) {
	r := dw.p.layout(k)
	if r.why != model.ReasonInvalid {
		dw.fb.AddStorageSlot(model.StorageSlotSpec{Holder: d, Var: model.NoSym, Space: model.StorageSpaceStorage, Why: r.why})
		return
	}
	for _, tr := range []bool{false, true} {
		for _, e := range r.entries {
			if e.transient != tr {
				continue
			}
			sp := model.StorageSlotSpec{Holder: d, Slot: word(e.slot), Offset: uint8(e.offset), Space: model.StorageSpaceStorage}
			if tr {
				sp.Space = model.StorageSpaceTransient
			}
			sp.Var = dw.fb.Sym(translate.SymSpec{Kind: model.SymField, Pkg: dw.p.pkg(e.decl.file), Recv: e.decl.name, Name: e.name})
			dw.fb.AddStorageSlot(sp)
		}
	}
}

// storageBase states a contract's `layout at` base slot (NotBuilt when it is a constant expression: S13).
func (dw *declWriter) storageBase(d model.DeclIx, k ckey) {
	v, ok := new(big.Int).SetString(literalLength(dw.p.contractOf(k).Layout), 10)
	if !ok {
		dw.fb.AddStorageBase(d, model.Word{}, model.ReasonNotBuilt)
		return
	}
	dw.fb.AddStorageBase(d, word(v), model.ReasonInvalid)
}

// word is a slot number as a 256-bit big-endian word (a layout's slots are below 2^256 by construction).
func word(v *big.Int) model.Word {
	var w model.Word
	v.FillBytes(w[:])
	return w
}

// userOperators are the model's operators of the operators a using directive may bind (Solidity documentation,
// "User-defined Value Types": & | ^ ~ + - * / % == != < <= > >=); - is negation for a one-parameter function.
var userOperators = map[string]model.OperatorKind{"&": model.OperatorAnd, "|": model.OperatorOr, "^": model.OperatorXor,
	"~": model.OperatorBitNot, "+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul, "/": model.OperatorQuo,
	"%": model.OperatorRem, "==": model.OperatorEq, "!=": model.OperatorNe, "<": model.OperatorLt, "<=": model.OperatorLe,
	">": model.OperatorGt, ">=": model.OperatorGe}

// using states a using directive's attachments: `using L for T` attaches the library L's functions, `using {f, g as
// +} for T` each function (with the operator it implements), `for *` every type; `global` applies wherever T is
// visible. Scope is the contract holding it (NoDecl: the file).
func (dw *declWriter) using(n treesitter.Node, scope model.DeclIx, contract string) {
	dw.site = site(n)
	target := model.NoType
	if src, ok := n.Field(dw.w.f.source); ok && dw.w.kind(src) == "type_name" {
		if t, err := dw.w.typeOf(src); err == nil {
			target = dw.modelType(t, contract)
		}
	}
	var flags model.UsingFlags
	if dw.w.hasToken(n, "global") {
		flags |= model.UsingGlobal
	}
	add := func(sym model.SymIx, op model.OperatorKind) {
		dw.fb.AddUsingFor(model.UsingForSpec{Scope: scope, Attached: sym, Op: op, Target: target, Flags: flags})
	}
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		switch dw.w.kind(c) {
		case "type_alias":
			add(dw.attachedSym(dw.w.text(c), contract, true), model.OperatorInvalid)
		case "using_alias":
			var path string
			op := model.OperatorInvalid
			for j := range c.NamedChildCount() {
				x, _ := c.NamedChild(j)
				switch dw.w.kind(x) {
				case "user_defined_type":
					path = strings.Join(strings.Fields(dw.w.text(x)), "")
				case "user_definable_operator":
					op = userOperators[strings.TrimSpace(dw.w.text(x))]
				}
			}
			if op == model.OperatorSub && dw.p.arity(dw.f, path) == 1 {
				op = model.OperatorNeg
			}
			add(dw.attachedSym(path, contract, false), op)
		}
	}
}

// attachedSym is the symbol of an attached library (a type symbol) or function: a free function of the file's scope,
// or L.f, a function of library L.
func (dw *declWriter) attachedSym(path, contract string, library bool) model.SymIx {
	path = strings.Join(strings.Fields(path), "")
	segs := strings.Split(path, ".")
	if library {
		ref, why := dw.p.lookupType(dw.f, contract, path)
		if why == model.ReasonInvalid && ref.kind == declLibrary {
			return dw.fb.Sym(translate.SymSpec{Kind: model.SymType, Pkg: dw.p.pkg(ref.file), Name: ref.name})
		}
		return dw.unknownSym(path, ref.pkg, why)
	}
	if len(segs) == 1 {
		bs := dw.p.globals[dw.f][path]
		if len(bs) >= 1 && bs[0].known() && bs[0].kind == declFunction {
			return dw.fb.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: dw.p.files[bs[0].file].Path, Name: bs[0].name})
		}
		why := model.ReasonTypeCheckError
		pkg := ""
		if len(bs) == 1 && !bs[0].known() {
			why, pkg = bs[0].reason, bs[0].pkg
		}
		return dw.unknownSym(path, pkg, why)
	}
	ref, why := dw.p.lookupType(dw.f, contract, strings.Join(segs[:len(segs)-1], "."))
	if why == model.ReasonInvalid && ref.kind == declLibrary {
		return dw.fb.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: dw.p.pkg(ref.file), Recv: ref.name,
			Name: segs[len(segs)-1]})
	}
	if why == model.ReasonInvalid {
		why = model.ReasonTypeCheckError
	}
	return dw.unknownSym(path, ref.pkg, why)
}

// unknownSym records a name that does not resolve and returns its unknown symbol.
func (dw *declWriter) unknownSym(path, pkg string, why model.Reason) model.SymIx {
	sym := dw.fb.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: pkg, Name: path})
	dw.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedType, Name: dw.fb.String(path), Reason: why,
		Site: dw.site, Sym: sym, Op: model.NoOp})
	return sym
}
