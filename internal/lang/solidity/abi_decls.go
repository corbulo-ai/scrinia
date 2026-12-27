package solidity

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// abiMatch is the source contract an ABI file describes, found when its compiler output names the source (an
// artifact's sourceName). An ABI that names no source (a plain ABI, a deployment record) is matched to nothing, not
// even to the one contract of its name: link states a declared base Exact whatever the base row's provenance, so a
// name match would be stored as a proven implementation. missing is a sourceName that
// names no source file declaring the contract.
type abiMatch struct {
	src     ckey
	found   bool
	missing string
}

// matchABIs finds, for every ABI file, the source contract it describes (abiMatch), and records each match on the
// contract's side (abiImpl): the contract states that it implements the ABI's interface, so link's node for a call
// through the interface has the contract's function as its candidate.
func (p *plan) matchABIs() {
	p.abiSrc, p.abiImpl = map[int]abiMatch{}, map[ckey][]int{}
	for _, i := range p.sources() {
		a := p.headers[i].ABI
		if a == nil {
			continue
		}
		m := abiMatch{missing: a.Source}
		if a.Source != "" {
			root := p.projectOf(i).root
			if r, ok := artifactRoot(p.files[i].Path); ok {
				root = r
			}
			for _, cand := range []string{joinPath(root, a.Source), joinPath(joinPath(root, "node_modules"), a.Source)} {
				f, ok := p.byPath[cand]
				if !ok || p.headers[f] == nil || p.headers[f].ABI != nil {
					continue
				}
				for _, c := range p.headers[f].Contracts {
					if c.Name == a.Name && c.Kind != declLibrary {
						m = abiMatch{src: ckey{f, c.Name}, found: true}
					}
				}
				break
			}
		}
		p.abiSrc[i] = m
		if m.found {
			p.abiImpl[m.src] = append(p.abiImpl[m.src], i) // sources() is in path order
		}
	}
}

// artifactRoot is the Hardhat project root of an artifact: the directory holding its artifacts/ directory, which
// an artifact's sourceName is relative to.
func artifactRoot(p string) (string, bool) {
	dirs := strings.Split(dirOf(p), "/")
	for i, d := range dirs {
		if d == "artifacts" {
			return strings.Join(dirs[:i], "/"), true
		}
	}
	return "", false
}

// abiText is what file f's fragment reads of ABI files: for a source file, the ABI interfaces its contracts
// implement; for an ABI file, its match and, when it has a source contract, that file's key with everything it reads
// (the ABI's types are resolved in its scope).
func (p *plan) abiText(f int) string {
	var b strings.Builder
	if h := p.headers[f]; h != nil && h.ABI == nil {
		for _, c := range h.Contracts {
			for _, im := range p.abiImpl[ckey{f, c.Name}] {
				fmt.Fprintf(&b, "%s implements %s %s\n", c.Name, p.files[im].Path, p.headers[im].ABI.Name)
			}
		}
		return b.String()
	}
	m := p.abiSrc[f]
	fmt.Fprintf(&b, "missing %q found %v\n", m.missing, m.found)
	if lang.RecordFile(p.files[f].Path) {
		chain, known := p.chains[dirOf(p.files[f].Path)]
		fmt.Fprintf(&b, "records %x chain %q %v\n", p.records.Digest, chain, known)
	}
	if m.found {
		fmt.Fprintf(&b, "source %s %s %x\n", p.files[m.src.file].Path, m.src.name, p.fileKeyBytes(p.unitOf[m.src.file], m.src.file))
	}
	return b.String()
}

// implements writes the Base.Implements rows of contract name of the file being written: one per ABI interface it
// implements (Resolved, Exact: the ABI names this file), after its Extends rows (link reads a nominal type's
// Implements rows after them).
func (dw *declWriter) implements(d model.DeclIx, sc scope, name string, at model.Site) {
	for order, im := range dw.p.abiImpl[ckey{dw.f, name}] {
		bs := dw.declAt(model.DeclBase, uint8(model.BaseImplements), "", scope{parent: d, key: sc.key + "^"}, at)
		bs.Recv, bs.Order, bs.Prov = model.NoStr, uint32(order), model.Prov(model.BasisResolved, model.CompletenessExact)
		bs.Type = dw.namedType(typeRef{file: im, name: dw.p.headers[im].ABI.Name, kind: declInterface})
		dw.fb.AddDecl(bs)
	}
}

// abiFragment writes ABI file f's fragment: one interface named by the contract the file describes, its entries in
// file order as declarations (abiWriter).
func (p *plan) abiFragment(f int, content []byte) ([]byte, error) {
	file := p.files[f]
	doc, err := readABI(file.Path, content)
	if err != nil {
		return nil, fmt.Errorf("reading ABI %s: %w", file.Path, err)
	}
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	fb := translate.NewFile(model.FileHeader{Lang: ID, Semantics: model.UnitRaiseUndoesWrites | model.UnitImportsStated, Access: model.DeclaredAccessStated, Values: model.DeclaredValuesStated, Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsStated, Class: file.Class, Size: size,
		NonBlank: lang.NonBlankLines(content), Content: file.Content, Cond: model.NoCond}, lang.LineStarts(content))
	fb.SetPath(file.Path, "")
	aw := &abiWriter{dw: &declWriter{p: p, f: -1, fb: fb, path: file.Path, ords: map[[2]string]uint32{}}}
	m := p.abiSrc[f]
	if m.found {
		aw.dw.f, aw.contract = m.src.file, m.src.name
	} else if m.missing != "" {
		sym := fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: m.missing})
		fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedImport, Name: fb.String(m.missing),
			Reason: model.ReasonMissingDependency, Site: model.Site{Start: 0, End: size}, Sym: sym, Op: model.NoOp})
	}
	aw.write(doc, size)
	if p.records.Add != nil && lang.RecordFile(file.Path) {
		beside := func(name string) (string, bool) {
			text, ok := p.chains[dirOf(file.Path)]
			return text, ok && name == chainName
		}
		if err := p.records.Add(fb.FileBuilder, file, content, beside); err != nil {
			return nil, fmt.Errorf("the deployment record %s: %w", file.Path, err)
		}
	}
	frag, err := fb.Finish()
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// abiWriter writes one ABI file's declarations. contract is the source contract the ABI describes ("" for none):
// internalType names resolve in its scope (dw.f is its file).
type abiWriter struct {
	dw       *declWriter
	contract string
}

// write writes the interface and its members. The interface is Outside: the deployed contract the ABI describes
// may be code anywhere, so a call through it is open to outside code even when a source contract implements it.
func (aw *abiWriter) write(doc *abiDoc, size uint32) {
	dw := aw.dw
	top := scope{parent: model.NoDecl}
	dw.site = model.Site{Start: 0, End: size}
	ds := dw.declAt(model.DeclTypeDecl, uint8(model.TypeDeclInterface), doc.name, top, dw.site)
	ds.Flags = model.DeclExported | model.DeclOutside | model.DeclNominal
	d := dw.fb.AddDecl(ds)
	sc := scope{parent: d, key: memberKey(top, doc.name, ds.Ord), recv: doc.name, contract: doc.name, kind: declInterface}
	for i := range doc.entries {
		aw.entry(&doc.entries[i], sc)
	}
}

// abiCallables are the callable kinds of the entry types that are callables.
var abiCallables = map[string]model.CallableKind{"function": model.CallableInterfaceMethod,
	"constructor": model.CallableConstructor, "receive": model.CallableReceive, "fallback": model.CallableFallback}

// entry writes one entry: an event or an error as its record type with its parameters as fields, a callable with
// its parameters and results (no body, no receiver: the interface's members), its visibility (a function, receive
// and fallback are external) and state effect, and its selector or topic.
func (aw *abiWriter) entry(e *abiEntry, sc scope) {
	dw := aw.dw
	dw.site = e.site
	switch e.Type {
	case "event", "error":
		kind := model.TypeDeclEvent
		if e.Type == "error" {
			kind = model.TypeDeclError
		}
		ds := dw.declAt(model.DeclTypeDecl, uint8(kind), e.Name, sc, e.site)
		ds.Flags = model.DeclExported
		if e.Anonymous {
			ds.Flags |= model.DeclAnonymous
		}
		d := dw.fb.AddDecl(ds)
		inner := dw.typeScope(sc, d, e.Name, ds.Ord)
		for k := range e.Inputs {
			fs := dw.declAt(model.DeclField, uint8(model.FieldNamed), e.Inputs[k].Name, inner, e.site)
			fs.Type, fs.Order, fs.Flags = aw.paramType(&e.Inputs[k]), uint32(k), model.DeclExported
			if e.Inputs[k].Indexed {
				fs.Flags |= model.DeclIndexed
			}
			dw.fb.AddDecl(fs)
		}
		switch {
		case kind == model.TypeDeclError:
			aw.hash(d, model.AttributeSelector, e.sig, 4)
		case !e.Anonymous:
			aw.hash(d, model.AttributeEventTopic, e.sig, 32)
		}
		return
	}
	sub := abiCallables[e.Type]
	name := e.Name
	if sub != model.CallableInterfaceMethod {
		name = e.Type
	}
	var s sig
	for k := range e.Inputs {
		s.params = append(s.params, sigItem{name: e.Inputs[k].Name, typ: aw.paramType(&e.Inputs[k])})
	}
	for k := range e.Outputs {
		s.results = append(s.results, sigItem{name: e.Outputs[k].Name, typ: aw.paramType(&e.Outputs[k])})
	}
	ds := dw.declAt(model.DeclCallable, uint8(sub), name, sc, e.site)
	ds.Type, ds.Flags = dw.funcType(s), model.DeclExported
	d := dw.fb.AddDecl(ds)
	if sub != model.CallableConstructor {
		dw.fb.AddVisibility(d, model.VisibilityExternal)
	}
	dw.fb.AddStateEffect(d, effects[abiEffectNames[e.StateMutability]])
	key := memberKey(sc, name, ds.Ord)
	for k, it := range s.params {
		ps := dw.declAt(model.DeclParam, uint8(model.ParamPositional), it.name, scope{parent: d, key: key + "("}, e.site)
		ps.Type, ps.Order = it.typ, uint32(k)
		dw.fb.AddDecl(ps)
	}
	for k, it := range s.results {
		sub := model.ResultUnnamed
		if it.name != "" {
			sub = model.ResultNamed
		}
		rs := dw.declAt(model.DeclResult, uint8(sub), it.name, scope{parent: d, key: key + ")"}, e.site)
		rs.Type, rs.Order = it.typ, uint32(k)
		dw.fb.AddDecl(rs)
	}
	if sub == model.CallableInterfaceMethod {
		aw.hash(d, model.AttributeSelector, e.sig, 4)
	}
}

// arrayOf is an array of el: dynamic when n is "", else of the literal length n (one the ABI states: decimal).
func (dw *declWriter) arrayOf(el model.TypeIx, n string) model.TypeIx {
	if n == "" {
		return dw.fb.Type(model.TypeSpec{Kind: model.TypeSlice, Elem: el, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit})
	}
	l, err := strconv.ParseInt(n, 10, 64)
	if err != nil {
		return dw.unresolvedType("["+n+"]", "", model.ReasonUnsupportedConstruct)
	}
	return dw.fb.Type(model.TypeSpec{Kind: model.TypeArray, Elem: el, Key: model.NoType, Sym: model.NoSym, Len: l, Lit: model.NoLit,
		Flags: model.TypeNoNil})
}

// abiEffectNames are the state-effect keywords (effects) of the specification's state mutabilities.
var abiEffectNames = map[string]string{"pure": "pure", "view": "view", "payable": "payable", "nonpayable": ""}

// hash adds a selector (k = 4) or a topic (k = 32) of signature sig to declaration d.
func (aw *abiWriter) hash(d model.DeclIx, kind model.AttributeKind, sig string, k int) {
	aw.dw.fb.AddAttribute(d, kind, aw.dw.fb.String(sig), aw.dw.fb.String(hexOf(sig, k)), aw.dw.site)
}

// paramType is a parameter's type. With a source contract and an internalType (solc 0.5.11 on), the type the
// compiler names: a struct, an enum, a contract or a user-defined value type resolved in the contract's scope (one
// that does not resolve is an unresolved type with its record), an elementary type by the language's mapper.
// Otherwise the ABI's own type: an elementary type and arrays of it, a tuple an anonymous struct of its
// components.
func (aw *abiWriter) paramType(a *abiParam) model.TypeIx {
	dw := aw.dw
	if aw.contract != "" && a.InternalType != "" {
		text := a.InternalType
		for _, kw := range []string{"struct ", "enum ", "contract "} {
			text = strings.TrimPrefix(text, kw)
		}
		t, err := parseType(text)
		if err != nil {
			return dw.unresolvedType(a.InternalType, "", model.ReasonUnsupportedConstruct)
		}
		return dw.modelType(t, aw.contract)
	}
	base, suffix := splitArray(a.Type)
	var el model.TypeIx
	if base == "tuple" {
		sp := model.TypeSpec{Kind: model.TypeStruct, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
		for k := range a.Components {
			sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberField, Name: dw.fb.String(a.Components[k].Name),
				Type: aw.paramType(&a.Components[k]), Tag: model.NoStr})
		}
		el = dw.fb.Type(sp)
	} else {
		el = dw.elementary(base)
	}
	t, err := parseType("x" + suffix)
	if err != nil {
		return dw.unresolvedType(a.Type, "", model.ReasonParseRecovery) // read checks every type: unreachable
	}
	var lens []string
	for ; t.kind == tArray; t = t.elem {
		lens = append([]string{t.length}, lens...)
	}
	for _, n := range lens {
		el = dw.arrayOf(el, n)
	}
	return el
}

// sourceHash adds a source declaration's selector (k = 4) or topic (k = 32): the Keccak-256 of its name and its
// parameters' canonical ABI types (abiType of each type as written, in the declaration's scope). A parameter whose
// type does not resolve leaves the declaration without one (its unresolved record says why).
func (dw *declWriter) sourceHash(d model.DeclIx, kind model.AttributeKind, name string, ts []*typeExpr, contract string, k int, at model.Site) {
	ps := make([]*st, len(ts))
	for i, t := range ts {
		if t == nil {
			return
		}
		ps[i] = dw.p.stOf(t, dw.f, contract, "")
	}
	sig, ok := dw.p.signature(name, ps)
	if !ok {
		return
	}
	dw.fb.AddAttribute(d, kind, dw.fb.String(sig), dw.fb.String(hexOf(sig, k)), at)
}

// paramTypes are the written types of a declaration's parameters (children of kind kinds), nil for one that does
// not read.
func (dw *declWriter) paramTypes(n treesitter.Node, kinds ...string) []*typeExpr {
	var out []*typeExpr
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		if !slices.Contains(kinds, dw.w.kind(c)) {
			continue
		}
		var t *typeExpr
		if tn, ok := c.Field(dw.w.f.typ); ok {
			if x, err := dw.w.typeOf(tn); err == nil {
				t = x
			}
		}
		out = append(out, t)
	}
	return out
}
