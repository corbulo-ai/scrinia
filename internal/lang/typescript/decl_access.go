package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A declaration's visibility (model.Visibilities) by TypeScript's and JavaScript's rules: a class
// member's as its accessibility modifier or #name states it; a declaration of the module or a namespace Public when
// exported (by its export modifier, an export clause, export = or a CommonJS export), else Private (its module's or
// namespace's own); an interface's members Public; an ambient module Public. A local declaration, a function value
// that is no binding's (an argument, an object literal's member, one inside a function) and a class expression have
// none.

// memberVisibility is a class member's visibility: private, or a #name (the run time's own private name), Private;
// protected Internal (the class and its subclasses); public, written or not, Public.
func (w *declWalker) memberVisibility(m nid) model.Visibility {
	s := w.s
	if strings.HasPrefix(s.text(memberName(s, m)), "#") {
		return model.VisibilityPrivate
	}
	return accessibility(s, s.firstOfKind(m, "accessibility_modifier"))
}

// accessibility is the visibility an accessibility modifier states (noNode: none written, public).
func accessibility(s *syntax, am nid) model.Visibility {
	if am == noNode {
		return model.VisibilityPublic
	}
	switch s.text(am) {
	case "private":
		return model.VisibilityPrivate
	case "protected":
		return model.VisibilityInternal
	}
	return model.VisibilityPublic
}

// bindingLevel reports a context whose expressions the module's top level evaluates as a binding's value: the
// module's own (no owner) or a namespace's, not a function body's, a class's or an object literal's.
func (w *declWalker) bindingLevel(c ctx) bool {
	if c.callable >= 0 && model.CallableKind(w.decls[c.callable].sub) != model.CallablePackageInit {
		return false
	}
	if c.parent < 0 {
		return c.owner == ""
	}
	return w.decls[c.parent].kind == model.DeclNamespace
}

// moduleVis is the visibility of a declaration under c whose parent declaration is parent: of the module (parent
// -1) or a namespace, exported (or a member of an ambient context) Public, else Private; of a callable or a class
// (a local declaration, a class expression's value) none.
func (w *declWalker) moduleVis(parent int, c ctx) model.Visibility {
	if parent >= 0 && w.decls[parent].kind != model.DeclNamespace {
		return model.VisibilityInvalid
	}
	if exportFlag(c) != 0 {
		return model.VisibilityPublic
	}
	return model.VisibilityPrivate
}

// exportVis makes a declaration of the module that an export clause, export = or a CommonJS export exports visible
// to every module (Public); one with no visibility of its own (a local) keeps none.
func (d *declIR) exportVis() {
	if d.vis == model.VisibilityPrivate {
		d.vis = model.VisibilityPublic
	}
}
