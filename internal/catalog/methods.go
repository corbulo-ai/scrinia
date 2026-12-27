package catalog

import (
	"errors"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// MethodForm is how a registration names the methods of its handler's type that the framework calls.
type MethodForm uint8

// Method forms.
const (
	MethodsInvalid MethodForm = iota // zero value; never in a rule
	// MethodsPrefix: by reflection, every method of the handler's method set whose name starts with Prefix (testify's
	// suite.Run runs the suite's Test methods).
	MethodsPrefix
	// MethodsShape: by reflection, every exported method of the handler's method set whose signature has Shape
	// (net/rpc's Register serves the methods of the args/reply shape).
	MethodsShape
	// MethodsNamed: the library interface methods in Calls, each called through its interface on the handler (cron
	// calls a Job's Run; a module manager calls BeginBlock on the modules that have it).
	MethodsNamed
	// MethodsExported: by reflection, every exported method of the handler's method set (Temporal's RegisterActivity
	// given a struct registers each of its exported methods as an activity).
	MethodsExported
	// MethodsNames: by reflection, the methods of the handler's class named one of Names, the class's own or one it
	// inherits through its bases (Django's View.dispatch calls getattr(self, request.method.lower())): a method of a
	// base the run does not read (a library class) is not listed, and the registration is Open there.
	MethodsNames
)

// KeyForm is the key each method a registration names is registered under.
type KeyForm uint8

// Key forms.
const (
	KeyRule KeyForm = iota // the wiring's own Path (none when it names no path): every method under one key
	// KeyType: the constant at Path, else the handler type's declared name — the service the methods are served under
	// (net/rpc's key "Type.Method" is this, ".", the method's declared name: the item's callable names it)
	KeyType
)

// MethodFilter selects the methods of a registered object's type that a framework calls, each an entry of the
// wiring's kind. Which methods a type has is link's (its method sets); the filter never matches by name across types.
type MethodFilter struct {
	Form   MethodForm
	Prefix string            `json:",omitempty"` // MethodsPrefix
	Shape  model.MethodShape `json:",omitempty"` // MethodsShape: the shape every selected method's signature has
	// Calls, for MethodsNamed: the interface methods the framework calls on the handler, each as declared (Pkg, Recv
	// the interface, Name the method)
	Calls []Callee `json:",omitempty"`
	// Names, for MethodsNames: the method names the framework calls, each looked up on the handler's class
	Names []string `json:",omitempty"`
	Key   KeyForm  `json:",omitempty"`
}

// Reflective reports whether the framework finds the methods by reflection (no call in code names them).
func (f MethodFilter) Reflective() bool {
	return f.Form == MethodsPrefix || f.Form == MethodsShape || f.Form == MethodsExported || f.Form == MethodsNames
}

// validMethods checks a registration's method filter: a defined form with its own fields only, on a registration
// with a handler.
func validMethods(w Wiring) error {
	f := w.Methods
	if f == nil {
		return nil
	}
	switch {
	case w.Kind != WireRegister && (w.Kind != WireRoute || !w.Held) && (w.Kind != WireUse || w.Scope != UseDecorated) || w.Handler == nil:
		return errors.New("a method filter names the methods of a registration's, a held route's or a decorator middleware's handler")
	case w.Kind == WireUse && f.Form != MethodsNames:
		return errors.New("a decorator middleware's methods are named")
	case w.Kind == WireRoute && (f.Form != MethodsNames || w.Method != model.MethodInvalid || w.MethodArg != nil):
		return errors.New("a held route's methods are named, each the route of the request method its name names")
	case f.Form == MethodsNames && (len(f.Names) == 0 || f.Prefix != "" || f.Shape != 0 || len(f.Calls) > 0):
		return errors.New("a names filter states its names only")
	case f.Form != MethodsNames && len(f.Names) > 0:
		return errors.New("only a names filter states names")
	case f.Form == MethodsPrefix && (f.Prefix == "" || f.Shape != 0 || len(f.Calls) > 0):
		return errors.New("a prefix filter states its prefix only")
	case f.Form == MethodsShape && (f.Shape == 0 || !f.Shape.Valid() || f.Prefix != "" || len(f.Calls) > 0):
		return errors.New("a shape filter states a defined shape only")
	case f.Form == MethodsNamed && (len(f.Calls) == 0 || f.Prefix != "" || f.Shape != 0):
		return errors.New("a named filter states the interface methods called and nothing else")
	case f.Form == MethodsExported && (f.Prefix != "" || f.Shape != 0 || len(f.Calls) > 0):
		return errors.New("an exported filter states nothing else")
	case f.Form == MethodsInvalid || f.Form > MethodsNames:
		return errors.New("undefined method form")
	case f.Key > KeyType:
		return errors.New("undefined key form")
	}
	for _, m := range f.Calls {
		if m.Pkg == "" || m.Recv == "" || m.Name == "" {
			return errors.New("a named filter's method names its package, interface and name")
		}
	}
	return nil
}
