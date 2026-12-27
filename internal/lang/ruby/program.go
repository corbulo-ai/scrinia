package ruby

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The program: every file's classes, modules, methods and constants, read before any body is translated, since a
// class is open in every file of the program.

// ns is a class or module of the repository (one however many files open it), or the singleton class of one.
type ns struct {
	qn     string // Ruby's name: A::B, or #<Class:A::B> for a singleton class
	module bool
	of     *ns // a singleton class: the class or module it is the singleton of
	meta   *ns // a class or module: its singleton class
	file   string
	site   ctree.Site
	// super is the superclass the first definition naming one writes (nil: none written), with its lexical scope
	super *cref
	// includes and prepends are the modules include and prepend name, in the order the program runs them (path
	// order, then source order); a singleton class's includes are its class's extends
	includes, prepends []*cref
	methods            map[string][]*method
	// loose are the names a def defines on it from code whose definee the source does not fix (a block another
	// method may run with another self): a lookup of one is open
	loose   map[string]bool
	missing bool // it defines method_missing: a lookup missing on it is open
	// computed: code defines methods on it by names the source does not write (define_method or attr_reader of a
	// computed name, a definer called in a block of its body): it may define any name, so a lookup reaching it is open
	computed bool
	ivars    map[string]bool // the instance variables its methods name
	cvars    map[string]bool // the class variables its body and methods name
	ancs     []anc           // its ancestors, once computed
	state    uint8           // ancestors: 0 not computed, 1 computing, 2 done
}

// anc is an ancestor of a class: a namespace of the repository, or a library class or module by its name.
type anc struct {
	ns  *ns
	lib string
}

// cref is a constant reference with the lexical scope it is written in.
type cref struct {
	n   *Node
	lex *lexScope
}

// lexScope is a lexical scope of constants: the class or module bodies a node is written in, innermost first.
type lexScope struct {
	ns *ns
	up *lexScope
}

// mKind is how a method is defined.
type mKind uint8

const (
	mDef        mKind = iota + 1 // def
	mReader                      // attr_reader (and the reader of attr_accessor, a Struct's or Data's member)
	mWriter                      // attr_writer
	mDefine                      // define_method with a block
	mAlias                       // alias and alias_method
	mStructInit                  // a Struct's or Data's initialize
)

// method is one definition of a method (or, owner nil, of a top-level def: a private method of Object, which the
// translation declares as a function of the program).
type method struct {
	name  string
	owner *ns
	ord   uint32
	kind  mKind
	node  *Node // the DefNode; define_method's CallNode; alias's node
	lex   *lexScope
	file  *pfile
	vis   model.Visibility
	ivar  string   // mReader, mWriter: the instance variable
	of    string   // mAlias: the old name
	at    *method  // mAlias: the method the old name named where the alias was written (nil: none of the class's own)
	mems  []string // mStructInit: the members
	kw    bool     // mStructInit: keyword_init
	loose bool
	site  ctree.Site
	fn    *ctree.Func
}

// constant is a constant of the repository that is no class or module: its qualified name and where it is first
// written.
type constant struct {
	qn   string
	file string
	site ctree.Site
	val  *Node
	lex  *lexScope
	typ  *ctree.TypeRef
	many bool // written more than once
}

// pfile is one file of the program.
type pfile struct {
	path    string
	d       *doc
	types   []*ns     // the namespaces first defined in it
	methods []*method // the methods it defines, in source order
}

// unit is the program: its files, namespaces, constants, globals and top-level defs.
type unit struct {
	l      *Language
	files  []*pfile
	nss    map[string]*ns
	order  []*ns // in the order they are first defined
	consts map[string]*constant
	top    map[string][]*method // top-level defs (private methods of Object), by name
	// globals are the $ variables the program names, by the file first naming one
	globals map[string]string
	failed  bool // a file the emitter failed on: a constant no read file defines may be one of its
	// opDefined are the operator method names some class of the program defines: an operator on a receiver of no
	// fixed class may run one
	opDefined map[string]bool
	ivarRep   map[ivarKey]ivarKey
	// ivarWrites are the instance variables' assignments, typed after the program is declared (typeVariables)
	ivarWrites []ivarWrite
	ivarTypes  map[ivarKey]*ctree.TypeRef
	below      map[*ns]*defined // what the program's classes below each namespace define (definedBelow)
}

// defined are method names some namespaces define: any, every name (one of them defines names not written).
type defined struct {
	names map[string]bool
	any   bool
}

// overriddenBelow reports whether a namespace of the program with c among its ancestors (c itself not counted)
// defines name, or may define any name: a call on a receiver of class c may run that namespace's method.
func (u *unit) overriddenBelow(c *ns, name string) bool {
	b := u.definedBelow(c)
	return b != nil && (b.any || b.names[name])
}

// definedBelow is what the namespaces of the program with c among their ancestors define (nil: none has it).
func (u *unit) definedBelow(c *ns) *defined {
	if u.below == nil {
		u.below = map[*ns]*defined{}
		for _, d := range u.order {
			for _, s := range []*ns{d, d.meta} {
				for _, a := range u.ancestors(s) {
					if a.ns == nil || a.ns == s {
						continue
					}
					b := u.below[a.ns]
					if b == nil {
						b = &defined{names: map[string]bool{}}
						u.below[a.ns] = b
					}
					b.any = b.any || s.computed
					for m := range s.methods {
						b.names[m] = true
					}
					for m := range s.loose {
						b.names[m] = true
					}
				}
			}
		}
	}
	return u.below[c]
}

// ivarWrite is an assignment of an instance variable of c: its value (nil: a form giving no fixed value, an
// operator assignment, a multiple assignment's target) and the lexical scope it is written in.
type ivarWrite struct {
	k   ivarKey
	val *Node
	lex *lexScope
}

// ivarKey is an instance or class variable of a namespace.
type ivarKey struct {
	ns   *ns
	name string
}

// readProgram decodes the unit's documents and translates the program. A file whose document cannot be read fails
// alone: its tree carries the error and the program is read without it.
func (l *Language) readProgram(outs []front.Output, failed []string) ([]*ctree.File, error) {
	u := &unit{l: l, nss: map[string]*ns{}, consts: map[string]*constant{}, top: map[string][]*method{}, globals: map[string]string{},
		failed: len(failed) > 0, opDefined: map[string]bool{}, ivarRep: map[ivarKey]ivarKey{}}
	var bad []*ctree.File
	for _, o := range outs {
		d, err := decode(o.Bytes)
		if err == nil && d.tree == nil {
			err = fmt.Errorf("a document with no tree")
		}
		if err != nil {
			bad = append(bad, &ctree.File{Path: o.Path, Err: fmt.Errorf("reading the emitter's document: %w", err)})
			u.failed = true
			continue
		}
		u.files = append(u.files, &pfile{path: o.Path, d: d})
	}
	sort.Slice(u.files, func(i, j int) bool { return u.files[i].path < u.files[j].path })
	for {
		trees := u.build()
		var keep []*pfile
		for _, f := range u.files {
			if f.d.err != nil {
				bad = append(bad, &ctree.File{Path: f.path, Err: f.d.err})
				u.failed = true
				continue
			}
			keep = append(keep, f)
		}
		if len(keep) == len(u.files) {
			return append(trees, bad...), nil
		}
		// a file holding a node the reader cannot read fails alone; the program is read again without it, so nothing
		// of the others rests on what was read of it
		u = &unit{l: l, files: keep, nss: map[string]*ns{}, consts: map[string]*constant{}, top: map[string][]*method{},
			globals: map[string]string{}, failed: true, opDefined: map[string]bool{}, ivarRep: map[ivarKey]ivarKey{}}
		for _, f := range keep {
			f.types, f.methods = nil, nil
		}
	}
}

// build declares the program and translates every file.
func (u *unit) build() []*ctree.File {
	// the namespaces' names first: a compact definition (class A::B) names A by Ruby's lookup, which a later file
	// may be the one to define
	known := map[string]bool{}
	for _, f := range u.files {
		(&decls{u: u, f: f, known: known, dry: true}).program()
	}
	for _, f := range u.files {
		(&decls{u: u, f: f, known: known}).program()
	}
	for _, c := range u.order {
		u.ancestors(c)
		u.ancestors(c.meta)
	}
	u.unifyVariables()
	u.typeVariables()
	var out []*ctree.File
	for _, f := range u.files {
		out = append(out, u.translate(f))
	}
	return out
}

// namespace is the class or module qn, made on its first definition (at site of file f).
func (u *unit) namespace(qn string, module bool, f *pfile, at ctree.Site) *ns {
	if c := u.nss[qn]; c != nil {
		return c
	}
	c := &ns{qn: qn, module: module, file: f.path, site: at, methods: map[string][]*method{}, loose: map[string]bool{},
		ivars: map[string]bool{}, cvars: map[string]bool{}}
	c.meta = &ns{qn: "#<Class:" + qn + ">", of: c, file: f.path, site: at, methods: map[string][]*method{}, loose: map[string]bool{},
		ivars: map[string]bool{}, cvars: map[string]bool{}}
	u.nss[qn] = c
	u.order = append(u.order, c)
	f.types = append(f.types, c)
	return c
}

// lexName is qualified name n as defined in lexical scope lex.
func lexName(lex *lexScope, n string) string {
	if lex == nil {
		return n
	}
	return lex.ns.qn + "::" + n
}

// constTarget is what a constant reference names: a namespace of the repository, a constant of it, a library
// constant by its path, or nothing the source fixes (open).
type constTarget struct {
	ns   *ns
	c    *constant
	lib  string
	open bool
}

// resolve is the constant n written in lexical scope lex names, by Ruby's lookup: the lexical scopes, innermost
// first, then the innermost's ancestors, then the top level; a name no file of the program defines is the core's
// or a library's (by the path as written: Ruby gives it that name), unless a file the emitter failed on could
// define it.
func (u *unit) resolve(lex *lexScope, n *Node) constTarget {
	switch n.T {
	case "ConstantReadNode":
		name := n.Str("name")
		for s := lex; s != nil; s = s.up {
			if t, ok := u.named(s.ns.qn + "::" + name); ok {
				return t
			}
		}
		if lex != nil {
			for _, a := range u.ancestors(lex.ns) {
				if a.ns != nil {
					if t, ok := u.named(a.ns.qn + "::" + name); ok {
						return t
					}
				}
			}
		}
		if t, ok := u.named(name); ok {
			return t
		}
		if full, ok := u.l.core.consts[name]; ok {
			return constTarget{lib: full}
		}
		if u.failed {
			return constTarget{open: true}
		}
		return constTarget{lib: name}
	case "ConstantPathNode":
		p := n.N("parent")
		name := n.Str("name")
		if p == nil { // ::A
			if t, ok := u.named(name); ok {
				return t
			}
			if full, ok := u.l.core.consts[name]; ok {
				return constTarget{lib: full}
			}
			return constTarget{lib: name, open: u.failed}
		}
		if p.T != "ConstantReadNode" && p.T != "ConstantPathNode" {
			return constTarget{open: true} // a constant of a computed value (obj.class::X)
		}
		pt := u.resolve(lex, p)
		switch {
		case pt.open:
			return pt
		case pt.lib != "":
			return constTarget{lib: pt.lib + "::" + name}
		case pt.ns != nil:
			if t, ok := u.named(pt.ns.qn + "::" + name); ok {
				return t
			}
			for _, a := range u.ancestors(pt.ns) {
				if a.ns != nil {
					if t, ok := u.named(a.ns.qn + "::" + name); ok {
						return t
					}
				}
			}
		}
		return constTarget{open: true} // below a namespace of the program, which no file defines
	}
	n.doc.fail("%s at %d is no constant reference", n.T, n.S)
	return constTarget{open: true}
}

// named is the namespace or constant of qualified name qn.
func (u *unit) named(qn string) (constTarget, bool) {
	if c := u.nss[qn]; c != nil {
		return constTarget{ns: c}, true
	}
	if c := u.consts[qn]; c != nil {
		return constTarget{c: c}, true
	}
	return constTarget{}, false
}

// superOf is the superclass of class c: a namespace of the program, a library class, or Object (a class naming
// none); a module has none.
func (u *unit) superOf(c *ns) (anc, bool) {
	if c.module {
		return anc{}, false
	}
	if c.super == nil {
		return anc{lib: "Object"}, true
	}
	if c.super.n.T == "CallNode" { // Struct.new(...), Data.define(...), Class.new(...): the library class
		return anc{lib: u.structBase(c.super)}, true
	}
	t := u.resolve(c.super.lex, c.super.n)
	switch {
	case t.ns != nil && !t.ns.module && t.ns != c:
		return anc{ns: t.ns}, true
	case t.lib != "":
		return anc{lib: t.lib}, true
	}
	return anc{}, true // a superclass the source does not fix (open)
}

// structBase is the library class a Struct.new, Data.define or Class.new superclass expression makes a subclass of.
func (u *unit) structBase(r *cref) string {
	if recv := r.n.N("receiver"); recv != nil && recv.T == "ConstantReadNode" {
		return recv.Str("name")
	}
	return "Object"
}

// ancestors is the method lookup order of c (Module#ancestors): its prepended modules (last first, each with its
// own), c, its included modules (last first), then its superclass's; a module already among them is not repeated.
// A singleton class's are its own, its class's extended modules, then its superclass's singleton class's. An
// ancestor the source does not fix is a library entry "" (open).
func (u *unit) ancestors(c *ns) []anc {
	if c.state == 2 {
		return c.ancs
	}
	if c.state == 1 {
		return nil // a cycle (a module including itself through others): Ruby raises; nothing more is read
	}
	c.state = 1
	var out []anc
	seen := map[*ns]bool{}
	above := map[*ns]bool{} // while the includes are added: the superclass's ancestors
	add := func(a anc) {
		if a.ns != nil {
			if seen[a.ns] || above[a.ns] {
				return
			}
			seen[a.ns] = true
		}
		out = append(out, a)
	}
	mods := func(rs []*cref) {
		for i := len(rs) - 1; i >= 0; i-- {
			if rs[i].n == nil { // a module of a computed value
				add(anc{})
				continue
			}
			t := u.resolve(rs[i].lex, rs[i].n)
			switch {
			case t.ns != nil && t.ns.module:
				for _, a := range u.ancestors(t.ns) {
					add(a)
				}
			case t.lib != "":
				add(anc{lib: t.lib})
			default:
				add(anc{}) // open
			}
		}
	}
	host := c
	if c.of != nil {
		host = c.of
	}
	// the superclass's ancestors, first: a module among them is not included again here (Ruby's include and
	// extend skip a module the ancestors already have), so it keeps its place below the superclass
	var sup []anc
	switch {
	case c.of != nil && host.module:
		sup = []anc{{lib: "Module"}}
	case c.of != nil:
		if s, ok := u.superOf(host); ok {
			switch {
			case s.ns != nil:
				sup = u.ancestors(s.ns.meta)
			case s.lib != "":
				sup = []anc{{lib: "#<Class:" + s.lib + ">"}}
			default:
				sup = []anc{{}}
			}
		}
	default:
		if s, ok := u.superOf(c); ok {
			if s.ns != nil {
				sup = u.ancestors(s.ns)
			} else {
				sup = []anc{s}
			}
		}
	}
	if c.of == nil {
		mods(c.prepends)
	}
	add(anc{ns: c})
	for _, a := range sup {
		if a.ns != nil {
			above[a.ns] = true
		}
	}
	mods(c.includes) // of a singleton class: the extends of its class
	clear(above)
	for _, a := range sup {
		add(a)
	}
	c.ancs, c.state = out, 2
	return out
}

// found is what a method lookup gives: one method of the program, a library class's method by the class's name, or
// open (no method the source fixes).
type found struct {
	m   *method
	lib string
}

// lookup is method name on an instance of c (a singleton class: on the class object), along its ancestors from
// index from. A method of the program is exact when it is the name's one definition on its namespace; a library
// ancestor reached first answers by its name, except Object, whose methods the core list states (and whose private
// methods the top-level defs are, receiverless only).
func (u *unit) lookup(c *ns, name string, from int, receiverless bool) found {
	ancs := u.ancestors(c)
	missing := false
	for _, a := range ancs[min(from, len(ancs)):] {
		switch {
		case a.ns != nil:
			if a.ns.loose[name] || a.ns.computed {
				return found{}
			}
			switch ms := a.ns.methods[name]; len(ms) {
			case 0:
			case 1:
				return found{m: ms[0]}
			default:
				return found{} // defined twice: which runs is the load order's
			}
			missing = missing || a.ns.missing
		case a.lib == "":
			return found{}
		case a.lib == "Object" || a.lib == "#<Class:Object>":
			return u.objectMethod(name, receiverless, missing)
		case missing:
			return found{}
		default:
			return found{lib: a.lib}
		}
	}
	return found{}
}

// objectMethod is name on an object whose program ancestors define none: a top-level def (receiverless calls only),
// else a method of the core every object answers, by the module defining it.
func (u *unit) objectMethod(name string, receiverless, missing bool) found {
	if receiverless {
		if ms := u.top[name]; len(ms) == 1 && !ms[0].loose {
			return found{m: ms[0]}
		} else if len(ms) > 0 {
			return found{}
		}
	}
	if missing {
		return found{}
	}
	if owner, ok := u.l.core.object[name]; ok {
		return found{lib: owner}
	}
	return found{}
}

// libAncestors are the library ancestors of c by name.
func (u *unit) libAncestors(c *ns) map[string]bool {
	out := map[string]bool{}
	for _, a := range u.ancestors(c) {
		if a.ns == nil && a.lib != "" {
			out[a.lib] = true
		}
	}
	return out
}

// unifyVariables makes the instance variables of one name on a class and its program ancestors one field, owned by
// the ancestor-most of them that names it (an instance variable is the object's: a module's method writing @x
// writes the field a class including it reads), and so the class variables.
func (u *unit) unifyVariables() {
	var all []*ns
	for _, c := range u.order {
		all = append(all, c, c.meta)
	}
	for _, c := range all {
		for name := range c.ivars {
			u.unify(c, name, func(a *ns) bool { return a.ivars[name] })
		}
		if c.of == nil {
			for name := range c.cvars {
				u.unify(c, name, func(a *ns) bool { return a.cvars[name] })
			}
		}
	}
}

// unify points variable name of c at its ancestor-most owner among c's program ancestors that names it.
func (u *unit) unify(c *ns, name string, names func(*ns) bool) {
	k := ivarKey{c, name}
	if _, done := u.ivarRep[k]; done {
		return
	}
	rep := k
	for _, a := range u.ancestors(c) {
		if a.ns != nil && names(a.ns) {
			r := ivarKey{a.ns, name}
			if prev, ok := u.ivarRep[r]; ok {
				r = prev
			}
			rep = r
		}
	}
	u.ivarRep[k] = rep
	if _, ok := u.ivarRep[rep]; !ok {
		u.ivarRep[rep] = rep
	}
}

// varOwner is the namespace owning variable name as code of c names it.
func (u *unit) varOwner(c *ns, name string) *ns {
	if r, ok := u.ivarRep[ivarKey{c, name}]; ok {
		return r.ns
	}
	for _, a := range u.ancestors(c) {
		if a.ns != nil {
			if r, ok := u.ivarRep[ivarKey{a.ns, name}]; ok {
				return r.ns
			}
		}
	}
	return c
}

// typeVariables types each constant, instance variable and global assigned only values of one class: C.new, a
// literal.
func (u *unit) typeVariables() {
	for _, c := range u.consts {
		if !c.many && c.val != nil {
			c.typ = u.staticType(c.lex, c.val)
		}
	}
	u.ivarTypes = map[ivarKey]*ctree.TypeRef{}
	none := map[ivarKey]bool{}
	for _, w := range u.ivarWrites {
		k := ivarKey{u.varOwner(w.k.ns, w.k.name), w.k.name}
		if none[k] {
			continue
		}
		var t *ctree.TypeRef
		if w.val != nil {
			t = u.staticType(w.lex, w.val)
		}
		prev, seen := u.ivarTypes[k]
		if t == nil || seen && !sameType(prev, t) {
			none[k] = true
			delete(u.ivarTypes, k)
			continue
		}
		u.ivarTypes[k] = t
	}
}

// sameType reports two static types (staticType's) of one class.
func sameType(a, b *ctree.TypeRef) bool {
	la, na := classOf(a)
	lb, nb := classOf(b)
	return na != "" && la == lb && na == nb
}

// staticType is the class value n has wherever it is evaluated, as its syntax fixes it (nil: none): a literal, C.new
// of a class whose singleton defines no new of its own.
func (u *unit) staticType(lex *lexScope, n *Node) *ctree.TypeRef {
	switch n.T {
	case "IntegerNode":
		return libType("Integer")
	case "FloatNode":
		return libType("Float")
	case "StringNode", "InterpolatedStringNode", "XStringNode", "InterpolatedXStringNode":
		return libType("String")
	case "SymbolNode", "InterpolatedSymbolNode":
		return libType("Symbol")
	case "ArrayNode":
		return libType("Array")
	case "HashNode":
		return libType("Hash")
	case "RangeNode":
		return libType("Range")
	case "RegularExpressionNode", "InterpolatedRegularExpressionNode":
		return libType("Regexp")
	case "LambdaNode":
		return libType("Proc")
	case "TrueNode":
		return libType("TrueClass")
	case "FalseNode":
		return libType("FalseClass")
	case "ParenthesesNode":
		if b := n.N("body"); b != nil && b.T == "StatementsNode" {
			if body := b.L("body"); len(body) == 1 {
				return u.staticType(lex, body[0])
			}
		}
	case "CallNode":
		recv := n.N("receiver")
		if n.Str("name") != "new" || recv == nil || recv.T != "ConstantReadNode" && recv.T != "ConstantPathNode" {
			return nil
		}
		t := u.resolve(lex, recv)
		switch {
		case t.ns != nil && !t.ns.module && len(t.ns.meta.methods["new"]) == 0 && !t.ns.meta.loose["new"]:
			return ctree.PointerTo(ctree.Named(t.ns.qn))
		case t.lib != "" && t.lib != "Class" && t.lib != "Module" && t.lib != "Struct" && t.lib != "Data":
			return libType(t.lib)
		}
	}
	return nil
}

// libType is the type of an instance of library class name.
// libType is the type of a value of core class name: an Array a slice and a Hash a map of values of no class the
// source fixes, so an element stored by an index or a library call and one read back are one memory cell; any other
// class a reference to the class.
func libType(name string) *ctree.TypeRef {
	switch name {
	case "Array":
		return ctree.SliceOf(unknown())
	case "Hash":
		return ctree.MapOf(unknown(), unknown())
	}
	return ctree.PointerTo(ctree.LibraryNamed(Lib, name))
}

// classOf is the class of a value of type t: whether it is a library class, and its name ("": none the type fixes).
func classOf(t *ctree.TypeRef) (lib bool, name string) {
	switch {
	case t == nil:
	case t.Kind == ctree.TypeSlice:
		return true, "Array"
	case t.Kind == ctree.TypeMap:
		return true, "Hash"
	case t.Kind == ctree.TypePointer && t.Elem.Kind == ctree.TypeNamed:
		return t.Elem.Pkg == Lib, t.Elem.Named
	}
	return false, ""
}

// metaName is the name Ruby gives the singleton class of class or module qn.
func metaName(qn string) string { return "#<Class:" + qn + ">" }

// classType is the type of the class object of namespace c.
func classType(c *ns) *ctree.TypeRef { return ctree.PointerTo(ctree.Named(c.meta.qn)) }

// isOperator reports a method name Ruby calls by operator syntax.
func isOperator(name string) bool {
	switch name {
	case "+", "-", "*", "/", "%", "**", "==", "!=", "<", "<=", ">", ">=", "<<", ">>", "&", "|", "^", "<=>", "===", "=~", "!",
		"~", "-@", "+@", "[]", "[]=":
		return true
	}
	return false
}

func sortedNames[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// isTestBase reports a library class whose subclasses' test_ methods a test runner runs.
func isTestBase(lib string) bool {
	switch lib {
	case "Minitest::Test", "Minitest::Unit::TestCase", "Test::Unit::TestCase", "ActiveSupport::TestCase",
		"ActionDispatch::IntegrationTest", "ActionController::TestCase", "ActionView::TestCase", "ActionMailer::TestCase",
		"ActiveJob::TestCase", "ActionDispatch::SystemTestCase", "ActionCable::TestCase", "ActionCable::Channel::TestCase",
		"ActionCable::Connection::TestCase", "ActionMailbox::TestCase", "Rails::Generators::TestCase":
		return true
	}
	return strings.HasSuffix(lib, "::TestCase") && strings.HasPrefix(lib, "Action")
}
