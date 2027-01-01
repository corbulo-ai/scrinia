package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Types. Python checks no type at run time, but an annotation (PEP 484) is the author's declaration of what a name
// holds, and the language's own checkers hold code to it. A declared type is used where it names a class of the
// unit (its instances' methods are then the unit's), a builtin scalar, a list or dict of those, or a builtin
// container written bare or as a set (list, dict, set, List, Dict, Set: builtins list's, dict's, set's methods). Optional[C], C |
// None and Union[C, None] declare C (the None case is a value the receiver may hold: a call on it raises, which
// the index does not claim). Anything else (a library class, a type variable, a protocol) is not established.

var builtinScalars = map[string]*ctree.TypeRef{"int": ctree.Basic(model.BasicInt, 0), "float": ctree.Basic(model.BasicFloat, 64),
	"str": ctree.Basic(model.BasicString, 0), "bool": ctree.Basic(model.BasicBool, 0)}

// typing forms by the dotted path their name resolves to (typing's, or the builtin generic's own name).
var typingForms = map[string]string{"typing.Optional": "optional", "typing.Union": "union", "typing.List": "list",
	"typing.Dict": "dict", "typing.Set": "set", "typing_extensions.Optional": "optional", "list": "list", "dict": "dict",
	"set": "set", "typing.Callable": "callable", "collections.abc.Callable": "callable",
	"typing.Final": "of its first", "typing_extensions.Final": "of its first", "typing.ClassVar": "of its first", "typing.Annotated": "of its first",
	"typing_extensions.Annotated": "of its first"}

func unknownType() *ctree.TypeRef { return ctree.Unknown(model.ReasonMissingType) }

// annot is the type annotation n declares, read in module m with the function's own imports local.
func (u *unit) annot(m *module, local map[string]binding, n *Node) *ctree.TypeRef {
	if n == nil {
		return unknownType()
	}
	switch n.C {
	case "Constant":
		if n.K == "str" { // a forward reference written as a string: a dotted name only
			return u.annotDotted(m, local, strings.Split(n.Value(), "."))
		}
		return unknownType()
	case "Name", "Attribute":
		if n.C == "Name" {
			if t, ok := builtinScalars[n.Str("id")]; ok && u.unbound(m, local, n.Str("id")) {
				return t
			}
		}
		if t := containerType(u.typingForm(m, local, n)); t != nil { // a bare list, dict, set, List, Dict, Set
			return t
		}
		switch b := u.dotted(m, local, n); {
		case b.kind == kClass:
			return ctree.PointerTo(ctree.Named(b.qn))
		case b.kind == kLibrary && libraryClasses[b.qn]:
			// a library class the translation knows (an instance of it, as a call of it makes: resultType)
			return ctree.PointerTo(libraryType(b.qn))
		}
	case "BinOp":
		if n.Node("op").C == "BitOr" {
			return u.withoutNone(m, local, []*Node{n.Node("left"), n.Node("right")})
		}
	case "Subscript":
		args := []*Node{n.Node("slice")}
		if s := n.Node("slice"); s.C == "Tuple" {
			args = s.List("elts")
		}
		switch u.typingForm(m, local, n.Node("value")) {
		case "optional":
			return u.withoutNone(m, local, args)
		case "union":
			return u.withoutNone(m, local, args)
		case "list":
			if len(args) == 1 {
				return ctree.SliceOf(u.annot(m, local, args[0]))
			}
		case "dict":
			if len(args) == 2 {
				return ctree.MapOf(u.annot(m, local, args[0]), u.annot(m, local, args[1]))
			}
		case "of its first": // Final[C], ClassVar[C], Annotated[C, …] declare C
			return u.annot(m, local, args[0])
		case "set":
			if len(args) == 1 {
				return containerType("set")
			}
		case "callable":
			// Callable[[P1, P2], R]: a function of those parameters (R None: returning nothing); Callable[..., R]
			// states no parameters, so no function type is established
			if len(args) == 2 && args[0].C == "List" {
				var params []*ctree.TypeRef
				for _, p := range args[0].List("elts") {
					params = append(params, u.annot(m, local, p))
				}
				var result *ctree.TypeRef
				if r := args[1]; r.C != "Constant" || r.K != "NoneType" {
					result = u.annot(m, local, r)
				}
				return ctree.FuncOf(params, result)
			}
		}
	}
	return unknownType()
}

// containerType is the type of a builtin container form written with no element types (list, dict, set, typing's
// List, Dict, Set): a list as a slice and a dict as a map of values of no stated type, a set as an instance of
// builtins set; nil for any other form.
func containerType(form string) *ctree.TypeRef {
	switch form {
	case "list":
		return ctree.SliceOf(unknownType())
	case "dict":
		return ctree.MapOf(unknownType(), unknownType())
	case "set":
		return ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, "set"))
	}
	return nil
}

// annotDotted is a forward reference's type: the class a dotted name names.
func (u *unit) annotDotted(m *module, local map[string]binding, parts []string) *ctree.TypeRef {
	b, ok := local[parts[0]]
	if !ok {
		b, _ = u.nameIn(m, parts[0])
	}
	for _, p := range parts[1:] {
		if b.kind != kModule {
			return unknownType()
		}
		b = u.member(b.qn, p)
	}
	if b.kind == kClass {
		return ctree.PointerTo(ctree.Named(b.qn))
	}
	return unknownType()
}

// withoutNone is the one type of terms that is not None; not established when there are several.
func (u *unit) withoutNone(m *module, local map[string]binding, terms []*Node) *ctree.TypeRef {
	var rest []*Node
	for _, t := range terms {
		if t.C == "Constant" && t.K == "NoneType" {
			continue
		}
		rest = append(rest, t)
	}
	if len(rest) != 1 {
		return unknownType()
	}
	return u.annot(m, local, rest[0])
}

// typingForm is the generic form an annotation's subscripted name is: typing's by import, or a builtin's by name.
func (u *unit) typingForm(m *module, local map[string]binding, n *Node) string {
	if n.C == "Name" && u.unbound(m, local, n.Str("id")) {
		return typingForms[n.Str("id")]
	}
	if b := u.dotted(m, local, n); b.kind == kLibrary {
		return typingForms[b.qn]
	}
	return ""
}

// unbound reports a name neither the module nor the function binds: a builtin.
func (u *unit) unbound(m *module, local map[string]binding, name string) bool {
	if _, ok := local[name]; ok {
		return false
	}
	b, ok := u.nameIn(m, name)
	return (!ok || b.kind == kNone) && !m.starLib
}

// declaredTypes records what the unit's annotations declare: every function's and method's result, and every
// class's fields (a class-body annotation, an annotated self.x, or self.x assigned exactly once, in __init__, from
// a constructor of the unit or from an annotated parameter).
func (u *unit) declaredTypes(m *module) {
	for _, s := range m.doc.Module.List("body") {
		if s.C == "FunctionDef" || s.C == "AsyncFunctionDef" {
			u.returns[m.name+"."+s.Str("name")] = callResult(s, u.annot(m, nil, s.Node("returns")))
		}
	}
	for _, s := range moduleClasses(m) {
		c := u.classNode[s]
		c.fieldTypes = map[string]*ctree.TypeRef{}
		for _, b := range s.List("body") {
			switch {
			case b.C == "FunctionDef" || b.C == "AsyncFunctionDef":
				u.returns[c.qn+"."+b.Str("name")] = callResult(b, u.annot(m, nil, b.Node("returns")))
			case b.C == "AnnAssign" && b.Node("target").C == "Name":
				c.fieldTypes[b.Node("target").Str("id")] = u.annot(m, nil, b.Node("annotation"))
			}
		}
	}
	for _, s := range moduleClasses(m) {
		u.selfFieldTypes(m, u.classNode[s])
	}
}

// callResult is the type of a call of def n whose annotation declares result t: a coroutine function's call (async
// def, Language Reference 8.8.1) gives a coroutine, a computation of no parameters that, run (awaited, or handed to
// the event loop: catalog/pyasyncio), gives t — typed as such a function, so a library rule invoking it applies; any
// other def's call gives t.
func callResult(n *Node, t *ctree.TypeRef) *ctree.TypeRef {
	if n.C == "AsyncFunctionDef" {
		return ctree.FuncOf(nil, t)
	}
	return t
}

// selfFieldTypes types the fields a class's methods declare on self: an annotated self.x, or self.x stored exactly
// once — counting every store of it (a tuple target, an augmented assignment, del) by the methods of the class and of
// its subclasses in the unit — and that by a plain assignment in __init__ from a value valueType fixes.
func (u *unit) selfFieldTypes(m *module, c *class) {
	count := map[string]int{}
	for attr, k := range selfStores(c) {
		count[attr] += k
	}
	for _, d := range u.heirsOf(c.qn) {
		if d != c {
			for attr, k := range selfStores(d) {
				count[attr] += k
			}
		}
	}
	from := map[string]*ctree.TypeRef{}
	for _, meth := range c.node.List("body") {
		args := meth.Node("args")
		if (meth.C != "FunctionDef" && meth.C != "AsyncFunctionDef") || args == nil || len(args.List("args")) == 0 {
			continue
		}
		self := args.List("args")[0].Str("arg")
		params := map[string]*ctree.TypeRef{}
		for _, p := range args.List("args")[1:] {
			params[p.Str("arg")] = u.annot(m, nil, p.Node("annotation"))
		}
		walk(meth, func(n *Node) {
			switch n.C {
			case "AnnAssign":
				if t := n.Node("target"); isSelfAttr(t, self) {
					ft := u.annot(m, nil, n.Node("annotation"))
					if v := n.Node("value"); ft.Kind == ctree.TypeUnknown && v != nil && meth.Str("name") == "__init__" {
						from[t.Str("attr")] = u.valueType(m, params, v) // what it is assigned: the annotation names no type (Final), or none that is read
						return
					}
					c.fieldTypes[t.Str("attr")] = ft
				}
			case "Assign":
				if ts := n.List("targets"); meth.Str("name") == "__init__" && len(ts) == 1 && isSelfAttr(ts[0], self) {
					from[ts[0].Str("attr")] = u.valueType(m, params, n.Node("value"))
				}
			}
		})
	}
	for attr, t := range from {
		if _, declared := c.fieldTypes[attr]; !declared && count[attr] == 1 && t.Kind != ctree.TypeUnknown {
			c.fieldTypes[attr] = t
		}
	}
}

// selfStores counts the stores (and deletions) of each attribute of self by class c's methods.
func selfStores(c *class) map[string]int {
	out := map[string]int{}
	for _, meth := range c.node.List("body") {
		args := meth.Node("args")
		if (meth.C != "FunctionDef" && meth.C != "AsyncFunctionDef") || args == nil || len(args.List("args")) == 0 {
			continue
		}
		self := args.List("args")[0].Str("arg")
		walk(meth, func(n *Node) {
			if n.C == "Attribute" && isSelfAttr(n, self) {
				if ctx := n.Node("ctx"); ctx != nil && (ctx.C == "Store" || ctx.C == "Del") {
					out[n.Str("attr")]++
				}
			}
		})
	}
	return out
}

// derives reports a class of the unit with qn among its bases, directly or through bases of the unit.
// heirsOf are the classes of the unit deriving from class qn (derives), from the unit's heirs: every class's bases
// are followed once for every state of the classes and their bases, not once per class asked about.
func (u *unit) heirsOf(qn string) []*class {
	at := [2]int{len(u.classes), u.basesResolved}
	if u.heirs == nil || u.heirsAt != at {
		u.heirs, u.heirsAt = map[string][]*class{}, at
		for _, d := range u.classes {
			seen, named := map[string]bool{}, map[string]bool{} // d is an heir of each base name once (a diamond reaches one twice)
			var follow func(c *class)
			follow = func(c *class) {
				if seen[c.qn] {
					return
				}
				seen[c.qn] = true
				for _, b := range c.bases {
					if !named[b] {
						named[b] = true
						u.heirs[b] = append(u.heirs[b], d)
					}
					if e := u.classes[b]; e != nil {
						follow(e)
					}
				}
			}
			follow(d)
		}
	}
	return u.heirs[qn]
}

// valueType is the class an __init__'s assigned value fixes: a constructor of the unit or of a library class the
// translation knows (libraryClasses), an annotated parameter, or a builtin container made there (a display, a
// comprehension, list(), dict(), set(), tuple()).
func (u *unit) valueType(m *module, params map[string]*ctree.TypeRef, v *Node) *ctree.TypeRef {
	switch v.C {
	case "Name":
		if t, ok := params[v.Str("id")]; ok {
			return t
		}
	case "Call":
		switch b := u.dotted(m, nil, v.Node("func")); b.kind {
		case kClass:
			return ctree.PointerTo(ctree.Named(b.qn))
		case kLibrary:
			if c, ok := libraryInstanceOf(b.qn); ok {
				return ctree.PointerTo(libraryType(c)) // a library class the translation knows: an instance of it
			}
		}
		if f := v.Node("func"); f.C == "Name" && builtinContainers[f.Str("id")] && u.unbound(m, nil, f.Str("id")) {
			return ctree.PointerTo(libraryType(f.Str("id"))) // list(), dict(), set(): a fresh builtin container
		}
	case "List", "Dict", "Set", "Tuple", "ListComp", "DictComp", "SetComp":
		return builtinTypeOf(v) // a display or comprehension: a fresh builtin container
	}
	return unknownType()
}

// builtinContainers are the builtin classes whose call makes a fresh container.
var builtinContainers = map[string]bool{"list": true, "dict": true, "set": true, "tuple": true}

func isSelfAttr(t *Node, self string) bool {
	if t == nil || t.C != "Attribute" {
		return false
	}
	v := t.Node("value")
	return v.C == "Name" && v.Str("id") == self
}

// fieldType is the declared type of attribute attr of class cls: the type the first class of its MRO declaring one
// gives (unit.mro), as an attribute lookup reads the MRO. nil when no class of the MRO's known part declares one: the
// part not known may hold a class that does.
func (u *unit) fieldType(cls, attr string) *ctree.TypeRef {
	lin, _ := u.mro(cls)
	for _, c := range lin {
		if t, ok := c.fieldTypes[attr]; ok {
			return t
		}
	}
	return nil
}

// typeOf is the declared or evident type of an expression's value: a literal's builtins class, self, a typed local
// or parameter, a typed field of such a value, a call whose result the source fixes (a constructor of the unit, a
// function or method with a declared result, a library class the translation knows). Unknown otherwise.
func (x *fn) typeOf(v *Node) *ctree.TypeRef {
	if t := builtinTypeOf(v); t != nil {
		return t
	}
	switch v.C {
	case "Name":
		if v.Str("id") == x.self && x.self != "" {
			return ctree.PointerTo(ctree.Named(x.cls.qn))
		}
		if t, ok := x.types[v.Str("id")]; ok && !x.top {
			return t
		}
		if name := v.Str("id"); !x.isLocal(name) && !x.captured(name) {
			if b, ok := x.global(name); ok && b.kind == kGlobal {
				if t, ok := x.u.globalTypes[b.qn]; ok {
					return t
				}
			}
		}
	case "Attribute":
		if cls := x.classOf(v.Node("value")); cls != "" {
			if t := x.u.fieldType(cls, v.Str("attr")); t != nil {
				return t
			}
		} else if t := x.typeOf(v.Node("value")); v.Str("attr") == "parent" && isPath(t) {
			return t // the path of the directory it is in
		} else if pkg, cls := libraryClassOf(t); pkg == pyPkg("django.http") && cls == "HttpRequest" && requestParts[v.Str("attr")] {
			return ctree.PointerTo(ctree.LibraryNamed(pkg, "QueryDict")) // a part of a request that is read by name
		}
	case "BinOp": // path / name
		if v.Node("op").C == "Div" {
			for _, side := range []string{"left", "right"} {
				if t := x.typeOf(v.Node(side)); isPath(t) {
					return t
				}
			}
		}
	case "Call":
		return x.resultType(v)
	}
	return unknownType()
}

// classOf is the class of the unit an expression's value is an instance of, as the source fixes it ("": none, or
// a library class).
func (x *fn) classOf(v *Node) string {
	t := x.typeOf(v)
	if pkg, _ := libraryClassOf(t); pkg != "" {
		return ""
	}
	return t.NamedOf()
}

// resultType is the declared type of a call's result: a constructor's class, a function's or method's annotation,
// an instance of a library class the translation knows.
func (x *fn) resultType(call *Node) *ctree.TypeRef {
	f := call.Node("func")
	switch f.C {
	case "Name", "Attribute":
		if f.C == "Attribute" {
			if cls := x.classOf(f.Node("value")); cls != "" {
				if owner, exact := x.u.method(cls, f.Str("attr")); exact && owner != "" {
					if t, ok := x.u.returnType(owner + "." + f.Str("attr")); ok {
						return t
					}
				}
				return unknownType()
			}
			// a method of a library's object that gives an object of its class (a logger's getChild)
			if pkg, cls := libraryClassOf(x.typeOf(f.Node("value"))); pkg != "" && pkg != builtinsPkg {
				return libraryMethodResult(pkg, cls, f.Str("attr"))
			}
		}
		if f.C == "Name" && (x.isLocal(f.Str("id")) || x.captured(f.Str("id"))) {
			return unknownType()
		}
		if f.C == "Name" && (libraryClasses[f.Str("id")] || builtinExceptions[f.Str("id")]) && x.u.unbound(x.m, x.local, f.Str("id")) {
			return ctree.PointerTo(libraryType(f.Str("id")))
		}
		if c, ok := libraryResults[f.Str("id")]; ok && f.C == "Name" && x.u.unbound(x.m, x.local, f.Str("id")) { // open
			return ctree.PointerTo(libraryType(c))
		}
		switch b := x.u.dotted(x.m, x.local, f); b.kind {
		case kClass:
			return ctree.PointerTo(ctree.Named(b.qn))
		case kFunction:
			if t, ok := x.u.returnType(b.qn); ok {
				return t
			}
		case kLibrary:
			if c, ok := libraryInstanceOf(b.qn); ok {
				return ctree.PointerTo(libraryType(c))
			}
		}
	}
	return unknownType()
}

// inPlaceCounts are the augmented assignments (x += v) of each name in the scope whose own statements body is.
func inPlaceCounts(body []*Node) map[string]int {
	out := map[string]int{}
	scopeWalk(body, func(s *Node) {
		if s.C == "AugAssign" && s.Node("target").C == "Name" {
			out[s.Node("target").Str("id")]++
		}
	})
	return out
}

// boundOnce reports whether name, assigned a value of type t, holds one of that type wherever it is read: its count
// bindings are that one, and those that change a builtin container in place (inPlaceCounts: a list's += gives the list
// itself, whatever is added, and so a dict's and a set's operators; Library Reference, Mutable Sequence Types).
func boundOnce(name string, t *ctree.TypeRef, count, inPlace map[string]int) bool {
	return count[name] == 1 || mutableContainer(t) != "" && count[name] == 1+inPlace[name]
}

// mutableContainer is the builtin mutable container t is (list, dict, set); "" for any other type.
func mutableContainer(t *ctree.TypeRef) string {
	if pkg, cls := libraryClassOf(t); pkg == builtinsPkg && (cls == "list" || cls == "dict" || cls == "set") {
		return cls
	}
	return ""
}

// moduleTypes types the module variables bound exactly once — by any binding form at module level or a function's
// global store (bindings.go) — and that by an assignment of the module's own code from a value whose type the source fixes
// (app = Flask(__name__)), or else by what the assignment is annotated with (the value's own class is the more exact
// of the two, and an annotation such as Final names none). One that is a builtin container and changed in place besides is told apart (changedGlobals): what an
// operator, a test or a loop on it runs is known (plain), but a method called on it is not named on the container, as
// two reads of a module variable are not known to give one object: a write by the method would be one into any list.
func (u *unit) moduleTypes(m *module) {
	x := &fn{u: u, m: m, scope: m.doc.Scope, ids: map[string]ctree.LocalID{}, types: map[string]*ctree.TypeRef{}, top: true,
		caughtNames: map[string]int{}}
	count, _ := bindingCounts(m.doc.Module.List("body")) // every binding form, anywhere at module level
	for name, n := range globalWrites(m.doc) {           // and a function's global store
		count[name] += n
	}
	inPlace := inPlaceCounts(m.doc.Module.List("body"))
	from := map[string]*ctree.TypeRef{}
	scopeWalk(m.doc.Module.List("body"), func(s *Node) { // below an if or a try too
		target, value := assignedName(s)
		if target == nil || value == nil {
			return
		}
		t := x.typeOf(value)
		if s.C == "AnnAssign" && t.Kind == ctree.TypeUnknown {
			t = u.annot(m, nil, s.Node("annotation"))
		}
		from[target.Str("id")] = t
	})
	for name, t := range from {
		b, ok := m.names[name]
		if !ok || b.kind != kGlobal || t.Kind == ctree.TypeUnknown {
			continue
		}
		if count[name] == 1 {
			u.globalTypes[b.qn] = t
		} else if boundOnce(name, t, count, inPlace) {
			u.changedGlobals[b.qn] = t
		}
	}
}
