package golang

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/build/constraint"

	"go/types"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// declTrans builds one file's declaration fragment.
type declTrans struct {
	t    *unitTrans
	f    *ast.File
	fb   *translate.File
	st   *stats
	path string
	base string
	cond model.CondIx
	// condKey is the canonical encoding of cond, the Cond of every declaration key of the file
	condKey []byte
	docs    map[*ast.CommentGroup]bool
	// outside: code outside the repository can name this file's exported declarations (a package outside main,
	// internal/ and an application module, a file that is not a test)
	outside bool
}

var directiveLine = regexp.MustCompile(`^//[a-z0-9]+:[a-z0-9]`)

func (d *declTrans) site(n ast.Node) model.Site {
	return model.Site{Start: uint32(d.t.offset(n.Pos())), End: uint32(d.t.offset(d.t.end(n)))}
}

func (d *declTrans) prov() model.Provenance {
	return model.Prov(model.BasisTyped, model.CompletenessExact)
}

// key is a declaration's stable key hash: package, name, receiver or owner, ordinal, and the file's condition.
func (d *declTrans) key(name, recv string, ord uint32) model.KeyHash {
	return model.StableKey{Package: d.t.u.pkgID, Name: name, Receiver: recv, Ordinal: ord, Cond: d.condKey}.Hash()
}

func (d *declTrans) decl(s model.DeclSpec, name, recv string, ord uint32) model.DeclIx {
	return d.declKeyed(s, name, recv, recv, ord)
}

// declKeyed records a declaration whose stable key names an owner it does not store (a closure or a type
// declared in a function: its parent is the owner).
func (d *declTrans) declKeyed(s model.DeclSpec, name, recv, keyRecv string, ord uint32) model.DeclIx {
	s.Name, s.Recv, s.Ord = d.fb.OptString(name), d.fb.OptString(recv), ord
	if name == "_" {
		s.Name = model.NoStr
	}
	s.Key = d.key(name, keyRecv, ord)
	if s.Flags&model.DeclExported != 0 && d.outside {
		s.Flags |= model.DeclOutside
	}
	if s.Prov == (model.Provenance{}) {
		s.Prov = d.prov()
	}
	if (s.Kind == model.DeclVariable || s.Kind == model.DeclField) && d.t.partial() {
		s.Flags |= model.DeclBodyNotImported // its readers and writers are in the library's code, never imported
	}
	local := s.Parent != model.NoDecl && d.fb.Fragment().Decls.Kind[s.Parent] == model.DeclCallable
	x := d.fb.AddDecl(s)
	if v, ok := goVisibility(s, name, local); ok {
		d.fb.AddVisibility(x, v)
	}
	return x
}

// goVisibility is a declaration's visibility by Go's rule: an exported name (an upper-case first letter) is visible
// to every package that imports the declaring one, any other name in its own package (Package). A declaration
// local to a function (a closure, a type declared in a body), a parameter or result, an import and the blank name
// have none.
func goVisibility(s model.DeclSpec, name string, local bool) (model.Visibility, bool) {
	if local || name == "" || name == "_" {
		return model.VisibilityInvalid, false
	}
	switch s.Kind {
	case model.DeclCallable:
		if model.CallableKind(s.Sub) == model.CallableClosure || model.CallableKind(s.Sub) == model.CallableInitFunc ||
			model.CallableKind(s.Sub) == model.CallablePackageInit {
			return model.VisibilityInvalid, false // no name code can call it by
		}
	case model.DeclTypeDecl, model.DeclField, model.DeclVariable:
	case model.DeclInvalid, model.DeclImport, model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclBase,
		model.DeclNamespace, model.DeclVariant:
		return model.VisibilityInvalid, false
	}
	if exported(name) != 0 {
		return model.VisibilityPublic, true
	}
	return model.VisibilityPackage, true
}

func spec(kind model.DeclKind, sub uint8) model.DeclSpec {
	return model.DeclSpec{Kind: kind, Sub: sub, Parent: model.NoDecl, Type: model.NoType, Cond: model.NoCond,
		Value: model.NoLit, Target: model.NoSym}
}

// condOf converts a build-constraint expression into condition nodes, flattening nested conjunctions and
// disjunctions.
func (d *declTrans) condOf(e constraint.Expr) model.CondIx {
	switch x := e.(type) {
	case *constraint.TagExpr:
		return d.fb.AddCond(model.CondAtom, d.fb.String(x.Tag))
	case *constraint.NotExpr:
		return d.fb.AddCond(model.CondNot, model.NoStr, d.condOf(x.X))
	case *constraint.AndExpr:
		return d.fb.AddCond(model.CondAnd, model.NoStr, d.flatten(x, true)...)
	case *constraint.OrExpr:
		return d.fb.AddCond(model.CondOr, model.NoStr, d.flatten(x, false)...)
	}
	return model.NoCond
}

func (d *declTrans) flatten(e constraint.Expr, and bool) []model.CondIx {
	switch x := e.(type) {
	case *constraint.AndExpr:
		if and {
			return append(d.flatten(x.X, and), d.flatten(x.Y, and)...)
		}
	case *constraint.OrExpr:
		if !and {
			return append(d.flatten(x.X, and), d.flatten(x.Y, and)...)
		}
	}
	return []model.CondIx{d.condOf(e)}
}

// fileCond is the file's presence condition: its constraint expression, file-name suffix and cgo, together.
func (d *declTrans) fileCond(fa facts) model.CondIx {
	var parts []model.CondIx
	if fa.Expr != "" {
		if e, err := constraint.Parse("//go:build " + fa.Expr); err == nil {
			if and, ok := e.(*constraint.AndExpr); ok {
				parts = append(parts, d.flatten(and, true)...)
			} else {
				parts = append(parts, d.condOf(e))
			}
		}
	}
	for _, tag := range []string{fa.NameOS, fa.NameArch} {
		if tag != "" {
			parts = append(parts, d.fb.AddCond(model.CondAtom, d.fb.String(tag)))
		}
	}
	if fa.Cgo {
		parts = append(parts, d.fb.AddCond(model.CondAtom, d.fb.String("cgo")))
	}
	switch len(parts) {
	case 0:
		return model.NoCond
	case 1:
		return parts[0]
	}
	return d.fb.AddCond(model.CondAnd, model.NoStr, parts...)
}

// newDeclTrans starts file fi's declaration fragment: its header, path and presence condition, whose canonical
// encoding is the Cond of every declaration key of the file.
func (t *unitTrans) newDeclTrans(fi int, f *ast.File) (*declTrans, error) {
	lf := t.p.files[fi]
	content := t.content[lf.Path]
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	h := model.FileHeader{Lang: ID, Semantics: model.UnitImportsStated | model.UnitSettableStated | model.UnitPlainKeys | model.UnitTurnsStated | model.UnitPrintsStated, Access: model.DeclaredAccessStated, Values: model.DeclaredValuesStated, Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsStated, Discards: model.DeclaredDiscardsStated, Class: lf.Class, Size: size, NonBlank: lang.NonBlankLines(content), Content: lf.Content, Cond: model.NoCond}
	d := &declTrans{t: t, f: f, fb: translate.NewFile(h, lang.LineStarts(content)), st: newStats(), path: lf.Path,
		base: path.Base(lf.Path), docs: map[*ast.CommentGroup]bool{},
		outside: !t.internal() && lf.Class != model.CodeClassTest}
	d.fb.SetPath(lf.Path, f.Name.Name)
	d.cond = d.fileCond(t.p.headers[fi].Facts)
	d.fb.SetCond(d.cond)
	fr := d.fb.Fragment()
	if d.condKey, err = model.CanonicalCond(&fr.Conds, &fr.Strings, d.cond); err != nil {
		return nil, err
	}
	return d, nil
}

// typeDeclKey is the key of the declaration of the unit's type tn (as translateFile keys it, in the file declaring
// it); ok is false when no file of the unit declares it.
func (t *unitTrans) typeDeclKey(tn *types.TypeName) (key model.KeyHash, ok bool, err error) {
	name := t.fset.Position(tn.Pos()).Filename
	for _, fi := range t.u.files {
		if t.p.files[fi].Path != name {
			continue
		}
		f := t.syntax[name]
		if f == nil {
			return key, false, nil
		}
		d, err := t.newDeclTrans(fi, f)
		if err != nil {
			return key, false, err
		}
		return d.key(tn.Name(), t.localOwner[tn], t.typeOrd[tn]), true, nil
	}
	return key, false, nil
}

// syntaxGap states that what is declared at s is not known.
func (d *declTrans) syntaxGap(s model.Site) {
	d.fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
		Construct: model.ConstructID{Lang: ID, Row: rD14}, Open: model.LayerDecl, Site: s, Sym: model.NoSym})
	d.st.Rows[rD14]++
}

// brokenDecls states a gap for each syntax error of the file outside a BadDecl: from it to the next declaration that
// was read, or the file's end. The parser gives most broken declarations as sound ones (func ) { is a function named _,
// a missing brace a longer body) and passes over what follows them, whole functions too.
func (d *declTrans) brokenDecls() {
	to := 0 // the end of the last gap
	for _, at := range d.t.broken[d.path] {
		if at < to {
			continue
		}
		end, bad := len(d.t.content[d.path]), false
		for _, decl := range d.f.Decls {
			from := d.t.offset(decl.Pos())
			if _, ok := decl.(*ast.BadDecl); ok && from <= at && at < d.t.offset(d.t.end(decl)) {
				bad = true
				break
			}
			if from > at {
				end = from
				break
			}
		}
		if bad {
			continue
		}
		to = end
		d.syntaxGap(model.Site{Start: uint32(at), End: uint32(end)})
	}
}

// translateFile builds one file's declaration fragment and its init scope body (a sub-unit's work).
func (t *unitTrans) translateFile(fi int, f *ast.File, bodyInputs map[string][32]byte, shapes map[*ast.FuncDecl]*bodyShape) ([]byte, error) {
	d, err := t.newDeclTrans(fi, f)
	if err != nil {
		return nil, err
	}
	d.st.Rows[rD01]++
	d.collectDocs()
	d.fileAttributes()
	for _, im := range f.Imports {
		d.importDecl(im)
	}
	var vars []*ast.ValueSpec
	for _, decl := range f.Decls {
		switch x := decl.(type) {
		case *ast.GenDecl:
			vars = append(vars, d.genDecl(x)...)
		case *ast.FuncDecl:
			if x.Body != nil && shapes[x] == nil {
				return nil, fmt.Errorf("%s: function %s has a body and no shape (fileCallables)", d.path, x.Name.Name)
			}
			d.funcDecl(x, bodyInputs, shapes[x])
		case *ast.BadDecl:
			// the parser skips to the next import, const, type or var keyword (go/parser parseDecl), so the
			// skipped text may hold functions and methods: the package's method sets are not all known (link
			// hiddenDecls)
			d.syntaxGap(d.site(x))
		}
	}
	d.brokenDecls()
	var bodies []lang.NamedBody
	initRow := uint32(0)
	if len(vars) > 0 && t.inits {
		di := d.decl(model.DeclSpec{Kind: model.DeclCallable, Sub: uint8(model.CallablePackageInit), Parent: model.NoDecl,
			Type: model.NoType, Cond: model.NoCond, Value: model.NoLit, Target: model.NoSym, Flags: model.DeclHasBody}, "", d.base, 0)
		var src []byte
		for _, v := range vars {
			src = append(src, t.content[d.path][t.offset(v.Pos()):t.offset(t.end(v))]...)
		}
		rows, err := lang.Offset32(len(d.fb.Fragment().Callables.Decl))
		if err != nil {
			return nil, err
		}
		initRow = rows
		d.fb.AddCallable(di, 0, sha256.Sum256(src), bodyInputs["init:"+d.base], model.RoleInit, 0)
		body, cls, err := t.initBody(f, vars, d.st)
		if err != nil {
			return nil, err
		}
		bodies = append([]lang.NamedBody{{Name: "init:" + d.base, Body: body}}, cls...)
		var nodes []ast.Node
		for _, v := range vars {
			nodes = append(nodes, v)
		}
		d.bodyDecls(di, "init:"+d.base, bodyInputs["init:"+d.base], t.shapeOf(nil, nil, nodes...), nodes...)
	}
	frag, err := d.fb.Finish()
	if err != nil {
		return nil, err
	}
	return t.fragmentBlob(d.st, func(b *store.Builder) error {
		if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
			return err
		}
		return lang.AddBodies(b, initRow, bodies)
	})
}

// collectDocs records every comment group attached to a declaration, a spec or a field: the rest are free.
func (d *declTrans) collectDocs() {
	ast.Inspect(d.f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.GenDecl:
			d.docs[x.Doc] = true
		case *ast.FuncDecl:
			d.docs[x.Doc] = true
		case *ast.ValueSpec:
			d.docs[x.Doc], d.docs[x.Comment] = true, true
		case *ast.TypeSpec:
			d.docs[x.Doc], d.docs[x.Comment] = true, true
		case *ast.ImportSpec:
			d.docs[x.Doc], d.docs[x.Comment] = true, true
		case *ast.Field:
			d.docs[x.Doc], d.docs[x.Comment] = true, true
		}
		return true
	})
}

// fileAttributes records the build constraint lines, the generated-code line and free directives.
func (d *declTrans) fileAttributes() {
	for _, g := range d.f.Comments {
		before := g.Pos() < d.f.Package
		for _, c := range g.List {
			switch {
			case before && (constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text)):
				v := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(c.Text, "//go:build"), "// +build"))
				d.fb.AddAttribute(model.NoDecl, model.AttributeBuildConstraint, model.NoStr, d.fb.String(v), d.site(c))
				d.st.Rows[rD02]++
			case before && generatedLine.MatchString(c.Text):
				d.fb.AddAttribute(model.NoDecl, model.AttributeGeneratedHeader, model.NoStr, d.fb.String(c.Text), d.site(c))
				d.st.Rows[rD06]++
			case !d.docs[g] && directiveLine.MatchString(c.Text) && !constraint.IsGoBuild(c.Text):
				d.directive(model.NoDecl, c)
			}
		}
	}
}

func (d *declTrans) directive(target model.DeclIx, c *ast.Comment) {
	text := strings.TrimPrefix(c.Text, "//")
	key, value, _ := strings.Cut(text, " ")
	d.fb.AddAttribute(target, model.AttributeDirective, d.fb.String(key), d.fb.String(strings.TrimSpace(value)), d.site(c))
	d.st.Rows[rD05]++
}

// doc records a declaration's doc text and the directives inside its doc comment.
func (d *declTrans) doc(target model.DeclIx, g *ast.CommentGroup) {
	if g == nil {
		return
	}
	if text := strings.TrimSpace(g.Text()); text != "" {
		d.fb.AddAttribute(target, model.AttributeDoc, model.NoStr, d.fb.String(text), d.site(g))
		d.st.Rows[rD06]++
	}
	for _, c := range g.List {
		if directiveLine.MatchString(c.Text) {
			d.directive(target, c)
		}
	}
}

func (d *declTrans) importDecl(im *ast.ImportSpec) {
	p, err := strconv.Unquote(im.Path.Value)
	if err != nil {
		d.dropped(im, rD03)
		return
	}
	s := spec(model.DeclImport, uint8(model.ImportPlain))
	s.Site, s.Target = d.site(im), d.fb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: d.t.u.packageID(p)})
	name := ""
	switch {
	case p == "C":
		s.Sub, name = uint8(model.ImportForeign), "C"
		d.st.Rows[rD04]++
	case im.Name != nil && im.Name.Name == "_":
		s.Sub, name = uint8(model.ImportBlank), "_"
	case im.Name != nil && im.Name.Name == ".":
		s.Sub, name = uint8(model.ImportDot), "."
	case im.Name != nil:
		s.Sub, name = uint8(model.ImportAlias), im.Name.Name
	default:
		if bn, ok := d.t.boundName(d.f, p); ok {
			name = bn // an unresolved import's name is the one the file's code binds it by, not the checker's stand-in
		} else if pn, ok := d.t.info.Implicits[im].(*types.PkgName); ok {
			name = pn.Name()
		} else {
			name = path.Base(p)
		}
	}
	d.st.Rows[rD03]++
	di := d.decl(s, name, "", 0)
	for _, r := range d.t.u.imports {
		if r.Path == p && r.Kind == importUnresolved {
			d.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedImport, Name: d.fb.String(p), Reason: r.Reason,
				Site: d.site(im), Sym: s.Target, Op: model.NoOp})
		}
	}
	doc := im.Doc
	if doc == nil {
		doc = d.singleDoc(im)
	}
	d.doc(di, doc)
}

// singleDoc returns the doc of the declaration holding n when it holds only n.
func (d *declTrans) singleDoc(n ast.Spec) *ast.CommentGroup {
	for _, decl := range d.f.Decls {
		if g, ok := decl.(*ast.GenDecl); ok && len(g.Specs) == 1 && g.Specs[0] == n {
			return g.Doc
		}
	}
	return nil
}

// dropped records a declaration the type checker gave no object (a redeclaration; the unit records the type
// error): it is in the source but stores no declaration, so the fragment says so with a not-modelled record.
func (d *declTrans) dropped(n ast.Node, row uint16) {
	d.fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueRegion, Reason: model.ReasonTypeCheckError,
		Construct: model.ConstructID{Lang: ID, Row: row}, Site: d.site(n), Sym: model.NoSym})
}
