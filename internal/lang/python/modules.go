package python

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// kind is what a module-level name is bound to, as far as the unit's own source states it.
type kind uint8

const (
	kNone     kind = iota
	kFunction      // a function the module defines, undecorated: a call of the name runs it
	kClass         // a class the module defines, undecorated: a call of the name constructs it
	kGlobal        // a variable of the module
	kModule        // a module of the unit
	kDynamic       // a name whose value the source does not fix: decorated, rebound, star-imported
	kLibrary       // a module outside the repository or a member of one, by its dotted path (library.go)
	kFailed        // a module of the repository the emitter failed on, or a member of one: not translated
)

// binding is a module-level name's target: its kind and qualified name.
type binding struct {
	kind kind
	qn   string
	// outside, of a kDynamic name: every thing it may be is a library's (two libraries tried in turn; what a star
	// import of a library binds), so it is none of the repository's, though which library's is not known
	outside bool
}

// class is a class of the unit.
type class struct {
	qn       string
	mod      *module
	node     *Node
	bases    []string // the qualified names of its bases of the unit, or a base as written when it is not the unit's
	libBases []string // the dotted paths of its bases outside the repository (unittest.TestCase)
	// outsideAt are the positions in bases of the bases that are some library's class, which one is not known
	// (binding.outside)
	outsideAt map[int]bool
	open      bool // a base is not the unit's, or the hierarchy has more than one base somewhere: lookups are not exact
	methods   map[string]*Node
	fields    []string
	// fieldSites are where each field is first declared: its annotation in the class body, or its first assignment
	// on self (selfFields)
	fieldSites map[string]*Node
	// defs counts the bindings of each name in its body (a def, or anything else that rebinds it: bindings.go);
	// properties are the names a property (or its setter or deleter) defines
	defs       map[string]int
	properties map[string]bool
	// values are the names its body gives a value by assignments alone, each with the last value; others the names
	// anything else in it binds (class_values.go)
	values map[string]*Node
	others map[string]bool
	// decorated: a decorator may make its name something else than the class; written are the methods its decorators may
	// write into it, which its body does not show (decorated_class.go)
	decorated bool
	written   map[string]bool
	data      *dataOptions // its dataclass decorator's (dataclass_init.go); nil: it is no dataclass
	// fieldTypes are the declared types of its fields (types.go: declaredTypes)
	fieldTypes map[string]*ctree.TypeRef
	// resolved: a library class's bases are resolved (on its first use: unit.class)
	resolved bool
}

type module struct {
	path, name string
	doc        *doc
	names      map[string]binding // every module-level name: what the module defines, then what it imports
	defined    map[string]binding // what the module's own statements define (declare)
	star       []*Node            // its star imports (from m import *)
	starFrom   []string           // the library modules whose star imports make starLib so, its own and those it star-imports from
	starLib    bool               // a star import of a module outside the unit: any unbound name may be bound by it
	exports    exportList         // its __all__, read on first use (visibility.go)
	// a library module (library_resolve.go): where it is, its import statements' bindings, and its names as far as
	// they were asked for (a library module's names are resolved on demand, never all of them)
	lib      *libModule
	specs    map[string][]importSpec
	libNames map[string]binding
}

// isPackage reports a package's __init__ module: a relative import in it starts at the package itself.
func (m *module) isPackage() bool {
	return strings.HasSuffix(m.path, "__init__.py") || strings.HasSuffix(m.path, "__init__.pyi")
}

type unit struct {
	l       *Language
	mods    map[string]*module
	order   []*module
	classes map[string]*class
	returns map[string]*ctree.TypeRef // the declared result of each function and method, by qualified name
	// declaredDefs are the defs declared as module functions and methods (a def elsewhere is a closure value);
	// funcOf and typeOf their callables and the decorated classes' types, which their decorators are recorded on;
	// defOrd each def's ordinal among the defs of its name in its scope
	declaredDefs map[*Node]bool
	defOrd       map[*Node]uint32
	funcOf       map[*Node]*ctree.Func
	typeOf       map[*Node]*ctree.Type
	classNode    map[*Node]*class // the declared class each module-scope class statement is
	methodOf     map[*Node]*class // the declared class each def statement of a module-scope class body is a method of
	failed       map[string]bool  // the modules the emitter failed on
	// globalTypes are the declared or evident types of module variables assigned once (types.go)
	globalTypes map[string]*ctree.TypeRef
	// changedGlobals are the types of those that are a builtin container also changed in place (moduleTypes)
	changedGlobals map[string]*ctree.TypeRef
	// lib is the run's library reading (nil: the unit reads no library); libMods the library modules read so far,
	// by dotted name (library_resolve.go)
	lib     *libWorld
	libMods map[string]*module
	libNone map[string]bool // the names asked that are no library module read (this resolution)
	// inLibrary counts the resolutions in progress of a name written in a library module (a base, an annotation):
	// what they reach is no name the repository's code spells
	inLibrary int
	// dist says which modules code outside the repository can import (distribution.go; nil: every module)
	dist *distributions
	// own says which module of the repository an absolute import names (own_modules.go; nil: a unit of libraries only)
	own *ownModules
	// mros are the classes' MROs as far as they are known, by qualified name, computed on first use (mro.go)
	mros map[string]mroResult
	// starts are what the attributes of a new object of each class hold, by qualified name, read on first use (class_starts.go)
	starts map[string][]start
	// stores are the unit's stores of attributes on classes, read on first use (class_stores.go)
	stores *classStores
	// packages are the dotted names that are a package of the unit's modules (packageOf), built from mods when its
	// size last changed (packagesOf): asking every module name for every import is quadratic in a large program
	packages   map[string]bool
	packagesOf int
	// heirs are, by qualified name, the classes of the unit deriving from it (derives), for selfFieldTypes; built
	// for one state of the classes and their bases (heirsAt: the number of classes and of bases resolved,
	// basesResolved), never by asking every class whether it derives from each class
	heirs         map[string][]*class
	heirsAt       [2]int
	basesResolved int
}

// outside reports whether code outside the repository can name a declaration of module m of visibility vis: m is
// importable from outside and the declaration is public.
func (u *unit) outside(m *module, vis model.Visibility) bool {
	return vis == model.VisibilityPublic && u.dist.importable(m.path)
}

// class is class qn of the unit or of a library module read; a library class's bases are resolved, and the fields
// its methods assign on self read, on its first use: a class of a library module nothing uses costs nothing.
func (u *unit) class(qn string) *class {
	c := u.classes[qn]
	if c != nil && c.mod.lib != nil && !c.resolved {
		c.resolved = true
		c.fields = selfFields(c)
		u.resolveClassBases(c.mod, c.node)
	}
	return c
}

// declare binds the names a module's top level defines: its functions, classes and variables.
func (u *unit) declare(m *module) {
	if u.classes == nil {
		u.classes = map[string]*class{}
	}
	if u.methodOf == nil {
		u.methodOf = map[*Node]*class{}
	}
	m.defined = map[string]binding{}
	bind := func(name string, b binding) {
		if old, ok := m.defined[name]; ok && old != b {
			b = binding{kind: kDynamic, qn: m.name + "." + name} // bound twice: which one a use sees depends on order
		}
		m.defined[name] = b
	}
	u.ordinals(m.doc.Module.List("body"))
	binds, star := bindingCounts(m.doc.Module.List("body"))
	for name, n := range globalWrites(m.doc) {
		binds[name] += n
	}
	m.star = star
	specs := sync.OnceValue(func() map[string][]importSpec { return u.importsOf(m, m.doc.Module.List("body")) }) // read for the first decorated def or class
	for _, s := range m.doc.Module.List("body") {
		if s.C != "FunctionDef" && s.C != "AsyncFunctionDef" {
			continue
		}
		k := kFunction
		qn := m.name + "." + s.Str("name")
		if len(s.List("decorator_list")) > 0 || binds[s.Str("name")] > 1 {
			switch {
			case m.lib != nil:
				k = kDynamic // a library module's body is not read as statements: what the name holds is not stored
			case binds[s.Str("name")] > 1 || !u.staysItself(m, specs(), s):
				k, qn = kGlobal, heldBy(m, s.Str("name")) // what the decorators return, or whatever bound it last
			}
		}
		u.declaredDefs[s] = true
		bind(s.Str("name"), binding{kind: k, qn: qn})
	}
	for _, s := range moduleClasses(m) {
		qn := m.name + "." + s.Str("name")
		if _, taken := u.classes[qn]; taken { // a second class of the name (try: class X … except: class X …)
			qn += "@" + strconv.Itoa(int(s.S))
		}
		c := &class{qn: qn, mod: m, node: s, methods: map[string]*Node{}, properties: map[string]bool{}}
		written, same := classStaysItself(m, specs, s)
		c.written, c.decorated = written, !same
		c.data = dataclassOf(m, specs, s)
		k := kClass
		if c.decorated || binds[s.Str("name")] > 1 {
			k = kDynamic
		}
		u.ordinals(s.List("body"))
		c.defs, _ = bindingCounts(s.List("body"))
		c.values, c.others = classValues(s.List("body"), c.defs)
		for _, b := range s.List("body") {
			if b.C == "FunctionDef" || b.C == "AsyncFunctionDef" {
				c.methods[b.Str("name")] = b
				u.methodOf[b] = c
				u.declaredDefs[b] = true
				if isProperty(b) {
					c.properties[b.Str("name")] = true
				}
			}
		}
		if m.lib == nil {
			c.fields = selfFields(c) // a library class's are read when the class is first used (unit.class)
		}
		u.classes[qn] = c
		u.classNode[s] = c
		bind(s.Str("name"), binding{kind: k, qn: qn})
	}
	// a name only a comprehension's assignment expression binds is the module's variable (PEP 572), which the
	// module's scope lists without its store (the store is the comprehension's)
	walrus := map[string]bool{}
	if m.doc.holds(`"NamedExpr"`) { // a tree with no assignment expression has none in a comprehension
		walrus = walrusInComprehension(m.doc.Module.List("body"))
	}
	for name, flags := range m.doc.Scope {
		if _, ok := m.defined[name]; ok || !has(flags, "assigned") && !walrus[name] {
			continue
		}
		if has(flags, "imported") { // imported and assigned (try: import … except: X = None): order decides
			m.defined[name] = binding{kind: kDynamic, qn: m.name + "." + name}
			continue
		}
		m.defined[name] = binding{kind: kGlobal, qn: m.name + "." + name}
	}
	m.names = map[string]binding{}
	for k, v := range m.defined {
		m.names[k] = v
	}
}

// method is the class of the unit that a lookup of name on class qn reaches, and whether the lookup is exact: the
// first class of its MRO's known part defining the name (mro), or none when the MRO is all known and no class of it
// defines the name (an attribute error, or a builtin's: object's method). Past the known part the MRO is not known
// (a base the unit cannot fix): not exact.
func (u *unit) method(qn, name string) (owner string, exact bool) {
	lin, known := u.mro(qn)
	for _, c := range lin {
		if _, ok := c.methods[name]; ok {
			if c.defs[name] > 1 || c.properties[name] {
				return "", false // several defs (the last one run is bound) or a property: not one method
			}
			return c.qn, true
		}
		if c.written[name] {
			return "", false // a decorator's, which no source of the program shows
		}
	}
	return "", known
}

// exceptionClass reports a class of the unit whose call makes an instance of it, though its __init__ is not one
// method of the unit: no class along its chain of single bases defines __new__, and the chain ends at one base, a
// builtin exception class, whose __new__ (BaseException.__new__, Python's Objects/exceptions.c BaseException_new)
// makes an instance of the class called. Several bases, a metaclass or another library base: false.
func (u *unit) exceptionClass(qn string) bool {
	for c, hops := u.class(qn), 0; c != nil && hops <= len(u.classes); hops++ {
		if _, ok := c.methods["__new__"]; ok || c.defs["__new__"] > 0 || len(c.bases) != 1 {
			return false
		}
		if c.open {
			return len(c.libBases) == 1 && c.libBases[0] == c.bases[0] && builtinExceptions[c.libBases[0]]
		}
		c = u.class(c.bases[0])
	}
	return false
}

// libraryBaseMember is the library class an attribute of class qn is looked up in when no class of the unit along
// its chain of first bases defines it and the chain ends at a class whose one base is unittest's TestCase (roles.go
// unittestCase): that base, as the class statement names it (its module's package and its name). Any other shape
// (several bases, a definition of the unit, another library base) is no library member.
func (u *unit) libraryBaseMember(qn, name string) (pkg, cls string, ok bool) {
	for c, hops := u.class(qn), 0; c != nil && hops <= len(u.classes); hops++ {
		if _, defined := c.methods[name]; defined || c.defs[name] > 0 || slices.Contains(c.fields, name) {
			return "", "", false // the unit's class binds the name (a method, a class attribute, a field set on self)
		}
		if c.open {
			// bases lists a base outside the unit as written: the one base must be that library class
			if len(c.libBases) != 1 || len(c.bases) > 1 || len(c.bases) == 1 && u.class(c.bases[0]) != nil {
				return "", "", false
			}
			dotted := c.libBases[0]
			i := strings.LastIndex(dotted, ".")
			if i <= 0 || !unittestCase[dotted] {
				// only unittest's TestCase, whose members (the standard library's) the language names: another
				// library class's members are not known unless its source is read (u.class resolves those)
				return "", "", false
			}
			return pyPkg(dotted[:i]), dotted[i+1:], true
		}
		if len(c.bases) == 0 {
			return "", "", false
		}
		c = u.class(c.bases[0])
	}
	return "", "", false
}

// libraryChainMember is the library class an attribute of class qn is looked up in when no class of the unit along
// its chain of single bases binds it and the chain ends at one library base: that base, by its module's package and
// its name. Several bases, a metaclass, a base that is no class (an expression) or a class of the unit binding the
// name: false.
func (u *unit) libraryChainMember(qn, name string) (pkg, cls string, ok bool) {
	for c, hops := u.class(qn), 0; c != nil && hops <= len(u.classes); hops++ {
		if _, defined := c.methods[name]; defined || c.defs[name] > 0 || slices.Contains(c.fields, name) {
			return "", "", false
		}
		if c.open {
			if len(c.libBases) != 1 || len(c.bases) != 1 || c.bases[0] != c.libBases[0] || len(c.node.List("keywords")) > 0 {
				return "", "", false
			}
			dotted := c.libBases[0]
			i := strings.LastIndex(dotted, ".")
			if i <= 0 {
				return "", "", false
			}
			return pyPkg(dotted[:i]), dotted[i+1:], true
		}
		if len(c.bases) == 0 {
			return "", "", false
		}
		c = u.class(c.bases[0])
	}
	return "", "", false
}

// selfFields are a class's instance fields, in source order: the names its body declares with an annotation (x: int,
// x: int = 0, as a dataclass declares its fields; never a ClassVar, which is the class's own), and the attributes its
// methods assign on self. Each is declared where it first appears (c.fieldSites).
func selfFields(c *class) []string {
	seen := map[string]bool{}
	c.fieldSites = map[string]*Node{}
	var out []string
	for _, b := range c.node.List("body") {
		if b.C == "AnnAssign" {
			if t := b.Node("target"); t != nil && t.C == "Name" && !isClassVar(b.Node("annotation")) && !seen[t.Str("id")] {
				if _, method := c.methods[t.Str("id")]; !method {
					seen[t.Str("id")] = true
					c.fieldSites[t.Str("id")] = b
					out = append(out, t.Str("id"))
				}
			}
			continue
		}
		if b.C != "FunctionDef" && b.C != "AsyncFunctionDef" {
			continue
		}
		args := b.Node("args").List("args")
		if len(args) == 0 {
			continue
		}
		self := args[0].Str("arg")
		walk(b, func(n *Node) {
			if n.C != "Assign" && n.C != "AnnAssign" && n.C != "AugAssign" {
				return
			}
			targets := n.List("targets")
			if t := n.Node("target"); t != nil {
				targets = append(targets, t)
			}
			for _, t := range targets {
				if t.C == "Attribute" {
					if _, method := c.methods[t.Str("attr")]; method {
						continue // a method's or property's name: the write runs its setter or shadows the method
					}
					if v := t.Node("value"); v != nil && v.C == "Name" && v.Str("id") == self && !seen[t.Str("attr")] {
						seen[t.Str("attr")] = true
						c.fieldSites[t.Str("attr")] = n
						out = append(out, t.Str("attr"))
					}
				}
			}
		})
	}
	return out
}

// isClassVar reports whether annotation a is ClassVar or ClassVar[...] (typing.ClassVar written either way).
func isClassVar(a *Node) bool {
	if a != nil && a.C == "Subscript" {
		a = a.Node("value")
	}
	switch {
	case a == nil:
		return false
	case a.C == "Name":
		return a.Str("id") == "ClassVar"
	case a.C == "Attribute":
		return a.Str("attr") == "ClassVar"
	}
	return false
}

// walk visits n and every node below it.
func walk(n *Node, f func(*Node)) {
	f(n)
	for _, c := range n.Children() {
		walk(c, f)
	}
}

func has(flags []string, f string) bool {
	for _, x := range flags {
		if x == f {
			return true
		}
	}
	return false
}

func parent(qn string) string {
	if i := strings.LastIndex(qn, "."); i >= 0 {
		return qn[:i]
	}
	return ""
}

func join(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "." + b
}

// Context rows: Python constructs in a context the class rows do not name.
const (
	rowDynamicCall uint16 = 1000 + iota // a call whose callee the source does not fix (a library's, a value's, an attribute of an untyped receiver)
	rowBuiltin                          // a builtin name (len, print, range, …): its library rules are not written yet
	rowValueRef                         // a function or class named as a value, not called
	rowUntypedAttr                      // an attribute of a value whose class the source does not fix
	rowProperty                         // a property of a class: reading or writing it runs its getter or setter
)

var contextRows = []translate.Row{
	{No: rowDynamicCall, Name: "Call · callee not fixed by the source", Status: translate.StatusNotModeled, Reason: model.ReasonOutsideCode},
	{No: rowBuiltin, Name: "Name · builtin", Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowValueRef, Name: "Name · function or class as a value", Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
	{No: rowUntypedAttr, Name: "Attribute · receiver of no fixed class", Status: translate.StatusNotModeled, Reason: model.ReasonMissingType},
	{No: rowProperty, Name: "Attribute · a property (its getter or setter runs)", Status: translate.StatusNotModeled, Reason: model.ReasonUnsupportedConstruct},
}

// notModeled are the classes the PoC records as not modelled (their expression children still evaluate).
var notModeled = map[string]bool{
	"Global":  false,
	"Starred": true, "Slice": true,
	// Python 3.11's try with except* handlers (its handlers' parts still translate: opaqueStmt) and 3.12's type
	// alias statement (its value is evaluated lazily, never where it stands: nothing of it is read there, stmt)
	"TryStar": true, "TypeAlias": true}

// ordinals numbers the defs of each name among stmts (a module's or class's body) in source order: each def is its
// own declaration, of ordinal u.defOrd[def].
func (u *unit) ordinals(stmts []*Node) {
	count := map[string]uint32{}
	for _, s := range stmts {
		if s.C == "FunctionDef" || s.C == "AsyncFunctionDef" {
			u.defOrd[s] = count[s.Str("name")]
			count[s.Str("name")]++
		}
	}
}

// isOverloadStub reports a def decorated typing.overload: a signature for type checkers, never the bound function.
func (u *unit) isOverloadStub(m *module, n *Node) bool {
	for _, d := range n.List("decorator_list") {
		if b := u.dotted(m, nil, d); b.kind == kLibrary && (b.qn == "typing.overload" || b.qn == "typing_extensions.overload") {
			return true
		}
	}
	return false
}
