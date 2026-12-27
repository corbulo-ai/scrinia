package python

import (
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Constructing a class of the repository whose __init__ no lookup finds: the class derives from a library class the run
// does not read (class Config(pydantic.BaseModel)), and no class of the known part of its MRO defines __init__. The object is known all the same: a call of a class makes an instance of it (Python Data model,
// "object.__new__", "object.__init__"), and what then runs on it is the __init__ of the base that has one, most often the
// library's.

// noInit are the standard library's base classes that define neither __init__ nor __new__ and whose metaclass, where
// they have one, constructs as type does: what a class deriving from them runs is decided by its other bases.
var noInit = map[string]bool{"abc.ABC": true, "typing.Generic": true, "typing.Protocol": true,
	"typing_extensions.Generic": true, "typing_extensions.Protocol": true}

// enumBases are the standard library's enumerations: a call of a class deriving from one makes no object, it gives the
// member of that value (enum.EnumType.__call__).
var enumBases = map[string]bool{"enum.Enum": true, "enum.IntEnum": true, "enum.StrEnum": true, "enum.Flag": true, "enum.IntFlag": true}

// initOf is what is known of the __init__ a call of a class runs when no lookup finds it (unit.method).
type initOf struct {
	libs []string // the library bases of the class and of its bases that can hold it (noInit's left out), in the order of the hierarchy
	own  []string // the classes of the unit in the hierarchy that define it
	// unnamed: a base is some library's class, which one is not known (class.outsideAt), or a decorator writes one
	unnamed bool
}

// initsOf reads class qn's hierarchy. ok is false where a class statement leaves open what a call of the class makes:
// a base that is no name of a class (an expression), a metaclass but abc.ABCMeta (it constructs as type does), a
// __new__ of the repository's own, or an __init__ bound by anything but one def.
func (u *unit) initsOf(qn string) (in initOf, ok bool) {
	seen := map[string]bool{}
	var visit func(qn string) bool
	visit = func(qn string) bool {
		c := u.class(qn)
		if c == nil || seen[qn] {
			return c != nil
		}
		seen[qn] = true
		if c.defs["__new__"] > 0 || c.defs["__init__"] > 1 || !u.constructsAsType(c) {
			return false
		}
		if _, def := c.methods["__init__"]; def {
			in.own = append(in.own, qn)
		} else if c.defs["__init__"] > 0 {
			return false
		} else if c.written["__init__"] {
			in.unnamed = true // its decorator's, which is not the unit's to name; it hides the bases'
			return true
		}
		for i, b := range c.bases {
			switch {
			case c.outsideAt[i]:
				in.unnamed = true
			case slices.Contains(c.libBases, b):
				if !noInit[b] && !slices.Contains(in.libs, b) {
					in.libs = append(in.libs, b)
				}
			case !visit(b):
				return false
			}
		}
		return true
	}
	return in, visit(qn)
}

// constructsAsType reports a class statement that names no metaclass, or abc.ABCMeta.
func (u *unit) constructsAsType(c *class) bool {
	for _, k := range c.node.List("keywords") {
		switch k.Str("arg") {
		case "": // **kw
			return false
		case "metaclass":
			if b := u.dotted(c.mod, nil, k.Node("value")); b.kind != kLibrary || b.qn != "abc.ABCMeta" {
				return false
			}
		}
	}
	return true
}

// inheritedInit is the call n of class qn whose __init__ no lookup finds (the file's comment). With one class that can
// hold it, of the repository or a library, a new object and that __init__ run on it; with none, a new object. Where
// which of several holds it is not known, a new object and an open call of its __init__ (openInit). An enumeration's
// call makes no object: an open call whose value is of the class. A class whose statement leaves open what its call
// makes is open altogether (dynamic).
func (x *fn) inheritedInit(n *Node, qn string, pos, kws []*ctree.Expr, dynamic func() *ctree.Expr) *ctree.Expr {
	in, ok := x.u.initsOf(qn)
	if !ok {
		return dynamic()
	}
	typ := ctree.PointerTo(ctree.Named(qn))
	if slices.ContainsFunc(in.libs, func(b string) bool { return enumBases[b] }) {
		e := dynamic()
		e.Type = typ
		return e
	}
	if in.unnamed || len(in.libs)+len(in.own) > 1 {
		return x.openInit(n, typ, pos, kws)
	}
	e := &ctree.Expr{Kind: ctree.ExprConstruct, Site: site(n), Type: typ, Heap: true, Args: pos, Keywords: kws}
	switch {
	case len(in.own) == 1:
		e.Sym = ctree.Sym{Kind: ctree.SymMethod, Name: "__init__", Owner: in.own[0]}
	case len(in.libs) == 1:
		base := librarySym(ctree.SymFunction, in.libs[0])
		e.Sym = ctree.Sym{Kind: ctree.SymMethod, Pkg: base.Pkg, Owner: base.Name, Name: "__init__"}
	}
	return x.started(n, qn, e)
}

// madeLocal is a local holding e, an object being made by the call n. One call may make several (a dataclass's
// default_factory, called where the object of the dataclass is made): each has its own.
func (x *fn) madeLocal(n *Node, e *ctree.Expr) *ctree.Stmt {
	x.objects++
	return x.tempLocal("made."+strconv.Itoa(x.objects), n, e)
}

// openInit is a new object of type typ, made by the call n, on which an __init__ runs that is not known: held in a
// local, the open call of the member on it, then the object.
func (x *fn) openInit(n *Node, typ *ctree.TypeRef, pos, kws []*ctree.Expr) *ctree.Expr {
	at := site(n)
	made := x.madeLocal(n, &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: typ, Heap: true})
	init := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowDynamicCall, Reason: model.ReasonOutsideCode, Type: unknownType(), Call: true,
		Recv: x.useTemp(made), Sym: ctree.Sym{Kind: ctree.SymMethod, Name: "__init__"}, Args: pos, Keywords: kws}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: typ, X: x.useTemp(made), Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: at,
		List: []*ctree.Stmt{made, {Kind: ctree.StmtExpr, Site: at, X: init}}}}
}
