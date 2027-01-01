package front

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// declWriter writes one file's fragment from its checked tree.
type declWriter struct {
	ru      run.Unit // the unit translating (a body's fuse trip is reported to it)
	l       *Language
	pkg     string
	file    lang.File
	content []byte
	fb      *translate.File
	keys    map[declName]string
	tasks   []task
	declOf  map[*ctree.Func]model.DeclIx // each callable written, by its tree
	decor   []decorated                  // the declarations with decorators, in order
	tags    bool                         // the language's type names are apart from its values' (TagNames)
}

// TagNames is what a language implements when a type's name does not clash with a value's (C and C++: struct stat
// beside the function stat, a tag beside a variable of its name). A file of such a language may declare one name
// once as a type and once as a function, variable or member; in every other language a name is declared once.
type TagNames interface {
	TagNames() bool
}

// declName is a declared name of a file: its key, and whether it is a type's in a language whose type names are
// apart from its values' (TagNames).
type declName struct {
	key model.KeyHash
	tag bool
}

// decorated is a declaration and the decorators applied to it.
type decorated struct {
	target model.DeclIx
	decs   []ctree.Decorator
}

var declared = model.Prov(model.BasisTyped, model.CompletenessExact)

// fragment writes the file's declarations in source order: its types (with their bases, fields and members), then
// its free functions; every callable with a body gets its Callables row and a lowering task.
func (dw *declWriter) fragment(t *ctree.File) ([]byte, []task, error) {
	b, tasks, err := dw.fragmentBlob(t)
	if err != nil {
		return nil, nil, err
	}
	out, err := b.Bytes()
	return out, tasks, err
}

// fragmentBlob is fragment's blob before its bytes, so a caller may add sections of its own (translateFile).
func (dw *declWriter) fragmentBlob(t *ctree.File) (*store.Builder, []task, error) {
	size, err := lang.Offset32(len(dw.content))
	if err != nil {
		return nil, nil, err
	}
	// the kit lowers every subscript as an element access (kit/lower: StoreIndex, ElemIndex), a map's too
	sem := model.UnitIndexedMaps
	if t.ImportsStated {
		sem |= model.UnitImportsStated
	}
	if t.ReferenceObjects {
		sem |= model.UnitReferenceObjects
	}
	sigs := model.DeclaredSignaturesInvalid // not recorded
	if t.SignaturesStated {
		sigs = model.DeclaredSignaturesStated
	}
	dw.fb = translate.NewFile(model.FileHeader{Lang: dw.l.h.ID(), Semantics: sem, Access: dw.l.h.Access(), Values: model.DeclaredValuesStated, Signatures: sigs, Class: dw.file.Class, Size: size,
		Expansions: model.DeclaredExpansionsStated, NonBlank: lang.NonBlankLines(dw.content), Content: dw.file.Content, Cond: model.NoCond}, lang.LineStarts(dw.content))
	dw.fb.SetPath(dw.file.Path, "")
	dw.keys, dw.declOf = map[declName]string{}, map[*ctree.Func]model.DeclIx{}
	dw.imports(t.Imports)
	for _, ty := range t.Types {
		if err := dw.typeDecl(ty); err != nil {
			return nil, nil, err
		}
	}
	for _, g := range t.Globals {
		gs, err := dw.spec(model.DeclVariable, uint8(model.VariableGlobal), g.Name, "", model.NoDecl, g.Site)
		if err != nil {
			return nil, nil, err
		}
		gs.Type = lower.TypeOf(dw.fb, dw.pkg, g.Type)
		if g.Exported {
			gs.Flags |= model.DeclExported
		}
		if g.Outside {
			gs.Flags |= model.DeclOutside
		}
		if g.NotImported {
			gs.Flags |= model.DeclBodyNotImported
		}
		if err := dw.storage(g, &gs); err != nil {
			return nil, nil, err
		}
		dw.visibility(dw.fb.AddDecl(gs), g.Visibility)
	}
	defs := map[string]model.DeclIx{} // per type, this file's block of its members defined outside it
	for _, f := range t.Funcs {
		parent := model.NoDecl
		if f.Owner != "" {
			if parent, err = dw.definitions(defs, f.Owner, f.Site); err != nil {
				return nil, nil, err
			}
		}
		if err := dw.callable(f, parent); err != nil {
			return nil, nil, err
		}
	}
	if err := dw.lower(); err != nil {
		return nil, nil, err
	}
	dw.decorators()
	for _, o := range t.Opaque {
		dw.fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueRegion, Reason: o.Reason, Construct: model.ConstructID{Lang: dw.l.h.ID(), Row: o.Row},
			Open: o.Open, Site: model.Site{Start: o.Site.Start, End: o.Site.End}, Sym: model.NoSym})
	}
	frag, err := dw.fb.Finish()
	if err != nil {
		return nil, nil, err
	}
	b := store.NewBuilder(store.KindFragment, dw.l.stamps())
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, nil, err
	}
	return b, dw.tasks, nil
}

// definitions is this file's block of the members of type owner defined outside its declaration (model.BaseDefines):
// the members it parents are the type's own.
func (dw *declWriter) definitions(defs map[string]model.DeclIx, owner string, at ctree.Site) (model.DeclIx, error) {
	if d, ok := defs[owner]; ok {
		return d, nil
	}
	bs, err := dw.spec(model.DeclBase, uint8(model.BaseDefines), "", owner, model.NoDecl, at)
	if err != nil {
		return model.NoDecl, err
	}
	bs.Key = model.StableKey{Package: dw.pkg, Receiver: owner + " defined in " + dw.file.Path}.Hash()
	bs.Type = lower.TypeOf(dw.fb, dw.pkg, ctree.Record("", owner, dw.l.recordValues()))
	d := dw.fb.AddDecl(bs)
	defs[owner] = d
	return d, nil
}

// visibility states declaration d's visibility, where its language gives it one (v not zero; the fragment's
// declared access checks that a language declaring none states none).
func (dw *declWriter) visibility(d model.DeclIx, v model.Visibility) {
	if v != model.VisibilityInvalid {
		dw.fb.AddVisibility(d, v)
	}
}

// spec is a declaration of kind and name owned by owner (a member's type; "" at top level), keyed by both.
func (dw *declWriter) spec(kind model.DeclKind, sub uint8, name, owner string, parent model.DeclIx, at ctree.Site) (model.DeclSpec, error) {
	return dw.specOrd(kind, sub, name, owner, 0, parent, at)
}

// specOrd is spec for the ord-th declaration of its owner and name (an overload).
func (dw *declWriter) specOrd(kind model.DeclKind, sub uint8, name, owner string, ord uint32, parent model.DeclIx, at ctree.Site) (model.DeclSpec, error) {
	key := model.StableKey{Package: dw.pkg, Name: name, Receiver: owner, Ordinal: ord}.Hash()
	if kind == model.DeclCallable || kind == model.DeclTypeDecl || kind == model.DeclField || kind == model.DeclVariable {
		dn := declName{key: key, tag: kind == model.DeclTypeDecl && dw.tags}
		if prev, dup := dw.keys[dn]; dup {
			return model.DeclSpec{}, fmt.Errorf("%s: %s %q of %q (ordinal %d) declared twice (first %s)",
				dw.file.Path, kind, name, owner, ord, prev)
		}
		dw.keys[dn] = fmt.Sprint(at.Start)
	}
	return model.DeclSpec{Kind: kind, Sub: sub, Parent: parent, Name: dw.fb.OptString(name), Recv: dw.fb.OptString(owner),
		Key: key, Ord: ord, Type: model.NoType, Site: model.Site{Start: at.Start, End: at.End}, Cond: model.NoCond, Value: model.NoLit,
		Target: model.NoSym, Prov: declared}, nil
}

func (dw *declWriter) typeDecl(t *ctree.Type) error {
	kind := t.Kind
	if kind == model.TypeDeclInvalid {
		kind = model.TypeDeclClass
	}
	ds, err := dw.spec(model.DeclTypeDecl, uint8(kind), t.Name, "", model.NoDecl, t.Site)
	if err != nil {
		return err
	}
	if kind == model.TypeDeclAlias {
		ds.Type = lower.TypeOf(dw.fb, dw.pkg, t.Aliased)
	}
	ds.Flags = model.DeclExported
	if t.Nominal {
		ds.Flags |= model.DeclNominal
	}
	if t.Outside && !t.Final {
		ds.Flags |= model.DeclOutside
	}
	if t.MixesIn {
		ds.Flags |= model.DeclMixesIn
	}
	if t.NominalMembers {
		ds.Flags |= model.DeclNominalMembers
	}
	if t.Abstract {
		ds.Flags |= model.DeclAbstract
	}
	d := dw.fb.AddDecl(ds)
	dw.visibility(d, t.Visibility)
	if len(t.Decorators) > 0 {
		dw.decor = append(dw.decor, decorated{target: d, decs: t.Decorators})
	}
	orders := map[model.BaseKind]uint32{} // per kind of base
	for i, b := range t.Bases {
		kind := model.BaseExtends
		if b.Before {
			kind = model.BasePrepends
		}
		bs, err := dw.spec(model.DeclBase, uint8(kind), "", t.Name+"^", d, b.Site)
		if err != nil {
			return err
		}
		bs.Key = model.StableKey{Package: dw.pkg, Receiver: t.Name + "^", Ordinal: uint32(i)}.Hash()
		bs.Recv, bs.Order = model.NoStr, orders[kind] // precedence as written (C3 reads them so: Python, C++)
		orders[kind]++
		bs.Type = lower.TypeOf(dw.fb, dw.pkg, ctree.Record(b.Pkg, b.Name, dw.l.recordValues()))
		dw.fb.AddDecl(bs)
	}
	for _, v := range t.Variants {
		vs, err := dw.spec(model.DeclVariant, 0, v.Name, t.Name, d, v.Site)
		if err != nil {
			return err
		}
		vs.Value, vs.Flags = dw.fb.AddLit(model.LitInt, uint64(v.Value), dw.fb.String(strconv.FormatInt(v.Value, 10))), model.DeclExported
		dw.fb.AddDecl(vs)
	}
	for i, f := range t.Fields {
		fs, err := dw.spec(model.DeclField, uint8(model.FieldNamed), f.Name, t.Name, d, f.Site)
		if err != nil {
			return err
		}
		fs.Type, fs.Order, fs.Flags = lower.TypeOf(dw.fb, dw.pkg, f.Type), uint32(i), model.DeclExported
		if f.NotImported {
			fs.Flags |= model.DeclBodyNotImported
		}
		if f.Outside {
			fs.Flags |= model.DeclOutside
		}
		if f.NamedUnseen {
			fs.Flags |= model.DeclNamedUnseen
		}
		if f.ReadOnly {
			fs.Flags |= model.DeclReadOnly
		}
		dw.visibility(dw.fb.AddDecl(fs), f.Visibility)
	}
	for _, m := range t.Methods {
		if err := dw.callable(m, d); err != nil {
			return err
		}
	}
	return nil
}

// callable writes a callable with its receiver, parameters and result; one with a body gets its Callables row, and
// its closures are declared under it.
func (dw *declWriter) callable(f *ctree.Func, parent model.DeclIx) error {
	key := KeyText(f)
	d, err := dw.declare(f, parent, f.Name, f.Owner, f.Owner, key, keyID(f))
	if err != nil || f.Body == nil {
		return err
	}
	ord := uint32(0)
	return dw.closures(f, d, key, keyID(f), &ord)
}

// closures declares the closures in g's body, under g's declaration d, named under top (the enclosing declared
// callable's KeyText) and keyed under topID (its keyID) with ordinals in source order, nested ones after their
// parent.
func (dw *declWriter) closures(g *ctree.Func, d model.DeclIx, top, topID string, ord *uint32) error {
	var err error
	ctree.Walk(g.Body, func(e *ctree.Expr) bool {
		if err != nil || e.Kind != ctree.ExprClosure {
			return err == nil
		}
		c := e.Func
		if c == nil || c.Kind != model.CallableClosure || c.Body == nil {
			err = fmt.Errorf("%s: a closure at %d without its callable", dw.file.Path, e.Site.Start)
			return false
		}
		c.Parent, c.Ord = top, *ord
		*ord++
		var cd model.DeclIx
		if cd, err = dw.declare(c, d, "", top, topID, closureName(top, c.Ord), closureName(topID, c.Ord)); err == nil {
			err = dw.closures(c, cd, top, topID, ord)
		}
		return false
	})
	return err
}

// declare writes callable f as name of owner (a closure: no name in its key, owned by its top callable's key text), its key
// hashing keyOwner for the owner (a closure: its top callable's keyID), with its receiver, parameters and result
// named under key (KeyText) and keyed under id (keyID); one with a body gets its Callables row and a lowering task
// named key.
func (dw *declWriter) declare(f *ctree.Func, parent model.DeclIx, name, owner, keyOwner, key, id string) (model.DeclIx, error) {
	ds, err := dw.specOrd(model.DeclCallable, uint8(f.Kind), name, owner, f.Ord, parent, f.Site)
	if err != nil {
		return model.NoDecl, err
	}
	if keyOwner != owner {
		ds.Key = model.StableKey{Package: dw.pkg, Name: name, Receiver: keyOwner, Ordinal: f.Ord}.Hash()
	}
	if f.Kind == model.CallableClosure && f.Name != "" {
		// a closure the source names (a nested def, a lambda bound to a name: Func.Name) is declared under that name,
		// as TypeScript declares a const-bound arrow; its key stays its top callable's and ordinal, as an unnamed
		// closure's, so naming it moves no identity
		ds.Name = dw.fb.OptString(f.Name)
	}
	ds.Type = dw.funcType(f)
	if f.Exported {
		ds.Flags |= model.DeclExported
	}
	if f.Outside {
		ds.Flags |= model.DeclOutside
	}
	if f.Virtual {
		ds.Flags |= model.DeclVirtual
	}
	if f.Abstract {
		ds.Flags |= model.DeclAbstract
	}
	if f.Body != nil {
		ds.Flags |= model.DeclHasBody
	}
	if f.NotImported {
		if f.Body != nil {
			return model.NoDecl, fmt.Errorf("%s: %s is a callable whose body is not imported, and has a body", dw.file.Path, key)
		}
		ds.Flags |= model.DeclBodyNotImported
	}
	if f.Synthetic {
		ds.Flags |= model.DeclSynthetic
	}
	if f.Async {
		ds.Flags |= model.DeclAsync
	}
	if f.Generator {
		ds.Flags |= model.DeclGenerator
	}
	d := dw.fb.AddDecl(ds)
	if f.Match != "" {
		dw.fb.SetMatch(d, dw.fb.String(f.Match))
	}
	for i, b := range f.Bases {
		bs, err := dw.spec(model.DeclBase, uint8(model.BaseExtends), "", key+"^", d, b.Site)
		if err != nil {
			return model.NoDecl, err
		}
		bs.Key = model.StableKey{Package: dw.pkg, Receiver: id + "^", Ordinal: uint32(i)}.Hash()
		bs.Recv, bs.Order = model.NoStr, uint32(i)
		bs.Type = lower.TypeOf(dw.fb, dw.pkg, ctree.Record(b.Pkg, b.Name, dw.l.recordValues()))
		dw.fb.AddDecl(bs)
	}
	dw.visibility(d, f.Visibility)
	dw.declOf[f] = d
	if len(f.Decorators) > 0 {
		dw.decor = append(dw.decor, decorated{target: d, decs: f.Decorators})
	}
	if f.Instance {
		rs, err := dw.spec(model.DeclParam, uint8(model.ParamReceiver), "this", key+"(this", d, f.Site)
		if err != nil {
			return d, err
		}
		rs.Key = model.StableKey{Package: dw.pkg, Name: "this", Receiver: id + "(this"}.Hash()
		rs.Type = lower.TypeOf(dw.fb, dw.pkg, ctree.PointerTo(ctree.Record("", f.Owner, dw.l.recordValues())))
		dw.fb.AddDecl(rs)
	}
	if f.Doc != "" {
		dw.fb.AddAttribute(d, model.AttributeDoc, model.NoStr, dw.fb.String(f.Doc), model.Site{Start: f.Site.Start, End: f.Site.End})
	}
	for i, p := range f.Params {
		if err := dw.param(p, d, key, id, uint32(i), 0); err != nil {
			return d, err
		}
	}
	for i, p := range f.SignatureParams {
		// after the positional ones, keyed apart from them (a position of the callable's type is no ordinal here)
		if err := dw.param(p, d, key, id+"(*", uint32(len(f.Params)+i), model.DeclSignatureOnly); err != nil {
			return d, err
		}
	}
	if f.Result != nil && !f.Result.IsVoid() {
		rs, err := dw.spec(model.DeclResult, uint8(model.ResultUnnamed), "", key+")", d, f.Site)
		if err != nil {
			return d, err
		}
		rs.Key = model.StableKey{Package: dw.pkg, Receiver: id + ")"}.Hash()
		if f.Result.Kind != ctree.TypeUnknown {
			rs.Type = lower.TypeOf(dw.fb, dw.pkg, f.Result) // a result whose type the source does not state has none
		}
		dw.fb.AddDecl(rs)
	}
	if f.Body == nil {
		return d, nil
	}
	h := sourceHash(dw.content, f.Site)
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(d, f.Site.Start, h, h, f.Role, 0)
	dw.tasks = append(dw.tasks, task{row: row, fn: f, origin: f.Site.Start, name: key})
	return d, nil
}

// decorators writes an AttributeDecorator row per decorator: on its declaration, keyed by its expression as
// written, naming the call op of the body that applies it (its scope's) and the declaration it resolves to. A
// decorator no lowered body applies names no call.
func (dw *declWriter) decorators() {
	calls := map[*ctree.Func]map[*ctree.Expr]model.OpIx{}
	for _, tk := range dw.tasks {
		calls[tk.fn] = tk.stats.Calls
	}
	for _, d := range dw.decor {
		for _, dec := range d.decs {
			ref := model.AttributeRef{Scope: model.NoDecl, Call: model.NoOp, Ref: model.NoSym}
			if scope, ok := dw.declOf[dec.Scope]; ok {
				if op, ok := calls[dec.Scope][dec.Apply]; ok {
					ref.Scope, ref.Call = scope, op
				}
			}
			if sp, ok := lower.SymSpec(dw.pkg, dec.Sym); ok {
				ref.Ref = dw.fb.Sym(sp)
			}
			dw.fb.AddAttributeRef(d.target, model.AttributeDecorator, dw.fb.OptString(dec.Key), model.NoStr,
				model.Site{Start: dec.Site.Start, End: dec.Site.End}, ref)
		}
	}
}
