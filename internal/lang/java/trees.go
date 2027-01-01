package java

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// libraryPrefix is the prefix of a Java library package's name (java:java.util), as Python's are py:.
const libraryPrefix = "java:"

// libPkg is the library package name of Java package p.
func libPkg(p string) string { return libraryPrefix + p }

// unit is what every file of the unit says of its classes: the reader translates a file against it (a call names
// the overload ordinal its owner's declarations give it; a field read in an inner class walks out to the class that
// declares it).
type unit struct {
	annotations annotationTable
	classes     map[string]*classInfo // by binary name
	// bySimpleName are their binary names by their own, "" where several have one (classNamed), made once: files are translated side by side
	bySimpleName map[string]string
	bySimple     sync.Once
	// implements are the library types that are not there which a class of the unit names among its supertypes, by their full names
	implements map[string]bool
	served     resources // the ways to the classes that serve requests (resources.go)
	filters    struct {
		once sync.Once
		all  []boundFilter
	}
	named map[string]bool // the classes whose fields code outside can name (fieldOutside), once asked
}

// classInfo is a class of the unit.
type classInfo struct {
	bin, pkg string
	kind     string // CLASS, INTERFACE, ENUM, RECORD, ANNOTATION_TYPE
	super    string // the superclass's binary name ("": none, or a library class)
	ifaces   []string
	// superMissing: a supertype it names is not there, so it may have members that nobody knows
	superMissing bool
	outer        string // the enclosing class's binary name ("": a top-level class)
	inner        bool   // it holds an enclosing instance (an inner, local or anonymous class in an instance context)
	local        bool   // declared in a method's body (a local or anonymous class)
	outside      bool   // code outside the repository can name it (ctree.Type.Outside)
	final        bool
	abstract     bool
	overloads    map[string][]string // per member name, its declarations' erased signatures in order (their ordinals)
	// components are a record's components in order: its accessors' names, which a record pattern calls
	components []string
	// implicit are the components whose accessor the record does not declare: javac generates it after attribution
	// (Lower), so its tree is not in the emitter's output, and the front end declares it (fileTr.accessor)
	implicit map[string]bool
	// fields are the names of its instance fields: a field and a method may share a name (they are of different namespaces,
	// JLS 6.4.1), the field then the name's first declaration
	fields map[string]bool
	// generated: the class or one of its fields carries an annotation whose processor declares members (generators),
	// which javac, running none, does not see
	generated bool
	// anns are its annotations, methods its methods, as the annotations callable reads them (annotations.go)
	anns    []written
	methods []*annotated
	// libraryBases are the library types it extends and implements (libraryBasesOf)
	libraryBases []string
	// holds is, by library type it extends, the simple name of the class it is given as its first type argument (holdsOf)
	holds map[string]string
}

// subclassOf reports whether class c is a or derives from it through the unit's classes.
func (u *unit) subclassOf(c, a string) bool {
	for seen := 0; c != "" && seen < len(u.classes)+1; seen++ {
		if c == a {
			return true
		}
		info := u.classes[c]
		if info == nil {
			return false
		}
		for _, i := range info.ifaces {
			if u.subclassOf(i, a) {
				return true
			}
		}
		c = info.super
	}
	return false
}

// ordinal is a method's overload key and ordinal among its owner's declarations of its name: a field of the name
// first, then its methods by erased signature ("" and 0 when the name is declared once, or the owner is no class of
// the unit).
func (u *unit) ordinal(owner, name, sig string) (overload string, ord uint32) {
	info := u.classes[owner]
	if info == nil {
		return "", 0
	}
	sigs := info.overloads[name]
	first := 0
	if info.fields[name] {
		first = 1
	}
	if len(sigs)+first < 2 {
		return "", 0
	}
	i := sort.SearchStrings(sigs, sig)
	if i == len(sigs) || sigs[i] != sig {
		return "", 0
	}
	return name + sig, uint32(first + i)
}

// readUnit reads the emitter outputs of the unit's files into their checked trees: the unit's classes are indexed
// from every file first, then each file is translated. A file whose output cannot be read, or holds a kind the
// construct table lacks, fails alone (ctree.File.Err).
func readUnit(outs []front.Output, annotations annotationTable) ([]*ctree.File, error) {
	u := &unit{annotations: annotations, classes: map[string]*classInfo{}, implements: map[string]bool{}}
	docs := make([]*doc, len(outs))
	var out []*ctree.File
	for i, o := range outs {
		d, err := decode(o.Bytes)
		if err == nil && d.Path != o.Path {
			err = fmt.Errorf("the output is %s's", d.Path)
		}
		if err == nil && d.File.Unknown != "" {
			err = fmt.Errorf("tree kind %s has no row of the construct table", d.File.Unknown)
		}
		if err != nil {
			out = append(out, &ctree.File{Path: o.Path, Err: fmt.Errorf("%s: %w", o.Path, err)})
			continue
		}
		docs[i] = d
		for _, c := range d.File.Classes {
			u.index(d, c, "")
		}
	}
	for _, info := range u.classes {
		for n, sigs := range info.overloads {
			sort.Strings(sigs)
			info.overloads[n] = dedupe(sigs)
		}
	}
	for _, d := range docs {
		if d == nil {
			continue
		}
		out = append(out, translateFile(u, d))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func dedupe(s []string) []string {
	out := s[:0]
	for i, x := range s {
		if i == 0 || x != s[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// index records class c of file d and the classes declared inside it (members, and local and anonymous classes in
// its bodies), outer its enclosing class.
func (u *unit) index(d *doc, c *Class, outer string) {
	if c.Bin == "" {
		return // a class javac did not enter (a syntax error): its file is rejected
	}
	info := &classInfo{bin: c.Bin, kind: c.Kind, outer: outer, inner: c.Inner, local: c.Local || c.Anon,
		final: has(c.Mods, "final") || c.Kind == "RECORD", abstract: has(c.Mods, "abstract"), overloads: map[string][]string{}, fields: map[string]bool{}}
	v := visibility(c.Mods)
	info.outside = (v == model.VisibilityPublic || v == model.VisibilityInternal) && !info.local
	if r := d.ref(c.Self); r != nil {
		info.pkg = r.Pkg
	}
	info.super = d.unitClass(c.Super)
	for _, i := range c.Ifaces {
		if b := d.unitClass(i); b != "" {
			info.ifaces = append(info.ifaces, b)
		}
	}
	info.superMissing = len(c.Missing) > 0
	for _, w := range c.Missing {
		if q, ok := d.importedAs(w, false); ok {
			u.implements[q] = true
		}
	}
	u.classes[c.Bin] = info
	info.generated = d.generates(c.Anns)
	info.anns, info.libraryBases = annsOf(d, c.Anns), u.libraryBasesOf(d, c)
	info.holds = u.holdsOf(d, c)
	for _, m := range c.Members {
		if m.M == "field" && d.generates(m.Anns) {
			info.generated = true
		}
		switch m.M {
		case "class":
			u.index(d, m.Class, c.Bin)
		case "method":
			if r := d.ref(m.Self); r != nil {
				info.overloads[m.Name] = append(info.overloads[m.Name], r.Sig)
				info.methods = append(info.methods, &annotated{d: d, m: m, owner: c.Bin, slots: slotsOf(r)})
			}
		case "field":
			if !has(m.Mods, "static") { // a static field is a global of its own name (field)
				info.fields[m.Name] = true
				if c.Kind == "RECORD" {
					info.components = append(info.components, m.Name)
				}
			}
		}
		for _, n := range []*Node{m.Body, m.Init, m.Default} {
			walkNodes(n, func(x *Node) {
				if x.Class != nil {
					u.index(d, x.Class, c.Bin)
				}
			})
		}
	}
	for _, comp := range info.components {
		if !slices.Contains(info.overloads[comp], "()") {
			info.overloads[comp] = append(info.overloads[comp], "()")
			if info.implicit == nil {
				info.implicit = map[string]bool{}
			}
			info.implicit[comp] = true
		}
	}
}

// unitClass is the binary name of the class type row i names when the class is the unit's ("" otherwise).
func (d *doc) unitClass(i int) string {
	t := d.typ(i)
	if t == nil || t.C == 0 {
		return ""
	}
	if r := d.ref(t.C); r != nil && r.Origin == "source" {
		return r.Bin
	}
	return ""
}

// walkNodes calls fn on n and every node below it, a nested class's own members not entered.
func walkNodes(n *Node, fn func(*Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, k := range []*Node{n.X, n.Y, n.Cond, n.Then, n.Else, n.Body, n.Lock, n.Finally, n.Detail, n.Guard, n.Rule,
		n.Pat, n.LHS, n.RHS, n.Recv, n.Outer, n.Index} {
		walkNodes(k, fn)
	}
	for _, list := range [][]*Node{n.Stmts, n.Init, n.Step, n.Cases, n.Resources, n.Labels, n.Nested, n.Args, n.Dims, n.Elems} {
		for _, k := range list {
			walkNodes(k, fn)
		}
	}
	for _, v := range append([]*Var{n.Var}, n.Params...) {
		if v != nil {
			walkNodes(v.Init, fn)
		}
	}
	for _, c := range n.Catches {
		walkNodes(c.Body, fn)
	}
}

func has(mods []string, m string) bool {
	for _, x := range mods {
		if x == m {
			return true
		}
	}
	return false
}

// visibility is the model visibility of Java modifiers: protected is its class's and the derived classes' (and its
// package's), no modifier the package's.
func visibility(mods []string) model.Visibility {
	switch {
	case has(mods, "public"):
		return model.VisibilityPublic
	case has(mods, "protected"):
		return model.VisibilityInternal
	case has(mods, "private"):
		return model.VisibilityPrivate
	}
	return model.VisibilityPackage
}

// fileTr translates one file.
type fileTr struct {
	u    *unit
	d    *doc
	f    *ctree.File
	err  error
	init map[string]*classInit // per class, its static initialisation (staticInits)
	vars map[int]*Var          // the file's variables by the number the emitter gives each
	// copies are, per local or anonymous class, the variables of its enclosing callables it holds a copy of
	// (localCopies)
	copies map[string][]int
	// types are the classes declared so far: an anonymous class in an instance field's initialiser is translated
	// with each constructor that runs the initialiser, and declared once
	types map[string]*ctree.Type
}

// classInit is a class's static initialisers and static field initialisers, in source order.
type classInit struct {
	site  ctree.Site
	stmts []*ctree.Stmt
}

func (ft *fileTr) fail(format string, args ...any) {
	if ft.err == nil {
		ft.err = fmt.Errorf(format, args...)
	}
}

// translateFile is file d's checked tree. A file javac's parser rejected fails as rejected (its tree carries no
// declarations); any other error javac reported is recorded at the node it names.
func translateFile(u *unit, d *doc) *ctree.File {
	ft := &fileTr{u: u, d: d, f: &ctree.File{Path: d.Path, ImportsStated: true, SignaturesStated: true, ReferenceObjects: true}, init: map[string]*classInit{},
		vars: map[int]*Var{}, copies: map[string][]int{}, types: map[string]*ctree.Type{}}
	ft.imports()
	for _, c := range d.File.Classes {
		ft.class(c, nil)
	}
	for _, c := range d.File.Classes {
		ft.staticInits(c)
	}
	if ft.err != nil {
		return &ctree.File{Path: d.Path, Err: fmt.Errorf("%s: %w", d.Path, ft.err)}
	}
	return ft.f
}

// imports are the file's import declarations: a class (or a static member) by its package and name, an on-demand
// import by its package or class.
func (ft *fileTr) imports() {
	for _, im := range ft.d.File.Imports {
		site := ctree.Site{Start: im.S, End: im.E}
		name := im.Name
		if strings.HasSuffix(name, ".*") {
			ft.f.Imports = append(ft.f.Imports, ctree.Import{Site: site, Kind: model.ImportDot, Path: ft.importPkg(im, strings.TrimSuffix(name, ".*"))})
			continue
		}
		dot := strings.LastIndexByte(name, '.')
		if dot < 0 {
			continue // javac rejects an import of a simple name: the file is rejected
		}
		kind := model.SymType
		if im.Static {
			kind = model.SymUnknown // a static import names a field or a method (or a member class)
		}
		ft.f.Imports = append(ft.f.Imports, ctree.Import{Site: site, Kind: model.ImportMember, Name: name[dot+1:],
			Member: ctree.ImportMember{Kind: kind, Pkg: ft.importPkg(im, name[:dot]), Name: name[dot+1:]}})
	}
}

// importPkg is the package an import names q under: the unit's own packages as javac names them, a library's with
// the library prefix. An import javac did not resolve is a library's (the checkout does not hold it).
func (ft *fileTr) importPkg(im Import, q string) string {
	if r := ft.d.ref(im.Ref); r != nil && r.Origin == "source" {
		return q
	}
	return libPkg(q)
}

// class declares class c (enclosing its enclosing method's translator when it is a local or anonymous class) and
// every class it declares.
func (ft *fileTr) class(c *Class, encl *fnTr) {
	if ft.types[c.Bin] != nil {
		return
	}
	info := ft.u.classes[c.Bin]
	if info == nil {
		ft.fail("class %s at %d is not indexed", c.Name, c.S)
		return
	}
	t := &ctree.Type{Name: c.Bin, Site: ctree.Site{Start: c.S, End: c.E}, Nominal: true, NominalMembers: true,
		Final: info.final || c.Anon || ft.enumWithoutBodies(c), Visibility: visibility(c.Mods)}
	// a protected member class is extended by the subclasses of its enclosing class in any package, as a protected
	// method is overridden there
	t.Outside = (t.Visibility == model.VisibilityPublic || t.Visibility == model.VisibilityInternal) && !info.local
	t.Abstract = has(c.Mods, "abstract") // javac's flag: an abstract class, or an enum declaring an abstract method
	ft.types[c.Bin] = t
	switch c.Kind {
	case "INTERFACE", "ANNOTATION_TYPE":
		t.Kind = model.TypeDeclInterface
	case "ENUM":
		t.Kind = model.TypeDeclEnum
	}
	if b := ft.base(c.Super); b != nil && (b.Pkg != libPkg("java.lang") || b.Name != "Object" && b.Name != "Record" && b.Name != "Enum") {
		t.Bases = append(t.Bases, *b)
	}
	for _, i := range c.Ifaces {
		if b := ft.base(i); b != nil {
			t.Bases = append(t.Bases, *b)
		}
	}
	t.Decorators = ft.decorators(c.Anns)
	if info.inner && info.outer != "" {
		// an inner class's object holds its enclosing instance, which javac stores in a field of this name
		t.Fields = append(t.Fields, &ctree.Field{Name: outerField, Type: ctree.PointerTo(ctree.Named(info.outer)), Site: t.Site,
			Visibility: model.VisibilityPrivate})
	}
	if info.local {
		// a local or anonymous class's object holds a copy of each variable of the enclosing callables it reads
		// (not one an enclosing class holds, which it reads through its enclosing instance)
		var copies []int
		for _, l := range localCopies(c) {
			v := encl.varOf(l)
			if v == nil {
				if !ft.outerCopy(info, l) {
					ft.fail("class %s reads variable %d, which no enclosing callable declares", c.Bin, l)
				}
				continue
			}
			copies = append(copies, l)
			t.Fields = append(t.Fields, &ctree.Field{Name: capturedField(v.Name), Type: ft.typeRef(v.T), Site: t.Site,
				Visibility: model.VisibilityPrivate})
		}
		ft.copies[c.Bin] = copies
	}
	ft.f.Types = append(ft.f.Types, t)
	if stmts := ft.registers(c); len(stmts) > 0 {
		at := ctree.Site{Start: c.S, End: c.E}
		t.Methods = append(t.Methods, &ctree.Func{Name: annotationsName, Owner: c.Bin, Kind: model.CallableMethod, Synthetic: true,
			Role: model.RoleSynthetic, Site: at, Result: ctree.Void(), Visibility: model.VisibilityPrivate,
			Body: &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: rowAnnotations, List: stmts}})
	}
	var ordinal int64
	for _, m := range c.Members {
		switch m.M {
		case "class":
			ft.class(m.Class, encl)
		case "field":
			ft.field(t, c, m)
			if info.implicit[m.Name] && !has(m.Mods, "static") {
				ft.accessor(t, c, m)
			}
		case "constant":
			t.Variants = append(t.Variants, ctree.Variant{Name: m.Name, Value: ordinal, Site: ctree.Site{Start: m.S, End: m.E}})
			ordinal++
			ft.field(t, c, m)
		case "method":
			ft.method(t, c, m, encl)
		case "static-init":
			ci := ft.classInit(c)
			fn := ft.initScope(c)
			fn.blockInto(m.Body, &ci.stmts)
		case "init":
			// an instance initialiser runs in the constructors (method: initialisers)
		case "other":
			ft.fail("class member of kind %s at %d", m.Kind, m.S)
		default:
			ft.fail("class member %q at %d", m.M, m.S)
		}
	}
}

// enumWithoutBodies reports an enum none of whose constants has a body: no class derives from it.
func (ft *fileTr) enumWithoutBodies(c *Class) bool {
	if c.Kind != "ENUM" {
		return false
	}
	for _, m := range c.Members {
		if m.M == "constant" && m.Init != nil && m.Init.Class != nil {
			return false
		}
	}
	return true
}

// base is the base type row i names: a class of the unit by its binary name, a library class by its package.
func (ft *fileTr) base(i int) *ctree.Base {
	t := ft.d.typ(i)
	if t == nil || t.C == 0 {
		return nil
	}
	r := ft.d.ref(t.C)
	if r.Origin == "source" {
		return &ctree.Base{Name: r.Bin}
	}
	return &ctree.Base{Name: libOwner(r), Pkg: libPkg(r.Pkg)}
}

// libOwner is a library class's name within its package (Map$Entry).
func libOwner(r *Ref) string { return strings.TrimPrefix(r.Bin, r.Pkg+".") }

// fieldOutside reports that code outside the repository can name a field of class t that has visibility v: it is public or
// protected, and so is t or a class deriving from t, through which it is named where t itself isn't.
func (u *unit) fieldOutside(t *ctree.Type, v model.Visibility) bool {
	if v != model.VisibilityPublic && v != model.VisibilityInternal {
		return false
	}
	if u.named == nil {
		u.named = map[string]bool{}
		for bin, info := range u.classes {
			if !info.outside {
				continue
			}
			for c := bin; c != "" && !u.named[c]; {
				u.named[c] = true
				up := u.classes[c]
				if up == nil {
					break
				}
				c = up.super
			}
		}
	}
	return u.named[t.Name]
}

// field declares an instance field on t, or a static field as a global with its initialiser in the class's static
// initialisation.
func (ft *fileTr) field(t *ctree.Type, c *Class, m *Member) {
	site := ctree.Site{Start: m.S, End: m.E}
	ty := ft.typeRef(m.T)
	if !has(m.Mods, "static") {
		t.Fields = append(t.Fields, &ctree.Field{Name: m.Name, Type: ty, Site: site, Visibility: visibility(m.Mods), ReadOnly: has(m.Mods, "final"),
			Outside: ft.u.fieldOutside(t, visibility(m.Mods))})
		return
	}
	g := &ctree.Global{Name: c.Bin + "." + m.Name, Type: ty, Site: site, Visibility: visibility(m.Mods), ReadOnly: has(m.Mods, "final")}
	g.Exported = g.Visibility != model.VisibilityPrivate
	g.Outside = g.Visibility == model.VisibilityPublic
	if len(m.CV) > 0 {
		g.Value = ft.constant(m.CV, m.T, site)
	}
	ft.f.Globals = append(ft.f.Globals, g)
	if m.Init != nil && len(m.CV) == 0 { // a constant variable is its value: javac folds every read of it
		ci := ft.classInit(c)
		fn := ft.initScope(c)
		ci.stmts = append(ci.stmts, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: ft.row("VARIABLE"),
			X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Type: ty, Row: ft.row("VARIABLE"),
				Target: &ctree.Expr{Kind: ctree.ExprGlobal, Site: site, Type: ty, Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: g.Name}},
				Y:      fn.coerce(fn.expr(m.Init), m.Init.T, m.T)}})
	}
}

// classInit is class c's static initialisation, made on first use.
func (ft *fileTr) classInit(c *Class) *classInit {
	ci := ft.init[c.Bin]
	if ci == nil {
		ci = &classInit{site: ctree.Site{Start: c.S, End: c.E}}
		ft.init[c.Bin] = ci
	}
	return ci
}

// initScope is the translator of class c's static initialisation: a static context (no receiver).
func (ft *fileTr) initScope(c *Class) *fnTr {
	return newFnTr(ft, c.Bin, nil, nil)
}

// staticInits declares each class's static initialisation as its Init callable: the static initialisers and static
// field initialisers in source order, which the JVM runs once, when the class is first used.
func (ft *fileTr) staticInits(c *Class) {
	if ci := ft.init[c.Bin]; ci != nil && len(ci.stmts) > 0 {
		ft.f.Funcs = append(ft.f.Funcs, &ctree.Func{Name: c.Bin + ".<clinit>", Kind: model.CallableInitFunc, Role: model.RoleInit,
			Site: ci.site, Result: ctree.Void(), Visibility: model.VisibilityPrivate,
			Body: &ctree.Stmt{Kind: ctree.StmtBlock, Site: ci.site, Row: rowInitBlock, List: ci.stmts}})
		delete(ft.init, c.Bin)
	}
	for _, m := range c.Members {
		if m.M == "class" {
			ft.staticInits(m.Class)
		}
	}
}

// row is kind k's row of the construct table.
func (ft *fileTr) row(k string) uint16 { return tableRow(k) }

// method declares method or constructor m of class c on t.
func (ft *fileTr) method(t *ctree.Type, c *Class, m *Member, encl *fnTr) {
	r := ft.d.ref(m.Self)
	if r == nil {
		ft.fail("method %s at %d has no declaration", m.Name, m.S)
		return
	}
	static := has(m.Mods, "static")
	f := &ctree.Func{Name: m.Name, Owner: c.Bin, Kind: model.CallableMethod, Instance: !static, Doc: m.Doc,
		Result: ft.typeRef(m.Result), Site: ctree.Site{Start: m.S, End: m.E}, Visibility: visibility(m.Mods)}
	if c.Kind == "INTERFACE" && !has(m.Mods, "public") && !has(m.Mods, "private") {
		f.Visibility = model.VisibilityPublic // an interface's members are public
	}
	f.Exported = f.Visibility != model.VisibilityPrivate
	f.Outside = f.Visibility == model.VisibilityPublic || f.Visibility == model.VisibilityInternal
	switch {
	case m.Ctor:
		f.Kind, f.Instance, f.Result = model.CallableConstructor, true, ctree.Void()
	case m.Body == nil && (c.Kind == "INTERFACE" || c.Kind == "ANNOTATION_TYPE" || has(m.Mods, "abstract")):
		f.Abstract = true
		if c.Kind == "INTERFACE" || c.Kind == "ANNOTATION_TYPE" {
			f.Kind = model.CallableInterfaceMethod
		}
	}
	f.Virtual = !static && !m.Ctor && !has(m.Mods, "private") && !has(m.Mods, "final") && !t.Final
	if !m.Ctor {
		f.Match = r.Match
	}
	f.Overload, f.Ord = ft.u.ordinal(c.Bin, m.Name, r.Sig)
	if f.Overload != "" {
		f.Sig = r.Sig
	}
	f.Decorators = ft.decorators(m.Anns)
	f.Role = ft.role(m, static)
	fn := newFnTr(ft, c.Bin, f, encl)
	for _, p := range m.Params {
		f.Params = append(f.Params, &ctree.Param{Name: p.Name, Local: fn.declare(p), Type: ft.typeRef(p.T), Site: ctree.Site{Start: p.S, End: p.E}})
	}
	fn.result = m.Result
	if b := ft.queryBody(c, m, f, fn); b != nil {
		f.Body, f.Abstract, f.Kind = b, false, model.CallableMethod
	}
	if m.Body != nil {
		if m.Ctor {
			f.Body = fn.constructorBody(c, m)
		} else {
			f.Body = fn.stmt(m.Body)
		}
		if has(m.Mods, "synchronized") {
			// the body holds the monitor of the receiver, or of the class's Class object for a static method
			at := f.Body.Site
			lock := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowClassLiteral, Reason: model.ReasonUnsupportedConstruct,
				Type: ctree.PointerTo(ctree.LibraryNamed(libPkg("java.lang"), "Class"))}
			if !static {
				lock = fn.this(at)
			}
			f.Body = fn.monitor(at, nil, lock, f.Body)
		}
	}
	t.Methods = append(t.Methods, f)
}

// accessor declares the accessor of record c's component m that the record does not declare: public, returning
// the component's field (JLS 8.10.3).
func (ft *fileTr) accessor(t *ctree.Type, c *Class, m *Member) {
	site := ctree.Site{Start: m.S, End: m.E}
	f := &ctree.Func{Name: m.Name, Owner: c.Bin, Kind: model.CallableMethod, Instance: true, Result: ft.typeRef(m.T),
		Site: site, Visibility: model.VisibilityPublic, Exported: true, Match: m.Name + "()"}
	f.Outside = t.Outside
	f.Overload, f.Ord = ft.u.ordinal(c.Bin, m.Name, "()")
	if f.Overload != "" {
		f.Sig = "()"
	}
	fn := newFnTr(ft, c.Bin, f, nil)
	read := &ctree.Expr{Kind: ctree.ExprField, Site: site, Row: rowImplicitMember, Type: f.Result, X: fn.this(site),
		Sym: ctree.Sym{Kind: ctree.SymField, Owner: c.Bin, Name: m.Name}}
	f.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: rowImplicitMember,
		List: []*ctree.Stmt{{Kind: ctree.StmtReturn, Site: site, Row: rowImplicitMember, X: read}}}
	t.Methods = append(t.Methods, f)
}

// literalTypes are the types of the literals by tree kind (JLS 3.10).
var literalTypes = map[string]*ctree.TypeRef{"STRING_LITERAL": ctree.Basic(model.BasicString, 0),
	"INT_LITERAL": primitives["int"], "LONG_LITERAL": primitives["long"], "FLOAT_LITERAL": primitives["float"],
	"DOUBLE_LITERAL": primitives["double"], "CHAR_LITERAL": primitives["char"], "BOOLEAN_LITERAL": primitives["boolean"]}

// literal is a literal with no constant value: one javac did not attribute (an argument of a call within a
// constructor call it could not resolve: lang-java.md §9, Unattributed arguments), so the emitter states neither
// its type nor its constant. Its type is its kind's (JLS 3.10), and its value the one the emitter writes as javac's
// tree holds it (v): a char or boolean as an int, a floating-point number as its text.
func (ft *fileTr) literal(n *Node, site ctree.Site) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: literalTypes[n.K]}
	raw := string(n.V)
	var err error
	switch n.K {
	case "STRING_LITERAL":
		e.Lit = model.LitString
		err = jsonString(raw, &e.Text)
	case "FLOAT_LITERAL", "DOUBLE_LITERAL":
		e.Lit = model.LitFloat
		err = jsonString(raw, &e.Text)
	default: // INT_LITERAL, LONG_LITERAL, CHAR_LITERAL, BOOLEAN_LITERAL
		var v int64
		if v, err = strconv.ParseInt(raw, 10, 64); err != nil {
			break
		}
		e.Lit, e.Text, e.Bits = model.LitInt, raw, uint64(v)
		switch n.K {
		case "CHAR_LITERAL":
			e.Lit, e.Text = model.LitRune, string(rune(v))
		case "BOOLEAN_LITERAL":
			e.Lit, e.Text = model.LitBool, map[bool]string{true: "true", false: "false"}[v != 0]
		}
	}
	if err != nil {
		ft.fail("literal %s %s at %d: %v", n.K, raw, n.S, err)
	}
	return e
}

// constant is a constant value as a literal of the type row t names.
func (ft *fileTr) constant(v json.RawMessage, t int, site ctree.Site) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprLit, Site: site, Type: ft.typeRef(t)}
	raw := string(v)
	ty := ft.d.typ(t)
	switch {
	case raw == "null":
		e.Lit = model.LitNil
	case raw == "true" || raw == "false":
		e.Lit, e.Text = model.LitBool, raw
		if raw == "true" {
			e.Bits = 1
		}
	case strings.HasPrefix(raw, `"`):
		s, err := strconv.Unquote(raw)
		if err != nil {
			var js string
			if jerr := jsonString(raw, &js); jerr != nil {
				ft.fail("constant %s at %d: %v", raw, site.Start, jerr)
			}
			s = js
		}
		switch {
		case ty != nil && ty.P == "char":
			e.Lit, e.Text = model.LitRune, s
			if rs := []rune(s); len(rs) == 1 {
				e.Bits = uint64(rs[0])
			}
		case ty != nil && (ty.P == "float" || ty.P == "double"):
			e.Lit, e.Text = model.LitFloat, s
		default:
			e.Lit, e.Text = model.LitString, s
		}
	default:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			ft.fail("constant %s at %d: %v", raw, site.Start, err)
		}
		e.Lit, e.Text, e.Bits = model.LitInt, raw, uint64(n)
		if ty != nil && ty.P == "boolean" { // javac holds a boolean constant as an int
			e.Lit, e.Text = model.LitBool, map[bool]string{true: "true", false: "false"}[n != 0]
		}
	}
	return e
}
