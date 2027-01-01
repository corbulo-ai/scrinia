package golang

import (
	"go/ast"
	"go/types"
	"reflect"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/imports"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a call that prints or encodes by reflection runs of the values it is given (model.Prints), read of their types as the compiler knows them.
// fmt (print.go: handleMethods, printValue) asks a value for Format, then Error, then String, and GoString for %#v; where it has none of them, it goes
// into fields, elements and keys, through a pointer only at the top, and calls nothing of a field that is not exported. encoding/json (encode.go) asks
// for MarshalJSON, then MarshalText, and goes through every pointer. log prints as fmt does; log/slog asks for LogValue and then prints or encodes, as
// its handler has it. A template calls the methods that its text names, and prints the rest as fmt does.

// printedCall notes what call v, written c, prints.
func (f *fn) printedCall(c *ast.CallExpr, v model.ValIx) {
	fun := unparen(c.Fun)
	var callee *types.Func
	if id := nameIdent(instantiated(fun)); id != nil {
		callee, _ = f.t.info.Uses[id].(*types.Func)
	} else if se, ok := fun.(*ast.SelectorExpr); ok {
		callee, _ = f.t.info.Uses[se.Sel].(*types.Func)
	}
	if callee == nil || callee.Pkg() == nil {
		return
	}
	name := callee.Pkg().Path() + "."
	if r := callee.Signature().Recv(); r != nil {
		t := r.Type()
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := types.Unalias(t).(*types.Named); ok {
			name += n.Obj().Name() + "."
		}
	}
	p, ok := imports.Printers[name+callee.Name()]
	if !ok {
		return
	}
	w := &printWalk{f: f, call: v, how: p.How, seen: map[printedAt]bool{}}
	for i := p.From; i < len(c.Args); i++ {
		if tup := f.tupleArg(c); tup != nil {
			for j := p.From; j < tup.Len(); j++ {
				w.value(tup.At(j).Type(), true, false)
			}
			break
		}
		if tv, ok := f.t.info.Types[unparen(c.Args[i])]; ok && tv.IsNil() {
			continue
		}
		t := f.t.info.TypeOf(c.Args[i])
		if s, ok := under(t).(*types.Slice); ok && c.Ellipsis.IsValid() && i == len(c.Args)-1 {
			t = s.Elem() // each element is one argument
		}
		w.value(t, true, false)
	}
}

// printedAt is a type met in a place where it is printed in one way.
type printedAt struct {
	t              types.Type
	top, addressed bool
}

type printWalk struct {
	f    *fn
	call model.ValIx
	how  imports.Printing
	seen map[printedAt]bool
}

// open notes that what is called of a value of type t is not known.
func (w *printWalk) open(t types.Type) {
	w.f.b.Ops().AddPrint(w.call, model.NoSym, w.f.typ(t))
}

// value walks a value of type t. top: it is an argument itself. addressed: it is behind a pointer, so that encoding/json calls the methods of its
// pointer too.
func (w *printWalk) value(t types.Type, top, addressed bool) {
	if t == nil || isInvalid(t) {
		w.open(types.Typ[types.Invalid])
		return
	}
	t = types.Unalias(t)
	at := printedAt{t, top, addressed}
	if w.seen[at] {
		return
	}
	w.seen[at] = true
	if _, param := t.(*types.TypeParam); param || types.IsInterface(t) {
		w.open(t)
		return
	}
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "log/slog" && (n.Obj().Name() == "Attr" || n.Obj().Name() == "Value") {
		w.open(t) // it keeps what it was made of where no field shows it
		return
	}
	goesOn := w.called(t, addressed)
	if !goesOn {
		return
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		if top || w.how != imports.PrintsAsFmt && w.how != imports.PrintsAsTemplate {
			w.value(u.Elem(), false, true)
		}
	case *types.Slice:
		w.value(u.Elem(), false, true)
	case *types.Array:
		w.value(u.Elem(), false, addressed)
	case *types.Map:
		w.value(u.Key(), false, false)
		w.value(u.Elem(), false, false)
	case *types.Struct:
		for i := range u.NumFields() {
			if v := u.Field(i); v.Exported() && !(w.how == imports.PrintsAsJSON && reflect.StructTag(u.Tag(i)).Get("json") == "-") || w.how&(imports.PrintsAsJSON|imports.PrintsAsSlog) != 0 && v.Embedded() {
				w.value(v.Type(), false, addressed)
			}
		}
	}
}

// called notes the methods that are called of a value of type t itself; on reports whether what it holds is printed too.
func (w *printWalk) called(t types.Type, addressed bool) (on bool) {
	fmtStops, jsonStops := false, false
	if w.how == imports.PrintsAsTemplate && w.hasOwnMethod(t) {
		w.open(t) // the text of the template names what it calls
	}
	if w.how == imports.PrintsAsSlog && w.method(t, addressed, "LogValue") {
		w.open(t) // what it gives is printed then
		return false
	}
	if w.how != imports.PrintsAsJSON {
		fmtStops = w.method(t, false, "Format") || w.method(t, false, "Error") || w.method(t, false, "String")
		if !fmtStops {
			w.method(t, false, "GoString") // for %#v alone: otherwise it goes on
		}
	}
	if w.how&(imports.PrintsAsJSON|imports.PrintsAsSlog) != 0 {
		jsonStops = w.method(t, addressed, "MarshalJSON") || w.method(t, addressed, "MarshalText")
	}
	switch w.how {
	case imports.PrintsAsJSON:
		return !jsonStops
	case imports.PrintsAsSlog:
		return !jsonStops || !fmtStops
	case imports.PrintsAsFmt, imports.PrintsAsTemplate:
	}
	return !fmtStops
}

// printForms are the forms the methods must have to be called: their parameters and results.
var printForms = map[string]string{"Format": "func(fmt.State, rune)", "Error": "func() string", "String": "func() string", "GoString": "func() string",
	"MarshalJSON": "func() ([]byte, error)", "MarshalText": "func() ([]byte, error)", "LogValue": "func() log/slog.Value"}

// method reports whether a value of type t has the method called name, and notes it where it is the program's: one that an embedded interface gives is
// not known.
func (w *printWalk) method(t types.Type, addressed bool, name string) bool {
	set := types.NewMethodSet(t)
	sel := set.Lookup(nil, name)
	if _, pointer := t.Underlying().(*types.Pointer); sel == nil && addressed && !pointer {
		sel = types.NewMethodSet(types.NewPointer(t)).Lookup(nil, name)
	}
	if sel == nil {
		return false
	}
	m, ok := sel.Obj().(*types.Func)
	if !ok || formOf(m.Signature()) != printForms[name] {
		return false
	}
	if types.IsInterface(m.Signature().Recv().Type()) {
		w.open(m.Signature().Recv().Type())
		return true
	}
	if w.f.t.repoPackages()[m.Pkg().Path()] {
		w.f.b.Ops().AddPrint(w.call, w.f.b.Sym(w.f.t.objSym(m.Origin())), w.f.typ(t))
	}
	return true
}

// hasOwnMethod reports whether a value of type t has an exported method of the program.
func (w *printWalk) hasOwnMethod(t types.Type) bool {
	set := types.NewMethodSet(t)
	for i := range set.Len() {
		if m := set.At(i).Obj(); m.Exported() && m.Pkg() != nil && w.f.t.repoPackages()[m.Pkg().Path()] {
			return true
		}
	}
	return false
}

// formOf is the form of a signature without the names of its parameters.
func formOf(s *types.Signature) string {
	part := func(t *types.Tuple) string {
		var out []string
		for i := range t.Len() {
			out = append(out, strings.ReplaceAll(types.TypeString(types.Unalias(t.At(i).Type()), nil), "uint8", "byte"))
		}
		return strings.Join(out, ", ")
	}
	r := part(s.Results())
	if s.Results().Len() > 1 {
		r = "(" + r + ")"
	}
	return strings.TrimSpace("func(" + strings.ReplaceAll(part(s.Params()), "int32", "rune") + ") " + r)
}
