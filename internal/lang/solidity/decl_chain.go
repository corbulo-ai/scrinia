package solidity

import (
	"crypto/sha256"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// placeholder is the name of a modifier's continuation parameter: the `_` its body's placeholder statements call.
const placeholder = "_"

// hasContractBase reports a contract with a base that is (or may be: it does not resolve) a contract: its
// constructor runs a base's (an interface has none).
func (p *plan) hasContractBase(k ckey) bool {
	c := p.contractOf(k)
	if c == nil {
		return false
	}
	for _, b := range c.Bases {
		t, why := p.globalType(k.file, strings.Split(b, "."))
		if why != model.ReasonInvalid || t.kind == declContract || t.kind == declAbstract {
			return true
		}
	}
	return false
}

// invocationName is a modifier invocation's name as written (a dotted path).
func (w *walker) invocationName(n treesitter.Node) string {
	var segs []string
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && w.kind(c) == "identifier" {
			segs = append(segs, w.text(c))
		}
	}
	return strings.Join(segs, ".")
}

// invocations are a callable's modifier invocations, in written order, split into the modifiers it runs and (a
// constructor's) the base constructors it gives arguments to: an invocation naming a base the contract writes, or a
// contract, is a base's arguments (Solidity documentation, "Arguments for Base Constructors"; a base whose file is
// missing still is one), any other a modifier.
func (p *plan) invocations(w *walker, f int, contract string, n treesitter.Node) (mods, bases []treesitter.Node) {
	written := map[string]bool{}
	if c := p.contractOf(ckey{f, contract}); c != nil {
		for _, b := range c.Bases {
			written[b] = true
		}
	}
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		if w.kind(c) != "modifier_invocation" {
			continue
		}
		name := w.invocationName(c)
		if t, why := p.lookupType(f, contract, name); written[name] || why == model.ReasonInvalid &&
			(t.kind == declContract || t.kind == declAbstract) {
			bases = append(bases, c)
			continue
		}
		mods = append(mods, c)
	}
	return mods, bases
}

// chain declares a modified callable's continuations (Solidity documentation, "Function Modifiers"; the order solc
// runs them, proof solidity-order-3c): for n modifiers, n closures of the callable, each the parent of the next.
// Continuation k (k < n) evaluates modifier k+1's arguments and calls it with continuation k+1 (its syntax: the
// invocation of modifier k+1); continuation n is the body proper (its syntax: the body). The callable itself
// evaluates modifier 1's arguments and calls it with continuation 1. Each is named <callable>.closure<k>.
func (dw *declWriter) chain(d model.DeclIx, n treesitter.Node, mods []treesitter.Node, task int, key string) {
	body, ok := n.Field(dw.w.f.body)
	if !ok {
		return
	}
	parent := d
	ft := dw.funcType(sig{})
	for k := 1; k <= len(mods); k++ {
		at := body
		if k < len(mods) {
			at = mods[k]
		}
		ds := model.DeclSpec{Kind: model.DeclCallable, Sub: uint8(model.CallableClosure), Parent: parent, Name: model.NoStr,
			Recv: dw.fb.OptString(key), Ord: uint32(k), Type: ft, Site: site(at), Cond: model.NoCond, Value: model.NoLit,
			Target: model.NoSym, Flags: model.DeclHasBody, Prov: model.Prov(model.BasisSyntax, model.CompletenessExact),
			Key: model.StableKey{Package: dw.path, Receiver: key, Ordinal: uint32(k)}.Hash()}
		c := dw.fb.AddDecl(ds)
		h := sha256.Sum256(dw.w.t.Text(at))
		row := uint32(len(dw.fb.Fragment().Callables.Decl))
		dw.fb.AddCallable(c, at.Start(), h, h, model.RoleNone, uint32(k))
		pt := dw.tasks[task]
		dw.tasks = append(dw.tasks, bodyTask{row: row, name: pt.name + ".closure" + strconv.Itoa(k), line: dw.w.line(at.Start()),
			kind: taskChain, start: at.Start(), end: at.End(), origin: at.Start(), contract: pt.contract, ckind: pt.ckind,
			fn: pt.fn, parent: task, step: k, steps: len(mods), key: key, fnStart: n.Start(), fnEnd: n.End()})
		parent = c
	}
	dw.tasks[task].steps, dw.tasks[task].key = len(mods), key
}

// isArgs are the inheritance specifiers of contract n that write arguments (is B(a, b)), each with its base.
func (p *plan) isArgs(w *walker, f int, n treesitter.Node) (specs []treesitter.Node, refs []typeRef) {
	for i := range n.NamedChildCount() {
		s, _ := n.NamedChild(i)
		if w.kind(s) != "inheritance_specifier" {
			continue
		}
		anc, ok := s.Field(w.f.ancestor)
		if !ok {
			continue
		}
		has := false
		for j := range s.NamedChildCount() {
			if c, _ := s.NamedChild(j); w.kind(c) == "call_argument" {
				has = true
			}
		}
		if !has {
			continue
		}
		t, err := w.typeOf(anc)
		if err != nil {
			continue
		}
		ref, _ := p.globalType(f, strings.Split(t.name, "."))
		specs, refs = append(specs, s), append(refs, ref)
	}
	return specs, refs
}

// ctorParams are the parameters of base ref's constructor (none known: nil).
func (p *plan) ctorParams(ref typeRef) []sigFact {
	if ref.kind == 0 && ref.name == "" {
		return nil
	}
	for _, f := range p.funcsOf(ref.file, ref.name, "constructor") {
		if f.Kind == fnConstructor {
			return f.Params
		}
	}
	return nil
}

// basesMethod declares a contract's method <bases> when its `is` list writes base arguments (Callable.Method,
// private, its sites counted from the file's start like <init>'s: the list is written before the constructor): its
// body evaluates them and returns them, the constructor calls it where solc evaluates them (proof
// solidity-order-3c). Each result's type is the parameter of the base's constructor it is for.
func (dw *declWriter) basesMethod(n treesitter.Node, sc scope) {
	specs, refs := dw.p.isArgs(dw.w, dw.f, n)
	if len(specs) == 0 {
		return
	}
	bs := make([]baseArgs, len(specs))
	for k, spec := range specs {
		bs[k].ref = refs[k]
		for j := range spec.NamedChildCount() {
			if c, _ := spec.NamedChild(j); dw.w.kind(c) == "call_argument" {
				bs[k].args = append(bs[k].args, arg{n: c})
			}
		}
	}
	dw.p.orderBases(ckey{dw.f, sc.contract}, bs) // the order the body returns them in (isArgValues)
	var s sig
	for _, b := range bs {
		ps := dw.p.ctorParams(b.ref)
		for i, a := range b.args {
			c := a.n
			dw.site = site(c)
			typ := dw.unresolvedType("?", "", model.ReasonMissingType)
			if i < len(ps) {
				if te, err := parseType(ps[i].Type); err == nil {
					typ = dw.located(dw.foreignType(te, typeRef{file: b.ref.file, owner: b.ref.name}), ps[i].Loc)
				}
			}
			s.results = append(s.results, sigItem{typ: typ, at: c})
		}
	}
	ds := dw.decl(model.DeclCallable, uint8(model.CallableMethod), basesName, sc, n)
	ds.Site, ds.Type, ds.Flags = model.Site{}, dw.funcType(s), model.DeclHasBody
	d := dw.fb.AddDecl(ds)
	dw.visibility(d, "private")
	dw.fb.AddStateEffect(d, model.StateEffectMutating)
	dw.signature(d, sc, memberKey(sc, basesName, ds.Ord), s, n)
	var text []byte
	for _, spec := range specs {
		text = append(append(text, dw.w.t.Text(spec)...), 0)
	}
	h := sha256.Sum256(text)
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(d, 0, h, h, model.RoleNone, 0)
	dw.tasks = append(dw.tasks, bodyTask{row: row, name: taskName(sc.recv, basesName, ds.Ord), line: dw.w.line(n.Start()),
		kind: taskBases, start: n.Start(), end: n.End(), contract: sc.contract, ckind: sc.kind, fn: fnFunction, parent: -1})
}
