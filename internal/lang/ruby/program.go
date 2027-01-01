package ruby

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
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
	concern bool // a module extended with ActiveSupport::Concern: a class including it is extended with its ClassMethods
	// computed: code defines methods on it by names the source does not write (define_method or attr_reader of a
	// computed name, a definer called in a block of its body): it may define any name, so a lookup reaching it is open
	computed bool
	defining []*Node         // the calls that do (readDefinedNames)
	shapes   []nameShape     // and the forms of the names of which a part is known
	ivars    map[string]bool // the instance variables its methods name
	bodies   []classBody     // its definitions, in the order they are read
	cvars    map[string]bool // the class variables its body and methods name
	mixins   []mixin         // the modules that methods of the program mix in under a name they compute (mixins.go)
	open     bool            // such a method mixes in a module that isn't known (mayStandBefore)
	opened   *Node           // the call that does
	wrapped  map[string]bool // the methods that a module made for it, and mixed in before it, may define again
	ancs     []anc           // its ancestors, once computed
	state    uint8           // ancestors: 0 not computed, 1 computing, 2 done
}

// classBody is one definition of a class or module: its node, the scope inside it, its file.
type classBody struct {
	n   *Node
	lex *lexScope
	f   *pfile
}

// anc is an ancestor of a class: a namespace of the repository, or a library class or module by its name.
type anc struct {
	ns  *ns
	lib string
}

// cref is a constant reference with the lexical scope it is written in.
type cref struct {
	n    *Node
	lex  *lexScope
	self *ns // the class self is there, which a superclass written self names (class A < self); nil: none the source fixes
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
	// opDefined are the operator method names, and to_s, that some class of the program defines: an operator on a receiver of no
	// fixed class, or a value put into a text, may run one
	opDefined map[string]bool
	ivarRep   map[ivarKey]ivarKey
	// ivarWrites are the instance variables' assignments, typed after the program is declared (typeVariables)
	ivarWrites []ivarWrite
	ivarTypes  map[ivarKey]*ctree.TypeRef
	below      map[*ns]*defined      // what the program's classes below each namespace define (definedBelow)
	index      *lists                // what translating a file asks of the whole program, made once it is declared
	web        map[*Node]*webCall    // the calls of web frameworks' own languages (web.go)
	callbacks  *callbacks            // what the program's models run
	given      map[*Node]*method     // the blocks a library runs as methods of the program's objects (blockMethod)
	parents    map[string]*ns        // the program's class that the controllers of a library's module derive from (libParent)
	inputs     map[*method]bool      // the methods whose keyword arguments a query from outside gives
	mixed      map[*ns][]*ns         // the classes that include each module (includers)
	derived    map[*ns]bool          // the classes that code which isn't known derives from, or mixes in (derivable)
	made       map[*ns]*defined      // the methods that classes made while the program runs have in place of those of each class (readDerivable)
	gems       map[string]bool       // the folders of the gems in the program
	before     map[*ns]bool          // the classes that a module that isn't known is mixed into, with what stands before them (mayStandBefore)
	unnamed    map[string]bool       // the methods of the modules that no class mixes in (mayStandBefore)
	byMixed    map[includerKey]found // what these give a module's calls on self (byIncluders)
	words      *words                // the program's own inflections
	records    *records              // the program's Active Record models
	mapper     map[string]value      // the instance variables of the routes being read (nil: none are)
	mountedAt  map[*ns][]mountPoint  // where a routes file mounts an application class of the program
}

// defined are method names some namespaces define: any, every name (one of them defines names not written).
type defined struct {
	names  map[string]bool
	shapes []nameShape
	any    bool
}

// lists are what the translation of each file asks of the whole program: made once, as a list of the program made again
// for each file would cost the square of its size.
type lists struct {
	spaces          map[string]bool     // the names of the namespaces
	consts, globals map[string][]string // by the file they are written in, the constants' and the globals' names, sorted
	paths           map[string]bool     // the files read
	// lib is, by the path below a lib directory, the file a require of that path loads: the first in path order
	lib map[string]string
}

func (u *unit) lists() *lists {
	if u.index != nil {
		return u.index
	}
	l := &lists{spaces: map[string]bool{}, consts: map[string][]string{}, globals: map[string][]string{}, paths: map[string]bool{},
		lib: map[string]string{}}
	for qn := range u.nss {
		l.spaces[qn] = true
	}
	for _, qn := range sortedNames(u.consts) {
		l.consts[u.consts[qn].file] = append(l.consts[u.consts[qn].file], qn)
	}
	for _, name := range sortedNames(u.globals) {
		l.globals[u.globals[name]] = append(l.globals[u.globals[name]], name)
	}
	for _, f := range u.files { // in path order
		l.paths[f.path] = true
		for below := "/" + f.path; ; {
			i := strings.Index(below, "/lib/")
			if i < 0 {
				break
			}
			below = below[i+len("/lib"):]
			if _, ok := l.lib[below[1:]]; !ok {
				l.lib[below[1:]] = f.path
			}
		}
	}
	u.index = l
	return l
}

// overriddenBelow reports whether a namespace of the program with c among its ancestors (c itself not counted)
// defines name, or may define any name: a call on a receiver of class c may run that namespace's method.
func (u *unit) overriddenBelow(c *ns, name string) bool {
	b := u.definedBelow(c)
	if b == nil {
		return false
	}
	return b.any || b.names[name] || slices.ContainsFunc(b.shapes, func(s nameShape) bool { return s.fits(name) })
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
					b.shapes = append(b.shapes, s.shapes...)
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
	u := &unit{l: l, nss: map[string]*ns{}, consts: map[string]*constant{}, top: map[string][]*method{}, given: map[*Node]*method{}, globals: map[string]string{},
		failed: len(failed) > 0, opDefined: map[string]bool{}, ivarRep: map[ivarKey]ivarKey{}}
	var bad []*ctree.File
	for _, o := range outs {
		read, ok := o.Decoded.(decoded)
		if !ok {
			read = decodeTree(o.Bytes)
		}
		d := read.d
		if read.err != nil {
			bad = append(bad, &ctree.File{Path: o.Path, Err: fmt.Errorf("reading the emitter's document: %w", read.err)})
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
		u = &unit{l: l, files: keep, nss: map[string]*ns{}, consts: map[string]*constant{}, top: map[string][]*method{}, given: map[*Node]*method{},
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
		f.whole(func() { (&decls{u: u, f: f, known: known, dry: true}).program() })
	}
	for _, f := range u.files {
		f.whole(func() { (&decls{u: u, f: f, known: known}).program() })
	}
	u.readInflections()
	u.readControllerSettings()
	u.readMixins()
	u.readFrameworks()
	for _, c := range u.order {
		u.ancestors(c)
		u.ancestors(c.meta)
	}
	u.unifyVariables()
	u.typeVariables()
	var out []*ctree.File
	for _, f := range u.files {
		f.whole(func() { out = append(out, u.translate(f)) })
	}
	return out
}

// whole runs a part of reading file f that no callable of it is read alone in: a panic of it is f's defect (doc.fail).
func (f *pfile) whole(read func()) {
	if err := capacity.Recover(func() error { read(); return nil }); err != nil {
		f.d.fail("%w", err)
	}
}

// alone translates the body of callable fc of file f by body. A defect met in it (doc.fail), a panic included, is the
// callable's own (ctree.Func.Err): the file's other callables stand.
func (f *pfile) alone(fc *ctree.Func, body func()) {
	before := f.d.err
	f.d.err = nil
	f.whole(body)
	if f.d.err != nil {
		fc.Err = f.d.err
		fc.Body = block(fc.Site) // what was read of it is no fact
	}
	f.d.err = before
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
			// a class the program writes below a module it does not (class A::B, where a library or the folder a loader
			// maps to it makes A) is the program's
			if t, ok := u.named(pt.lib + "::" + name); ok {
				return t
			}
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
		// no file of the program defines it: code outside does, as a library whose module the program opens too (module
		// ActiveRecord, and ActiveRecord::Base used). A namespace with a library ancestor may have it from there, by
		// another name.
		if pt.ns == nil || u.failed || !u.ownNames(pt.ns) {
			return constTarget{open: true}
		}
		return constTarget{lib: pt.ns.qn + "::" + name}
	}
	return constTarget{open: true} // a computed value (class A < base)
}

// ownNames reports that a constant of c is c's own or a namespace of the program's: no library ancestor but Object's
// (which every class has) can give it.
func (u *unit) ownNames(c *ns) bool {
	for _, a := range u.ancestors(c) {
		if a.ns == nil && a.lib != "Object" {
			return false
		}
	}
	return true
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
		if lib := u.reopened(c); lib != "" {
			return anc{lib: lib}, true
		}
		return anc{lib: "Object"}, true
	}
	if base, _, _, ok := structCall(c.super.n); ok { // Struct.new(...), Data.define(...)
		return anc{lib: base}, true
	}
	t := u.resolve(c.super.lex, c.super.n)
	if c.super.n.T == "SelfNode" && c.super.self != nil {
		t = constTarget{ns: c.super.self}
	}
	switch {
	case t.ns != nil && !t.ns.module && t.ns != c:
		return anc{ns: t.ns}, true
	case t.lib != "":
		return anc{lib: t.lib}, true
	}
	return anc{}, true // a superclass the source does not fix (open)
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
	add := func(a anc) {
		if a.ns != nil {
			if seen[a.ns] {
				return
			}
			seen[a.ns] = true
		}
		out = append(out, a)
	}
	mods := func(rs []*cref) (ls [][]anc) { // the last first
		for i := len(rs) - 1; i >= 0; i-- {
			if rs[i].n == nil { // a module of a computed value
				ls = append(ls, []anc{{}})
				continue
			}
			t := u.resolve(rs[i].lex, rs[i].n)
			switch {
			case t.ns != nil && t.ns.module:
				ls = append(ls, u.ancestors(t.ns))
			case t.lib != "":
				ls = append(ls, []anc{{lib: t.lib}})
			default:
				ls = append(ls, []anc{{}}) // open
			}
		}
		return ls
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
				sup = u.aboveLib(s.lib, true)
			default:
				sup = []anc{{}}
			}
		}
	default:
		if s, ok := u.superOf(c); ok {
			switch {
			case s.ns != nil:
				sup = u.ancestors(s.ns)
			case s.lib != "":
				sup = u.aboveLib(s.lib, false)
			default:
				sup = []anc{s}
			}
		}
	}
	for _, l := range mods(c.prepends) {
		for _, a := range l {
			add(a)
		}
	}
	for _, s := range u.concernSides(c, true) {
		for _, a := range u.ancestors(s) {
			add(a)
		}
	}
	add(anc{ns: c})
	above := map[*ns]bool{}
	for _, a := range sup {
		if a.ns != nil {
			above[a.ns] = true
		}
	}
	var ls [][]anc
	for _, s := range u.concernSides(c, false) {
		ls = append(ls, u.ancestors(s))
	}
	ls = append(ls, mods(c.includes)...) // of a singleton class: the extends of its class
	for _, a := range mixed(ls, func(n *ns) bool { return seen[n] || above[n] }) {
		add(a)
	}
	for _, a := range sup {
		add(a)
	}
	c.ancs, c.state = out, 2
	return out
}

// mixed are the modules of ls, the ancestors of those a class includes, the last included first, in the order that Ruby gives them
// (include_modules_at; model.LineariseIn has the same for the linker): one after another goes directly behind the class, its own behind it, but one
// that is there already keeps its place, and the rest of them goes behind that. those: what the class has elsewhere, which isn't taken in again.
func mixed(ls [][]anc, those func(*ns) bool) []anc {
	var own []anc
	for i := len(ls) - 1; i >= 0; i-- {
		at := 0 // behind the one before
		for _, a := range ls[i] {
			if a.ns != nil {
				if those(a.ns) {
					continue
				}
				if j := slices.Index(own, a); j >= 0 {
					at = j + 1
					continue
				}
			}
			own = slices.Insert(own, at, a)
			at++
		}
	}
	return own
}

// concernSides are the modules ClassMethods that singleton class c is extended with by the concerns its class includes
// (ActiveSupport::Concern's append_features), last first. A concern that includes another is not extended itself: the
// class that includes it is, with both. before: those of the concerns it prepends, which stand before it (prepend_features).
func (u *unit) concernSides(c *ns, before bool) []*ns {
	if c.of == nil || c.of.concern && !before { // prepend_features does it to a concern too
		return nil
	}
	above := map[*ns]bool{}
	if s, ok := u.superOf(c.of); ok && s.ns != nil {
		for _, a := range u.ancestors(s.ns) {
			above[a.ns] = true
		}
	}
	var out []*ns
	front := true
	for _, a := range u.ancestors(c.of) {
		if a.ns == c.of {
			front = false
		}
		if front != before {
			continue
		}
		if a.ns == nil || !a.ns.concern || a.ns == c.of || above[a.ns] {
			continue
		}
		if s := u.nss[a.ns.qn+concernSide]; s != nil {
			out = append(out, s)
		}
	}
	return out
}

// found is what a method lookup gives: one method of the program, a library class's method by the class's name, or
// open (no method the source fixes).
type found struct {
	m   *method
	lib string
	// other: a module that isn't known may stand before it and have a method of the name (mayStandBefore)
	other bool
}

// lookup is method name on an instance of c (a singleton class: on the class object), along its ancestors from
// index from. A method of the program is exact when it is the name's one definition on its namespace; a library
// ancestor reached first answers by its name, except Object, whose methods the core list states (and whose private
// methods the top-level defs are, receiverless only).
func (u *unit) lookup(c *ns, name string, from int, receiverless bool) (fd found) {
	other := false
	defer func() {
		if other && fd != (found{}) {
			fd.other = true
		}
	}()
	ancs := u.ancestors(c)
	missing := false
	for i, a := range ancs[min(from, len(ancs)):] {
		if has, known := u.ofParent(a.lib, name); known && has {
			return found{lib: a.lib}
		} else if known {
			continue
		}
		switch {
		case a.ns != nil:
			if a.ns.mayDefine(name) {
				return found{}
			}
			other = other || u.mayStandBefore(ancs, a.ns, name)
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
		case libOwner(ancs, name) != "":
			return found{lib: libOwner(ancs, name)}
		case !missing && u.behindModule(ancs[min(from, len(ancs))+i:], name) != nil:
			return found{m: u.behindModule(ancs[min(from, len(ancs))+i:], name)}
		case missing || u.libBeside(ancs, a.lib) || receiverless && len(u.top[name]) > 0:
			// of two library classes, or one and the program's top-level def, it is not known which defines the method
			return found{}
		default:
			return found{lib: a.lib}
		}
	}
	return found{}
}

// libBeside reports a library class among ancs beside lib and what every object has.
func (u *unit) libBeside(ancs []anc, lib string) bool {
	for _, a := range ancs {
		if a.ns == nil && a.lib != lib && smallModules[a.lib] == nil && a.lib != "Object" && a.lib != "#<Class:Object>" && a.lib != "Module" {
			return true
		}
	}
	return false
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
		if t := u.recordType(lex, n); t != nil {
			return t
		}
		recv := n.N("receiver")
		if of := u.fileResult(lex, recv, n.Str("name")); of != "" && !(opens[n.Str("name")] && n.N("block") != nil) {
			return libType(of)
		}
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

// fileResult is the class of what method name called on recv (nil: with no receiver) gives by fileResults ("": none, or the receiver's class
// is not fixed).
func (u *unit) fileResult(lex *lexScope, recv *Node, name string) string {
	switch {
	case recv == nil:
		if len(u.top[name]) == 0 {
			return fileResults["Kernel"][name]
		}
	case recv.T == "ConstantReadNode" || recv.T == "ConstantPathNode":
		switch t := u.resolve(lex, recv); {
		case t.lib != "":
			return fileResults[metaName(t.lib)][name]
		case t.ns != nil && len(t.ns.meta.methods[name]) == 0 && !t.ns.meta.loose[name]: // the library's own, which the program opens again (module Rails)
			return fileResults[metaName(t.ns.qn)][name]
		}
	case fileResults["Pathname"][name] != "": // a method of a path that is made here: Pathname.new(a).join(b)
		if lib, of := classOf(u.staticType(lex, recv)); lib {
			return fileResults[of][name]
		}
	}
	return ""
}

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
