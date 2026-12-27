package python

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Properties. A property's getter, setter and deleter are defs of one name, each told apart by its decorator: a read
// of the property on a value of a fixed class is a call of the getter, a write a call of the setter, a del a call
// of the deleter. Each accessor is named by its own def (its ordinal) under accessorName, so summaries and the
// catalogue tell the three apart.

// accessorKind is the part of a property a def is, by its decorator.
type accessorKind uint8

const (
	accessorNone    accessorKind = iota
	accessorGetter               // @property, @cached_property, @name.getter: a read of the property runs it
	accessorSetter               // @name.setter: a write of the property runs it
	accessorDeleter              // @name.deleter: a del of the property runs it
)

// accessorOf is the part of property attr def n is, by its decorator.
func accessorOf(n *Node, attr string) accessorKind {
	for _, d := range n.List("decorator_list") {
		switch {
		case d.C == "Name" && (d.Str("id") == "property" || d.Str("id") == "cached_property"):
			return accessorGetter
		case d.C == "Attribute" && d.Str("attr") == "cached_property": // functools.cached_property
			return accessorGetter
		case d.C == "Attribute" && d.Node("value").C == "Name" && d.Node("value").Str("id") == attr:
			switch d.Str("attr") {
			case "getter":
				return accessorGetter
			case "setter":
				return accessorSetter
			case "deleter":
				return accessorDeleter
			}
		}
	}
	return accessorNone
}

// isProperty reports a def that is a part of a property (its getter, setter or deleter): reading, writing or
// deleting the attribute runs it.
func isProperty(n *Node) bool { return accessorOf(n, n.Str("name")) != accessorNone }

// isProperty reports attribute attr of class cls's chain that a property defines.
func (u *unit) isProperty(cls, attr string) bool {
	_, found := u.propertyOwner(cls, attr)
	return found
}

// propertyOwner is the class a lookup of attr on class cls reaches when attr is a property there: the first class of
// cls's MRO (unit.mro) whose body defines attr, when that definition is a property. false when it is another
// method, or no class of the MRO's known part defines attr (the part not known may).
func (u *unit) propertyOwner(cls, attr string) (*class, bool) {
	lin, _ := u.mro(cls)
	for _, c := range lin {
		if c.properties[attr] {
			return c, true
		}
		if _, ok := c.methods[attr]; ok {
			return nil, false
		}
	}
	return nil, false
}

// propertyAccessor is the def a read (getter), a write (setter) or a del (deleter) of property attr on a value of
// class cls runs, by its decorator: the class declaring the property and that def. ok false when no property is
// reached, or the class declares no def, or two, of that part.
func (u *unit) propertyAccessor(cls, attr string, kind accessorKind) (owner string, def *Node, ok bool) {
	c, found := u.propertyOwner(cls, attr)
	if !found {
		return "", nil, false
	}
	for _, b := range c.node.List("body") {
		if (b.C != "FunctionDef" && b.C != "AsyncFunctionDef") || b.Str("name") != attr || accessorOf(b, attr) != kind {
			continue
		}
		if def != nil {
			return "", nil, false // two defs of the part: the last one bound runs, not one def
		}
		def = b
	}
	return c.qn, def, def != nil
}

// accessorSym names def, an accessor of property attr of class owner: that one def of the name (its ordinal, as
// its declaration is keyed), under the identity summaries and the catalogue read it by (accessorName).
func (u *unit) accessorSym(owner, attr string, def *Node) ctree.Sym {
	ord := u.defOrd[def]
	return ctree.Sym{Kind: ctree.SymMethod, Name: attr, Owner: owner, Ord: ord, Overload: accessorName(attr, ord)}
}

// accessorName is the identity of the def of ordinal ord of property attr: the name with its ordinal.
func accessorName(attr string, ord uint32) string { return attr + "@" + strconv.Itoa(int(ord)) }

// accessorByName is the def accessorName names on class c: the accessor of that name and ordinal; nil for a name
// of no accessor.
func (u *unit) accessorByName(c *class, name string) *Node {
	i := strings.LastIndex(name, "@")
	if c == nil || i < 0 {
		return nil
	}
	ord, err := strconv.Atoi(name[i+1:])
	if err != nil {
		return nil
	}
	for _, b := range c.node.List("body") {
		if (b.C == "FunctionDef" || b.C == "AsyncFunctionDef") && b.Str("name") == name[:i] && int(u.defOrd[b]) == ord &&
			accessorOf(b, name[:i]) != accessorNone {
			return b
		}
	}
	return nil
}

// accessorCall is a call of the accessor of kind of property attr on v, a value of class cls, handed args; ok false
// when the class's property has no one def of that part.
func (x *fn) accessorCall(at ctree.Site, v *Node, cls, attr string, kind accessorKind, args ...*ctree.Expr) (*ctree.Expr, bool) {
	owner, def, ok := x.u.propertyAccessor(cls, attr, kind)
	if !ok {
		return nil, false
	}
	return x.u.inherited(cls, owner, &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknownType(), Recv: x.expr(v),
		Sym: x.u.accessorSym(owner, attr, def), Args: args}), true
}

// propertyOf is the class of target's value and target's attribute when target is a property of a value of a fixed
// class; ok false for any other target.
func (x *fn) propertyOf(target *Node) (v *Node, cls, attr string, ok bool) {
	if target.C != "Attribute" {
		return nil, "", "", false
	}
	v, attr = target.Node("value"), target.Str("attr")
	cls = x.classOf(v)
	return v, cls, attr, cls != "" && x.u.isProperty(cls, attr)
}

// propertyWrite is target = value (op= with op set) when target is a property of a value of a fixed class: a call of
// the property's setter on the value, handed the value (for op=, the getter's value op the value). ok false for any
// other target, or a property without its setter (or, for op=, its getter).
func (x *fn) propertyWrite(n, target, value *Node, op model.OperatorKind) (*ctree.Stmt, bool) {
	v, cls, attr, ok := x.propertyOf(target)
	if !ok {
		return nil, false
	}
	at := site(n)
	var arg *ctree.Expr
	if op != model.OperatorInvalid {
		read, ok := x.accessorCall(site(target), v, cls, attr, accessorGetter) // read first, then the value
		if !ok {
			return nil, false
		}
		arg = &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: unknownType(), Op: op, X: read, Y: x.expr(value)}
	} else {
		arg = x.expr(value)
	}
	call, ok := x.accessorCall(at, v, cls, attr, accessorSetter, arg)
	if !ok {
		return nil, false
	}
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: call}, true
}

// propertyDelete is del target when target is a property of a value of a fixed class with a deleter: a call of
// the deleter on the value. ok false for any other target.
func (x *fn) propertyDelete(target *Node) (*ctree.Stmt, bool) {
	v, cls, attr, ok := x.propertyOf(target)
	if !ok {
		return nil, false
	}
	call, ok := x.accessorCall(site(target), v, cls, attr, accessorDeleter)
	if !ok {
		return nil, false
	}
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(target), X: call}, true
}
