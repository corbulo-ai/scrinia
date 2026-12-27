package rust

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// fragWriter writes one owned file's declaration fragment: its modules (DeclNamespace), its use and extern crate
// items (DeclImport, resolved), every other item's declarations with the types their signatures name, their
// attributes and doc comments, the presence conditions of the file and of each declaration, and syntax gaps.
type fragWriter struct {
	p  *plan
	u  *unit
	h  *header
	m  member
	fb *translate.File
	*typer
	vis     *visibility
	env     *env                   // the crate's signatures, filled as declarations are written
	ords    map[[2]string]uint32   // (scope, name) → imports of that name so far: the ordinal of the next
	unres   map[string]bool        // unresolved records written (one per symbol or name and reason)
	nsDecl  map[int32]model.DeclIx // header module index → its namespace declaration
	tasks   []bodyTask             // the callables with bodies, in Callables row order
	inits   []initSrc              // the file's initialisers
	err     error                  // the first error
	ctx     context.Context        // for macro token trees parsed again (thread_local!)
	curImpl *implRec               // the impl whose members are being written
	noteMod string                 // the module of the item whose attributes are being written (attribute macros resolve there)
	trees   []*treesitter.Tree     // cfg_select! arms and expansions parsed again, closed when the fragment is written
	// segBlocks are the body expansions parsed (each once), with their blocks
	segBlocks map[*segment]segBlock
	src       []byte                 // the file's text with its expansions (fe.ext)
	fe        *fileExp               // the file's expansions
	itemNames map[int]map[string]int // by task (fw.tasks), how many items of its body take each name (noteItems)
}

// emitter writes one item's declarations; units are written in source order.
type emitter struct {
	start uint32
	emit  func()
}

// fileFragment writes a member file's fragment as a member of unit u: the file is parsed again (its header's facts
// hold names, not signatures) and its items written in source order.
func (p *plan) fileFragment(ctx context.Context, u *unit, m member, content []byte, t *crateTable, v *visibility, e *env, fe *fileExp) (out []byte, tasks []bodyTask, err error) {
	file, h := p.files[m.file], fe.head
	fe.fill(content)
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, nil, err
	}
	tr, err := treesitter.Parse(ctx, p.lang.grammar, content)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	var fwTrees *[]*treesitter.Tree
	defer func() {
		if fwTrees != nil {
			for _, t := range *fwTrees {
				err = errors.Join(err, t.Close())
			}
		}
	}()
	fb := translate.NewFile(model.FileHeader{Lang: ID, Semantics: model.UnitImportsStated, Access: model.DeclaredAccessStated, Values: model.DeclaredValuesStated, Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsFlagged, Class: file.Class, Size: size, NonBlank: lang.NonBlankLines(content),
		Content: file.Content, Cond: model.NoCond}, lang.LineStarts(content))
	fb.SetPath(file.Path, u.target.name)
	fw := &fragWriter{p: p, u: u, h: h, m: m, fb: fb, vis: v, env: e, ords: map[[2]string]uint32{}, unres: map[string]bool{},
		nsDecl: map[int32]model.DeclIx{}, ctx: ctx, src: fe.ext, fe: fe}
	fwTrees = &fw.trees
	ty, err := newTyper(p.lang.grammar, tr, content, t, u.id)
	if err != nil {
		return nil, nil, err
	}
	ty.w.src, ty.w.fe = fe.ext, fe
	fw.typer = ty
	ty.note = func(k model.UnresolvedKind, name string, r model.Reason, s *translate.SymSpec, at treesitter.Node) {
		sym := model.NoSym
		if s != nil {
			sym = fb.Sym(*s)
		}
		fw.unresolved(k, name, r, sym, fw.site(at))
	}
	if m.cond != nil {
		fb.SetCond(fw.cond(m.cond))
	}
	var units []emitter
	for i, x := range h.Mods {
		i := int32(i)
		units = append(units, fw.headed(x.Start, func() { fw.namespace(i) }))
	}
	for _, x := range h.Uses {
		units = append(units, fw.headed(x.Start, func() { fw.use(x) }))
	}
	for _, x := range h.Externs {
		units = append(units, fw.headed(x.Start, func() { fw.extern(x) }))
	}
	// The file's condition (every cfg from the crate root to it, a #[cfg_attr(p, path = …)] alternative's p
	// among them) is its items' condition, as an inline module's is its items': the index keeps every
	// configuration, so two alternative files of one module declare under distinct conditions (distinct keys).
	units = append(units, fw.items(tr.Root(), m.modPath, m.cond, -1)...)
	sort.SliceStable(units, func(a, b int) bool { return units[a].start < units[b].start })
	for _, e := range units {
		e.emit()
	}
	fw.initCallable(file.Path)
	for _, g := range h.Gaps {
		open := model.LayerControl
		if hidesCode(tr.Source()[g.Start:g.End]) {
			open |= model.LayerValue | model.LayerCall | model.LayerDecl
		}
		fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
			Construct: model.ConstructID{Lang: ID, Row: rSyntaxGap}, Open: open,
			Site: model.Site{Start: g.Start, End: g.End}, Sym: model.NoSym})
	}
	for _, x := range h.Hidden {
		if fe.expanded[span{x.Start, x.End}] {
			continue // expanded: its declarations are read
		}
		fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueRegion, Reason: model.ReasonUnexpandedMacro,
			Construct: model.ConstructID{Lang: ID, Row: x.Row}, Open: model.LayerDecl, Site: fw.spanSite(x.Start, x.End), Sym: model.NoSym})
	}
	if fw.err == nil {
		fw.err = fw.missing
	}
	if fw.err != nil {
		return nil, nil, fw.err
	}
	frag, err := fb.Finish()
	if err != nil {
		return nil, nil, err
	}
	if err := translate.CheckDeclKeys([]*model.FileFragment{frag}, []string{file.Path}); err != nil {
		return nil, nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, nil, err
	}
	out, err = b.Bytes()
	return out, fw.tasks, err
}

// declFields are the grammar fields the declaration and body walks read.
var declFields = []string{"name", "alias", "path", "list", "body", "value", "arguments", "argument", "left", "type",
	"type_parameters", "parameters", "return_type", "trait", "bounds", "pattern", "element", "length",
	"type_arguments", "default_type", "function", "field", "right", "operator", "condition",
	"consequence", "alternative", "macro"}

// newTyper binds a typer and its walker to a parsed file.
func newTyper(g *treesitter.Grammar, tr *treesitter.Tree, content []byte, t *crateTable, unitID string) (*typer, error) {
	ty := &typer{w: &walker{t: tr, g: g, h: newHeader(), lines: lang.LineStarts(content), rowOf: map[treesitter.Kind]uint16{}},
		fld: map[string]treesitter.Field{}, t: t, unitID: unitID}
	var errs []error
	for _, n := range declFields {
		id, err := g.Field(n)
		errs = append(errs, err)
		ty.fld[n] = id
	}
	w := ty.w
	w.f.name, w.f.alias, w.f.path, w.f.list = ty.fld["name"], ty.fld["alias"], ty.fld["path"], ty.fld["list"]
	w.f.body, w.f.value, w.f.arguments, w.f.argument = ty.fld["body"], ty.fld["value"], ty.fld["arguments"], ty.fld["argument"]
	w.f.left = ty.fld["left"]
	return ty, errors.Join(errs...)
}

// fieldType maps the type in a node's field into the fragment's tables (NoType when absent).
func (fw *fragWriter) fieldType(n treesitter.Node, field string, tc tctx) model.TypeIx {
	return intern(fw.typer.fieldType(n, field, tc), fw.fb)
}

// bounds maps trait bounds into the fragment's tables.
func (fw *fragWriter) bounds(ns []treesitter.Node, tc tctx) model.TypeIx {
	return intern(fw.typer.bounds(ns, tc), fw.fb)
}

// spec is a declaration of this file with its stable key: the crate, the name, the key's receiver (the owner, and
// for a trait impl's member the trait), an ordinal and the condition.
func (fw *fragWriter) spec(kind model.DeclKind, sub uint8, name, recv, keyRecv string, c *cond, ord uint32, site model.Site) model.DeclSpec {
	ds := model.DeclSpec{Kind: kind, Sub: sub, Parent: model.NoDecl, Name: fw.fb.OptString(name), Recv: fw.fb.OptString(recv),
		Ord: ord, Type: model.NoType, Site: site, Cond: model.NoCond, Value: model.NoLit, Target: model.NoSym,
		Prov: model.Prov(model.BasisSyntax, model.CompletenessExact)}

	var canon []byte
	if c != nil {
		ds.Cond = fw.cond(c)
		f := fw.fb.Fragment()
		b, err := model.CanonicalCond(&f.Conds, &f.Strings, ds.Cond)
		if err != nil && fw.err == nil {
			fw.err = err
		}
		canon = b
	}
	ds.Key = model.StableKey{Package: fw.u.id, Name: name, Receiver: keyRecv, Ordinal: ord, Cond: canon}.Hash()
	return ds
}

// cond adds a condition's nodes to the fragment.
func (fw *fragWriter) cond(c *cond) model.CondIx {
	switch c.op {
	case model.CondAtom:
		return fw.fb.AddCond(model.CondAtom, fw.fb.String(c.atom))
	case model.CondTrue:
		return fw.fb.AddCond(model.CondTrue, model.NoStr)
	case model.CondInvalid, model.CondNot, model.CondAnd, model.CondOr:
	}
	kids := make([]model.CondIx, len(c.kids))
	for i, k := range c.kids {
		kids[i] = fw.cond(k)
	}
	return fw.fb.AddCond(c.op, model.NoStr, kids...)
}

// site is a node's site.
// site is a node's site in the file: an expansion's node stands at the invocation, or at the caller's tokens.
func (fw *fragWriter) site(n treesitter.Node) model.Site { return fw.spanSite(n.Start(), n.End()) }

// spanSite is a span's site in the file (fileExp.origin).
func (fw *fragWriter) spanSite(start, end uint32) model.Site {
	o, _ := fw.fe.origin(start, end)
	return model.Site{Start: o.start, End: o.end}
}

// headed is the emitter of a header fact at offset start: one an expansion read is DeclExpanded.
func (fw *fragWriter) headed(start uint32, emit func()) emitter {
	if start < fw.fe.size {
		return emitter{start: start, emit: emit}
	}
	return emitter{start: start, emit: func() { fw.expanded(emit) }}
}

// expanded runs emit, marking the declarations it writes DeclExpanded (an expansion's).
func (fw *fragWriter) expanded(emit func()) {
	d := &fw.fb.Fragment().Decls
	from := len(d.Kind)
	emit()
	for i := from; i < len(d.Kind); i++ {
		d.Flags[i] |= model.DeclExpanded
	}
}

// unresolved writes an unresolved record once per kind, name, symbol and reason.
func (fw *fragWriter) unresolved(k model.UnresolvedKind, name string, r model.Reason, s model.SymIx, at model.Site) {
	key := fmt.Sprintf("%d\x00%s\x00%d\x00%d", k, name, r, s)
	if s != model.NoSym {
		key = fmt.Sprintf("%d\x00sym%d\x00%d", k, s, r)
	}
	if fw.unres[key] {
		return
	}
	fw.unres[key] = true
	fw.fb.AddUnresolved(model.UnresolvedSpec{Kind: k, Name: fw.fb.String(name), Reason: r, Site: at, Sym: s, Op: model.NoOp})
}

// fragmentOf reads the file fragment a settled declaration sub-unit stored.
func fragmentOf(out []byte) (*model.FileFragment, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return nil, fmt.Errorf("the declarations' output holds no file fragment")
	}
	var f model.FileFragment
	if err := b.View(i, store.SecFile, &f); err != nil {
		return nil, err
	}
	return &f, nil
}
