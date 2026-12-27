package java

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// theTable is the construct table, built once: rows are read by number wherever a node is translated.
var theTable = sync.OnceValues(newTable)

// tableRow is kind k's row (0 when the table could not be built, which New reports first).
func tableRow(k string) uint16 {
	t, err := theTable()
	if err != nil {
		return 0
	}
	return t.row(k)
}

func jsonString(raw string, out *string) error { return json.Unmarshal([]byte(raw), out) }

// primitives are Java's primitive types as the kit's basics.
var primitives = map[string]*ctree.TypeRef{
	"boolean": ctree.Basic(model.BasicBool, 0),
	"byte":    ctree.Basic(model.BasicInt, 8),
	"short":   ctree.Basic(model.BasicInt, 16),
	"int":     ctree.Basic(model.BasicInt, 32),
	"long":    ctree.Basic(model.BasicInt, 64),
	"char":    ctree.Basic(model.BasicUint, 16),
	"float":   ctree.Basic(model.BasicFloat, 32),
	"double":  ctree.Basic(model.BasicFloat, 64),
	"void":    ctree.Void(),
	"null":    ctree.Basic(model.BasicUntypedNil, 0),
}

// integral reports a primitive whose division by zero throws (ArithmeticException): integer arithmetic.
func integral(p string) bool {
	return p == "byte" || p == "short" || p == "int" || p == "long" || p == "char"
}

// boxes are the boxed classes of the primitives (java.lang), whose unboxing throws on null.
var boxes = map[string]string{"java.lang.Boolean": "boolean", "java.lang.Byte": "byte", "java.lang.Short": "short",
	"java.lang.Integer": "int", "java.lang.Long": "long", "java.lang.Character": "char", "java.lang.Float": "float",
	"java.lang.Double": "double"}

// typeRef is the kit's term for type row i. A class value is a reference to its object (a pointer to the named
// type); String is the kit's string; an array is a growable sequence held by reference; a type variable is its
// erased bound; a type javac could not find is not established (MissingDependency).
func (ft *fileTr) typeRef(i int) *ctree.TypeRef { return typeRefOf(ft.d, i) }

// typeRefOf follows only rows earlier than i (doc.check), so it ends.
func typeRefOf(d *doc, i int) *ctree.TypeRef {
	t := d.typ(i)
	if t == nil {
		return ctree.Unknown(model.ReasonMissingType)
	}
	switch {
	case t.P != "":
		if p := primitives[t.P]; p != nil {
			return p
		}
	case t.Arr != 0:
		return ctree.SliceOf(typeRefOf(d, t.Arr))
	case t.C != 0:
		r := d.ref(t.C)
		if r.Bin == "java.lang.String" {
			return ctree.Basic(model.BasicString, 0)
		}
		if r.Origin == "source" {
			return ctree.PointerTo(ctree.Named(r.Bin))
		}
		return ctree.PointerTo(ctree.LibraryNamed(libPkg(r.Pkg), libOwner(r)))
	case t.Var != "", t.Wild != "":
		if t.Bound != 0 {
			return typeRefOf(d, t.Bound)
		}
		return ctree.PointerTo(ctree.LibraryNamed(libPkg("java.lang"), "Object"))
	case len(t.And) > 0:
		return typeRefOf(d, t.And[0]) // an intersection's first type: its class or first interface
	case len(t.Or) > 0:
		return typeRefOf(d, t.Or[0])
	case t.Err != "":
		return ctree.Unknown(model.ReasonMissingDependency)
	}
	return ctree.Unknown(model.ReasonUnsupportedConstruct)
}

// primitiveOf is the primitive type row i names ("" for any other type).
func (d *doc) primitiveOf(i int) string {
	if t := d.typ(i); t != nil {
		return t.P
	}
	return ""
}

// classOf is the reference row of the class type row i names (nil for any other type).
func (d *doc) classOf(i int) *Ref {
	if t := d.typ(i); t != nil && t.C != 0 {
		return d.ref(t.C)
	}
	return nil
}

// unboxedOf is the primitive a boxed class of type row i holds ("" for any other type).
func (d *doc) unboxedOf(i int) string {
	if r := d.classOf(i); r != nil {
		return boxes[r.Bin]
	}
	return ""
}

// annotationName is an annotation's qualified name: its type's when javac resolved it, else the name as written
// qualified by the file's import of it, or by the file's package when no import names it.
func (ft *fileTr) annotationName(a Ann) string { return ft.d.annotationName(a) }

func (d *doc) annotationName(a Ann) string {
	if r := d.classOf(a.T); r != nil && r.Q != "" {
		return r.Q
	}
	w := a.Written
	if strings.Contains(w, ".") {
		return w
	}
	for _, im := range d.File.Imports {
		if !im.Static && strings.HasSuffix(im.Name, "."+w) {
			return im.Name
		}
	}
	if d.File.Pkg != "" {
		return d.File.Pkg + "." + w
	}
	return w
}

// generators are the annotations whose processor declares members javac, running none, does not see: Lombok's
// accessors, constructors, builders, withers, equals/hashCode/toString, delegates and loggers.
var generators = map[string]bool{
	"lombok.Getter": true, "lombok.Setter": true, "lombok.Data": true, "lombok.Value": true, "lombok.Builder": true,
	"lombok.experimental.SuperBuilder": true, "lombok.AllArgsConstructor": true, "lombok.NoArgsConstructor": true,
	"lombok.RequiredArgsConstructor": true, "lombok.With": true, "lombok.experimental.Wither": true,
	"lombok.ToString": true, "lombok.EqualsAndHashCode": true, "lombok.experimental.Delegate": true,
	"lombok.Delegate": true, "lombok.extern.slf4j.Slf4j": true, "lombok.extern.slf4j.XSlf4j": true,
	"lombok.extern.log4j.Log4j": true, "lombok.extern.log4j.Log4j2": true, "lombok.extern.java.Log": true,
	"lombok.extern.apachecommons.CommonsLog": true, "lombok.extern.jbosslog.JBossLog": true, "lombok.extern.flogger.Flogger": true,
	"lombok.CustomLog": true,
}

// generates reports whether annotations as name one whose processor declares members (generators).
func (d *doc) generates(as []Ann) bool {
	for _, a := range as {
		if generators[d.annotationName(a)] {
			return true
		}
	}
	return false
}

// decorators are a declaration's annotations as the kit's decorators: each named by its qualified type. An
// annotation is read, never run (the framework that reads it is code the index does not hold), so no body applies
// it and it names no call.
func (ft *fileTr) decorators(as []Ann) []ctree.Decorator {
	var out []ctree.Decorator
	for _, a := range as {
		q := ft.annotationName(a)
		dot := strings.LastIndexByte(q, '.')
		sym := ctree.Sym{Kind: ctree.SymInvalid}
		if r := ft.d.classOf(a.T); r != nil && r.Origin == "source" {
			sym = ctree.Sym{Kind: ctree.SymFunction, Name: r.Bin}
		} else if dot > 0 {
			sym = ctree.Sym{Kind: ctree.SymFunction, Pkg: libPkg(q[:dot]), Name: q[dot+1:]}
		}
		out = append(out, ctree.Decorator{Key: "@" + a.Written, Site: ctree.Site{Start: a.S, End: a.E}, Sym: sym})
	}
	return out
}

// testAnnotations are the annotations of the methods a test runner calls: JUnit 4's and 5's tests and their
// lifecycle methods, TestNG's.
var testAnnotations = map[string]bool{
	"org.junit.Test": true, "org.junit.Before": true, "org.junit.After": true, "org.junit.BeforeClass": true,
	"org.junit.AfterClass":       true,
	"org.junit.jupiter.api.Test": true, "org.junit.jupiter.api.RepeatedTest": true,
	"org.junit.jupiter.api.TestFactory": true, "org.junit.jupiter.api.TestTemplate": true,
	"org.junit.jupiter.params.ParameterizedTest": true, "org.junit.jupiter.api.BeforeEach": true,
	"org.junit.jupiter.api.AfterEach": true, "org.junit.jupiter.api.BeforeAll": true, "org.junit.jupiter.api.AfterAll": true,
	"org.testng.annotations.Test": true, "org.testng.annotations.BeforeMethod": true,
	"org.testng.annotations.AfterMethod": true, "org.testng.annotations.BeforeClass": true,
	"org.testng.annotations.AfterClass": true,
}

// role is a method's role: a program's main (public static void main(String[])), a test or test lifecycle method
// by its annotation's qualified name.
func (ft *fileTr) role(m *Member, static bool) model.CallableRole {
	for _, a := range m.Anns {
		if testAnnotations[ft.annotationName(a)] {
			return model.RoleTestEntry
		}
	}
	if m.Name == "main" && static && has(m.Mods, "public") && len(m.Params) == 1 && ft.d.primitiveOf(m.Result) == "void" {
		if t := ft.d.typ(m.Params[0].T); t != nil && t.Arr != 0 {
			if r := ft.d.classOf(t.Arr); r != nil && r.Bin == "java.lang.String" {
				return model.RoleMain
			}
		}
	}
	return model.RoleNone
}
