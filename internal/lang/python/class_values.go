package python

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Class values. An assignment in a class body binds an attribute of the class (reference, "Class definitions"), and a
// read of an attribute an object has not got itself is looked up on its class and then along the MRO ("The standard type
// hierarchy", Class instances). An attribute a class body assigns is stored so: a variable of the module named by the
// class (<class>.<attribute>), as a parameter's default is (defaults.go), which the class body writes where it assigns the
// name and C.x reads and writes; and an object made of the class starts with the attribute set to the value of that
// variable, before its __init__ runs (class_starts.go). An attribute only annotated has no value to start with.
//
// A start is the variable's value alone only where nothing else can decide what the read gives. It is open beside it
// where the MRO is not all known (a metaclass or a base the unit cannot fix may make the attribute something else), where
// the value may be a descriptor (its __get__ then gives what a read does), and where the function making the object also
// stores the attribute on a class (the read then sees the value of the time it is read, not of the time the object is made).
// So is a read, of the class or of a new object, where the unit has a store of the attribute's name on something that may
// be the class and is not established (class_stores.go).

// classValues sorts what class body stmts bind (defs: bindingCounts of it): the names whose every binding is an
// assignment of one name with a value, each with the last such value, and the names anything else binds too. A bare
// annotation (x: int) binds nothing.
func classValues(stmts []*Node, defs map[string]int) (values map[string]*Node, others map[string]bool) {
	values, others = map[string]*Node{}, map[string]bool{}
	count := map[string]int{}
	scopeWalk(stmts, func(n *Node) {
		t, v := assignedName(n)
		if t == nil {
			return
		}
		count[t.Str("id")]++
		if v != nil {
			values[t.Str("id")] = v
		}
	})
	for name, n := range defs {
		if n > count[name] {
			delete(values, name)
			others[name] = true
		}
	}
	return values, others
}

// assignedName is the one name statement n assigns or annotates, and the value it gives it (nil: a bare annotation).
func assignedName(n *Node) (target, value *Node) {
	switch n.C {
	case "Assign":
		if ts := n.List("targets"); len(ts) == 1 {
			target = ts[0]
		}
	case "AnnAssign":
		target = n.Node("target")
	}
	if target == nil || target.C != "Name" {
		return nil, nil
	}
	return target, n.Node("value")
}

// valueGlobal is the module variable that holds the value class c's body gives name.
func valueGlobal(c *class, name string) string { return c.qn + "." + name }

// valueGlobals are the variables of the values the bodies of module m's classes give, in source order.
func (u *unit) valueGlobals(m *module) []*ctree.Global {
	var out []*ctree.Global
	for _, s := range moduleClasses(m) {
		c := u.classNode[s]
		if u.enumeration(c.qn) {
			continue
		}
		seen := map[string]bool{}
		scopeWalk(s.List("body"), func(n *Node) {
			t, _ := assignedName(n)
			if t == nil || seen[t.Str("id")] || c.values[t.Str("id")] == nil {
				return
			}
			name := t.Str("id")
			seen[name] = true
			typ := c.fieldTypes[name]
			if typ == nil {
				typ = unknownType()
			}
			vis := m.visibility(c, name)
			out = append(out, &ctree.Global{Name: valueGlobal(c, name), Type: typ, Exported: true, Outside: u.outside(m, vis), Visibility: vis,
				Site: site(t)})
		})
	}
	return out
}

// enumeration reports a class whose hierarchy names an enumeration of the standard library: what its body assigns are
// its members, not the values assigned.
func (u *unit) enumeration(qn string) bool {
	lin, _ := u.mro(qn)
	return slices.ContainsFunc(lin, func(c *class) bool {
		return slices.ContainsFunc(c.libBases, func(b string) bool { return enumBases[b] })
	})
}

// settled reports a class whose MRO is all known, and none of whose classes names a metaclass but
// abc.ABCMeta: an attribute of it is looked up as the language does it by default, in classes that are all read. A
// library base that only marks the class (ABC, Generic, Protocol: noInit) holds no attribute of the program's.
func (u *unit) settled(qn string) bool {
	in, ok := u.initsOf(qn)
	if !ok || in.unnamed || len(in.libs) > 0 {
		return false
	}
	lin, _ := u.mro(qn)
	return !slices.ContainsFunc(lin, func(c *class) bool { return c.mod.lib != nil || c.decorated })
}

// classValue is the class whose body gives attribute attr of class qn its value, the first of the MRO that binds it. Nil
// when none of the MRO's known part does, or that class binds it by anything but assignments (others: true).
func (u *unit) classValue(qn, attr string) (c *class, others bool) {
	lin, known := u.mro(qn)
	for _, c := range lin {
		if c.values[attr] != nil {
			return c, false
		}
		if c.others[attr] {
			return nil, true
		}
	}
	return nil, !known && !u.settled(qn)
}

// initSets reports an __init__ of class owner of the unit that gives attribute name of the new object a value before anything can read
// it: a statement of its own body, not under a condition, assigns self.<name>, and neither it nor a statement before it
// uses self for anything but assigning its attributes, calls super(), or returns. The attribute's start is then never read.
func (u *unit) initSets(owner, name string) bool {
	c := u.classes[owner]
	if c == nil || c.mod.lib != nil || c.methods["__init__"] == nil {
		return false
	}
	def := c.methods["__init__"]
	params := positional(def)
	if len(params) == 0 {
		return false
	}
	self := params[0].Str("arg")
	for _, s := range def.List("body") {
		uses, stores := 0, 0
		walk(s, func(n *Node) {
			switch {
			case n.C == "Name" && (n.Str("id") == self || n.Str("id") == "super"), n.C == "Return":
				uses++
			case n.C == "Attribute" && isSelfAttr(n, self) && n.Node("ctx") != nil && n.Node("ctx").C == "Store":
				stores++
			}
		})
		if uses > stores {
			return false
		}
		targets := s.List("targets")
		if s.C == "AnnAssign" && s.Node("value") != nil {
			targets = []*Node{s.Node("target")}
		} else if s.C != "Assign" {
			targets = nil
		}
		for _, t := range targets {
			if isSelfAttr(t, self) && t.Str("attr") == name {
				return true
			}
		}
	}
	return false
}

// either is one of two values, which one a condition no translation fixes decides.
func (x *fn) either(at ctree.Site, a, b *ctree.Expr) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprCond, Site: at, Type: unknownType(), Then: a, Else: b,
		X: &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowDynamicCall, Reason: model.ReasonOutsideCode, Type: ctree.Basic(model.BasicBool, 0)}}
}

// mayDescribe reports a value class c's body gives name that may be a descriptor (an object whose class defines
// __get__): any but a literal, a display, an operator's result, a value annotated as a builtin's, and a new object of a
// class of the unit that is known to define none.
func (u *unit) mayDescribe(c *class, name string) bool {
	if pkg, _ := libraryClassOf(c.fieldTypes[name]); pkg == builtinsPkg {
		return false
	}
	v := u.givenValue(c, name)
	if v == nil {
		return true
	}
	switch v.C {
	case "Constant", "JoinedStr", "TemplateStr", "List", "Tuple", "Set", "Dict", "ListComp", "SetComp", "DictComp", "GeneratorExp", "Compare", "BinOp", "UnaryOp":
		return false
	case "Call":
		b := u.dotted(c.mod, nil, v.Node("func"))
		if b.kind == kClass && u.settled(b.qn) {
			owner, exact := u.method(b.qn, "__get__")
			return !exact || owner != ""
		}
	}
	return true
}

// storesOnClass reports a function that stores attribute attr on something it names as a class: C.attr = v.
func (x *fn) storesOnClass(attr string) bool {
	if x.classStores == nil {
		x.classStores = map[string]bool{}
		if x.fnc != nil && x.def != nil {
			walk(x.def, func(n *Node) {
				if n.C != "Attribute" || n.Node("ctx") == nil || n.Node("ctx").C == "Load" {
					return
				}
				if qn, _ := x.classNamed(n.Node("value")); qn != "" {
					x.classStores[n.Str("attr")] = true
				}
			})
		}
	}
	return x.classStores[attr]
}

// classNamed is the class of the unit expression v names, exact when it is that class alone: by its name. A class method's
// receiver, and type(o) and o.__class__ of a value o of an established class, are that class or one deriving from it. ""
// for any other expression.
func (x *fn) classNamed(v *Node) (qn string, exact bool) {
	switch {
	case v == nil:
		return "", false
	case v.C == "Name" && v.Str("id") == x.classRecv && x.classRecv != "":
		return x.cls.qn, false
	case v.C == "Call" && v.Node("func").C == "Name" && v.Node("func").Str("id") == "type" && len(v.List("args")) == 1:
		return x.classOf(v.List("args")[0]), false
	case v.C == "Attribute" && v.Str("attr") == "__class__":
		return x.classOf(v.Node("value")), false
	case v.C == "Name" && (x.isLocal(v.Str("id")) || x.captured(v.Str("id"))):
		return "", false
	case v.C == "Name" || v.C == "Attribute":
		if b := x.u.dotted(x.m, x.local, v); b.kind == kClass {
			return b.qn, true
		}
	}
	return "", false
}

// valueOnClass is the class whose body gives attribute attr of the class v names (C.attr) its value; nil when v names no
// class, or no class body gives it one by assignments alone.
func (x *fn) valueOnClass(v *Node, attr string) (c *class, qn string, exact bool) {
	qn, exact = x.classNamed(v)
	if qn == "" || x.u.libraryClass(qn) || x.u.enumeration(qn) {
		return nil, "", false
	}
	c, _ = x.u.classValue(qn, attr)
	return c, qn, exact
}

// classValueRead is the read at at of attribute attr of class v names, or (v a value of a class) of an attribute the value has not got
// itself: the variable of the class that gives it. nil where something else may decide what the read gives.
func (x *fn) classValueRead(at ctree.Site, v *Node, attr string) *ctree.Expr {
	c, qn, exact := x.valueOnClass(v, attr)
	if c == nil {
		if qn = x.classOf(v); qn == "" || x.u.libraryClass(qn) || x.u.enumeration(qn) || x.u.fieldOwner(qn, attr) != "" {
			return nil
		}
		c, exact = x.classValueOf(qn, attr), false
	}
	if c == nil || !x.u.settled(qn) || x.u.mayDescribe(c, attr) || !exact && x.u.overridden(qn, attr) {
		return nil
	}
	return x.startValue(at, start{name: attr, from: c, open: x.u.storedUnseen(qn, attr, c, exact)})
}

func (x *fn) classValueOf(qn, attr string) *class {
	c, _ := x.u.classValue(qn, attr)
	return c
}

// overridden reports an attribute that a class deriving from class qn has another value of than qn: its body binds it, or
// the lookup on it finds another base's first.
func (u *unit) overridden(qn, attr string) bool {
	own, _ := u.classValue(qn, attr)
	return slices.ContainsFunc(u.heirsOf(qn), func(h *class) bool {
		if h.qn == qn {
			return false
		}
		of, others := u.classValue(h.qn, attr)
		return others || of != own
	})
}

// valueRef is the variable of the value class c's body gives name, at at.
func (x *fn) valueRef(at ctree.Site, c *class, name string) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: valueGlobal(c, name)}}
}

// classValueWrite is a store at at on attribute attr of a class v names (C.attr = v): into the variable of the class whose body
// gives it. A store on a class that inherits the attribute gives that class its own; it goes into the same variable, so
// a read through either class has it among its values. nil when no class body gives the attribute a value.
func (x *fn) classValueWrite(at ctree.Site, v *Node, attr string) *ctree.Expr {
	if c, _, _ := x.valueOnClass(v, attr); c != nil {
		return x.valueRef(at, c, attr)
	}
	return nil
}

// bodyValue is assignment s of a class body, followed by the write of what it gave name into the class's variable.
func (x *fn) bodyValue(target *Node, s *ctree.Stmt) *ctree.Stmt {
	if x.valued == nil || target.C != "Name" || x.valued.values[target.Str("id")] == nil {
		return s
	}
	at, name := site(target), target.Str("id")
	y := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: x.typeOfLocal(name)}
	if v := x.u.givenValue(x.valued, name); v == nil {
		return s // field(default_factory=f): dataclass leaves the class without the attribute
	} else if v != x.valued.values[name] && v.C != "Call" { // field(default=v): the attribute is v
		y = x.expr(v)
	}
	w := &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: x.valueRef(at, x.valued, name), Y: y}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: s.Site, List: []*ctree.Stmt{s, {Kind: ctree.StmtExpr, Site: at, X: w}}}
}

// classFields declares, for each class of module m whose lookups are the language's own (settled), the attributes its body
// gives a value without annotating them as fields: an object of the class can be given its own.
func (u *unit) classFields(m *module) {
	for _, s := range moduleClasses(m) {
		c := u.classNode[s]
		if u.enumeration(c.qn) || !u.settled(c.qn) {
			continue
		}
		scopeWalk(s.List("body"), func(n *Node) {
			t, _ := assignedName(n)
			if t == nil || n.C != "Assign" || c.values[t.Str("id")] == nil || slices.Contains(c.fields, t.Str("id")) || dunder(t.Str("id")) {
				return
			}
			c.fields = append(c.fields, t.Str("id"))
			c.fieldSites[t.Str("id")] = n
		})
	}
}

// dunder reports a name the language reserves for its own protocols (__slots__): read on the class.
func dunder(name string) bool {
	return len(name) > 4 && strings.HasPrefix(name, "__") && strings.HasSuffix(name, "__")
}
