package python

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The __init__ a dataclass has (Python's documentation, "dataclasses"; PEP 557). dataclass writes it from the fields: the
// annotated names of the bodies of the dataclasses along the MRO, a base's first, one declared again keeping its place. It
// has no source, so what it does is stated where an object is made: the object is given the defaults of its class
// (class_starts.go), what a default_factory returns or an argument is stored in its field, and __post_init__ is called
// with the InitVar arguments. Where the source does not fix all of that (a *args at the call, a base not known, an option
// computed), the object has an __init__ that is not known (openInit).

const dataclassPath = "dataclasses.dataclass"

// dataOptions are what a dataclass decorator states of the __init__: init (it writes one), kwOnly (its fields bind by name
// alone). known is false where an option is computed.
type dataOptions struct{ known, init, kwOnly bool }

// dataclassOf reads the dataclass decorator of class statement n of module m; nil where it has none.
func dataclassOf(m *module, specs func() map[string][]importSpec, n *Node) *dataOptions {
	for _, d := range n.List("decorator_list") {
		if decoratorPath(m, specs(), d) != dataclassPath {
			continue
		}
		o := &dataOptions{known: true, init: true}
		if d.C != "Call" {
			return o
		}
		o.known = len(d.List("args")) == 0
		for _, k := range d.List("keywords") {
			switch k.Str("arg") {
			case "init":
				o.init = constBool(k.Node("value"), &o.known)
			case "kw_only":
				o.kwOnly = constBool(k.Node("value"), &o.known)
			case "": // **options
				o.known = false
			}
		}
		return o
	}
	return nil
}

// constBool is the bool constant n is; known is made false when it is none.
func constBool(n *Node, known *bool) bool {
	if n.C != "Constant" || n.K != "bool" {
		*known = false
		return false
	}
	return n.Value() == "true" // as the emitter writes it (JSON)
}

// dataField is one field of a dataclass: the class whose body declares it, its default (value: written in the class body;
// factory: called for each object), and how the __init__ takes it.
type dataField struct {
	name           string
	in             *class
	value, factory *Node
	init, kwOnly   bool
	initVar        bool // no field: handed to __post_init__
}

// fieldOptions reads the value of an annotated name of a dataclass's body: a call of dataclasses.field states the default
// in its arguments, any other value is the default. ok false where an argument is computed.
func (u *unit) fieldOptions(c *class, v *Node, f *dataField) (ok bool) {
	f.value = v
	if v == nil || v.C != "Call" {
		return true
	}
	if b := u.dotted(c.mod, nil, v.Node("func")); b.kind != kLibrary || b.qn != "dataclasses.field" {
		return true
	}
	f.value, ok = nil, len(v.List("args")) == 0
	for _, k := range v.List("keywords") {
		switch k.Str("arg") {
		case "default":
			f.value = k.Node("value")
		case "default_factory":
			f.factory = k.Node("value")
		case "init":
			f.init = constBool(k.Node("value"), &ok)
		case "kw_only":
			f.kwOnly = constBool(k.Node("value"), &ok)
		case "":
			ok = false
		}
	}
	return ok
}

// annotationNames reports that annotation a, in class c's body, is the name of dotted path path, alone or with an argument
// (InitVar[int]).
func (u *unit) annotationNames(c *class, a *Node, path string) bool {
	if a.C == "Subscript" {
		a = a.Node("value")
	}
	b := u.dotted(c.mod, nil, a)
	return b.kind == kLibrary && b.qn == path
}

// dataFields are the fields of dataclass c, in the order its __init__ takes them. ok false where the source does not fix them.
func (u *unit) dataFields(c *class) (out []dataField, ok bool) {
	if !u.allRead(c.qn) {
		return nil, false
	}
	lin, _ := u.mro(c.qn)
	for _, k := range slices.Backward(lin) {
		if k.data == nil {
			continue // a class that is no dataclass declares no field
		}
		if !k.data.known {
			return nil, false
		}
		ok, kwOnly := true, k.data.kwOnly
		scopeWalk(k.node.List("body"), func(n *Node) {
			if n.C != "AnnAssign" || n.Node("target").C != "Name" {
				return
			}
			a := n.Node("annotation")
			switch {
			case a.C == "Constant": // an annotation in quotes, which may name ClassVar, InitVar or KW_ONLY
				ok = ok && !strings.Contains(a.Value(), "Var") && !strings.Contains(a.Value(), "KW_ONLY")
			case isClassVar(a):
				return
			case u.annotationNames(k, a, "dataclasses.KW_ONLY"):
				kwOnly = true
				return
			}
			f := dataField{name: n.Node("target").Str("id"), in: k, init: true, kwOnly: kwOnly, initVar: u.annotationNames(k, a, "dataclasses.InitVar")}
			ok = u.fieldOptions(k, n.Node("value"), &f) && ok && !k.others[f.name]
			if n.Node("value") == nil { // the default is the value the name has on the class, a base's too
				if from, others := u.classValue(k.qn, f.name); others {
					ok = false
				} else if from != nil {
					f.in, f.value = from, u.givenValue(from, f.name)
				}
			}
			if i := slices.IndexFunc(out, func(g dataField) bool { return g.name == f.name }); i >= 0 {
				out[i] = f
			} else {
				out = append(out, f)
			}
		})
		if !ok {
			return nil, false
		}
	}
	return out, true
}

// allRead reports a class whose MRO holds classes of the unit alone, read whole: no base is unknown but one that
// only marks the class (noInit), none makes its objects another way, and no decorator may have replaced it.
func (u *unit) allRead(qn string) bool {
	lin, _ := u.mro(qn)
	for _, c := range lin {
		if c.mod.lib != nil || c.decorated || len(c.outsideAt) > 0 || c.defs["__new__"] > 0 || !u.constructsAsType(c) {
			return false
		}
		for _, b := range c.bases {
			if !noInit[b] && !slices.ContainsFunc(lin, func(k *class) bool { return k.qn == b }) {
				return false
			}
		}
	}
	return len(lin) > 0
}

// givenValue is the value class c's body gives name, for a field of a dataclass the default its field(...) states: dataclass
// sets the class's attribute to it. Nil when there is none.
func (u *unit) givenValue(c *class, name string) *Node {
	v := c.values[name]
	if c.data == nil {
		return v
	}
	f := dataField{}
	u.fieldOptions(c, v, &f)
	return f.value
}

// dataInit is the class of the MRO of qn whose dataclass decorator writes the __init__ a call of qn runs; nil when another runs.
func (u *unit) dataInit(qn string) *class {
	if !u.allRead(qn) {
		return nil
	}
	lin, _ := u.mro(qn)
	for _, c := range lin {
		if c.defs["__init__"] > 0 {
			return nil
		}
		if c.written["__init__"] {
			if c.data == nil || !c.data.known || !c.data.init {
				return nil
			}
			return c
		}
	}
	return nil
}

// dataConstruct is call n of class qn whose __init__ dataclass writes (the file's comment): the arguments evaluated, the
// object made, its fields written in their order, __post_init__ called. nil where the class or the call leaves any of it open.
func (x *fn) dataConstruct(n *Node, qn string, pos, kws []*ctree.Expr) *ctree.Expr {
	c := x.u.dataInit(qn)
	if c == nil {
		return nil
	}
	fields, ok := x.u.dataFields(c)
	if !ok {
		return nil
	}
	postOwner, exact := x.u.method(qn, "__post_init__")
	if !exact && !x.u.definesNone(qn, "__post_init__") {
		return nil
	}
	given, ok := bindFields(fields, pos, kws)
	if !ok {
		return nil
	}
	at := site(n)
	typ := ctree.PointerTo(ctree.Named(qn))
	x.objects++
	list, held := x.heldArgs("data."+strconv.Itoa(x.objects), append(slices.Clone(pos), kws...))
	made := x.madeLocal(n, &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: typ, Heap: true})
	list = append(list, made)
	if slices.ContainsFunc(x.u.startsOf(qn), func(s start) bool { return given[s.name] == nil }) {
		list = append(list, x.startsAt(at, qn, func() *ctree.Expr { return x.useTemp(made) })...)
	}
	var vars []*ctree.Expr
	for _, f := range fields {
		a := given[f.name]
		if f.initVar {
			if a != nil {
				vars = append(vars, held[a])
			} else if v := x.fieldDefault(n, f); v != nil {
				vars = append(vars, v)
			}
			continue
		}
		owner := x.u.fieldOwner(qn, f.name)
		switch {
		case owner == "":
			return nil
		case a != nil:
			list = append(list, setField(at, x.useTemp(made), f.name, owner, held[a]))
		case f.factory != nil: // it makes another value for each object
			list = append(list, setField(at, x.useTemp(made), f.name, owner, x.fieldDefault(n, f)))
		}
	}
	if postOwner != "" {
		list = append(list, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknownType(),
			Sym: ctree.Sym{Kind: ctree.SymMethod, Name: "__post_init__", Owner: postOwner}, Recv: x.useTemp(made), Args: vars}})
	}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: typ, X: x.useTemp(made), Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, List: list}}
}

// heldArgs evaluates a call's arguments in the order they are written, each into a local named by key, for one use each
// in another order: the statements, and the value of each.
func (x *fn) heldArgs(key string, as []*ctree.Expr) (list []*ctree.Stmt, held map[*ctree.Expr]*ctree.Expr) {
	held = map[*ctree.Expr]*ctree.Expr{}
	for i, a := range as {
		v := *a
		v.Keyword = "" // the argument's, not the value's
		if a.Kind == ctree.ExprLit {
			held[a] = &v
			continue
		}
		id := x.id(key + "." + strconv.Itoa(i))
		list = append(list, &ctree.Stmt{Kind: ctree.StmtLocal, Site: a.Site, Local: &ctree.Local{Name: "argument", ID: id, Type: a.Type, Init: &v, Site: a.Site}})
		held[a] = &ctree.Expr{Kind: ctree.ExprLocal, Site: a.Site, Type: a.Type, Local: id}
	}
	return list, held
}

// definesNone reports a class, all read (allRead), no class of whose MRO binds name.
func (u *unit) definesNone(qn, name string) bool {
	lin, _ := u.mro(qn)
	return u.allRead(qn) &&
		!slices.ContainsFunc(lin, func(c *class) bool { return c.defs[name] > 0 || c.written[name] })
}

// bindFields binds a call's arguments to the fields the __init__ takes. ok false where the binding is not fixed (a spread
// argument) or the call fails (an argument too many, a name that is no field, a field with neither argument nor default).
func bindFields(fields []dataField, pos, kws []*ctree.Expr) (given map[string]*ctree.Expr, ok bool) {
	given = map[string]*ctree.Expr{}
	next := 0
	for _, a := range pos {
		for next < len(fields) && (!fields[next].init || fields[next].kwOnly) {
			next++
		}
		if a.Spread || next == len(fields) {
			return nil, false
		}
		given[fields[next].name] = a
		next++
	}
	for _, a := range kws {
		i := slices.IndexFunc(fields, func(f dataField) bool { return f.name == a.Keyword && f.init })
		if a.Spread || i < 0 || given[a.Keyword] != nil {
			return nil, false
		}
		given[a.Keyword] = a
	}
	for _, f := range fields {
		if f.init && given[f.name] == nil && f.value == nil && f.factory == nil {
			return nil, false
		}
	}
	return given, true
}

// fieldDefault is what field f of an object made by call n holds when the call gives it nothing; nil when it has no default.
func (x *fn) fieldDefault(n *Node, f dataField) *ctree.Expr {
	at := site(n)
	open := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowDynamicCall, Reason: model.ReasonOutsideCode, Type: unknownType()}
	switch {
	case f.factory != nil:
		if f.factory.C != "Name" && f.factory.C != "Attribute" {
			return open // a lambda: called where the object is made, not followed
		}
		switch b := x.u.dotted(f.in.mod, nil, f.factory); b.kind {
		case kFunction:
			return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.qn}}
		case kLibrary:
			return x.libraryCall(n, b.qn, nil, nil)
		case kClass:
			return x.classCall(n, b.qn, nil, nil, func() *ctree.Expr { return open })
		case kNone:
			if name := f.factory.Str("id"); f.factory.C == "Name" && isBuiltinName(name) {
				return x.libraryCall(n, name, nil, nil)
			}
		case kGlobal, kModule, kDynamic, kFailed:
		}
		return open
	case f.value == nil:
		return nil
	}
	v := x.valueRef(at, f.in, f.name)
	if f.value.C == "Call" && x.u.mayDescribe(f.in, f.name) {
		return x.either(at, v, open)
	}
	return v
}
