package golang

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// printedBody is callable name's body in the canonical notation (translate.PrintBody).
func printedBody(t *testing.T, tr *translated, name string) string {
	t.Helper()
	b, ok := tr.bodies[name]
	require.True(t, ok, "no body %s", name)
	var buf bytes.Buffer
	require.NoError(t, translate.PrintBody(&buf, b))
	return buf.String()
}

// declLine is the line of file path's printed declarations that declares name with the given kind ("d<n> <kind> name ...").
func declLine(t *testing.T, tr *translated, path, kind, name string) string {
	t.Helper()
	f, ok := tr.files[path]
	require.True(t, ok, "no fragment %s", path)
	var buf bytes.Buffer
	require.NoError(t, translate.PrintFile(&buf, f))
	for _, l := range strings.Split(buf.String(), "\n") {
		if fs := strings.Fields(l); len(fs) >= 3 && fs[1] == kind && fs[2] == name {
			return l
		}
	}
	t.Fatalf("no %s %s in\n%s", kind, name, buf.String())
	return ""
}

// blockText is the printed block bN of a printed body: its first line ("bN: ...") and the indented lines after it.
func blockText(body string, n string) string {
	var out []string
	in := false
	for _, l := range strings.Split(body, "\n") {
		switch {
		case strings.HasPrefix(l, n+": "):
			in = true
		case in && !strings.HasPrefix(l, "    "):
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// (//go:embed): "the variable's content before any write is the checkout files the patterns match ...
// The variable never gets a zero-value initialisation." s is embedded from x.txt; n is a plain variable (control),
// whose initialisation is its zero value. C02-golang-F3.
func TestEmbeddedVariableGetsNoZeroValue(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"x.txt":  "hello\n",
		"p.go":   "package p\n\nimport _ \"embed\"\n\n//go:embed x.txt\nvar s string\n\nvar n int\n",
	})
	init := printedBody(t, tr, "init:p.go")
	require.Contains(t, init, "Zero : int\n    GlobalWrite.Copy p.n", "control: n starts at its zero value")
	require.NotContains(t, init, "Zero : string", "s is the content of x.txt, never the empty string:\n%s", init)
}

// (//go:linkname): "A declaration that a directive may bind from elsewhere (the one-word
// `//go:linkname name`) is DeclOutside: its callers are Open." oneword is so marked; push is pushed to another
// package's name by the two-word form on a function with a body, so code elsewhere calls it too. plain (control)
// is unexported with no directive: not Outside. C02-golang-F4.
func TestLinknameBoundDeclarationsAreOutside(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go": "package p\n\nimport _ \"unsafe\"\n\n//go:linkname push example.com/other.pulled\nfunc push() int { return 1 }\n\n" +
			"//go:linkname oneword\nfunc oneword() int { return 2 }\n\nfunc plain() int { return 3 }\n",
	})
	require.NotContains(t, declLine(t, tr, "p.go", "Callable.Function", "plain"), "Outside", "control")
	require.Contains(t, declLine(t, tr, "p.go", "Callable.Function", "oneword"), "Outside", "one-word linkname")
	require.Contains(t, declLine(t, tr, "p.go", "Callable.Function", "push"), "Outside", "push linkname with a body")
}

// loopSource has a three-clause loop whose variable a closure captures.
const loopSource = "package p\n\nfunc F() []func() int {\n\tvar fs []func() int\n\tfor i := 0; i < 3; i++ {\n" +
	"\t\tfs = append(fs, func() int { return i })\n\t}\n\treturn fs\n}\n"

// "A missing `go` directive means go1.16 ... Loop variables are per-iteration from go1.22". Under
// go1.16 F's closures all capture the one i, declared once before the loop: exactly F at go 1.21 (control), whose
// body has one local i and no per-iteration copy. C02-golang-F5.
func TestMissingGoDirectiveIsGo116(t *testing.T) {
	go121 := printedBody(t, translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.21\n", "p.go": loopSource}), "F")
	require.Contains(t, go121, "locals: L0 fs []func() int var · L1 i int var [Captured]\n", "control: one shared i at go1.21")
	none := printedBody(t, translateAll(t, map[string]string{"go.mod": "module p\n", "p.go": loopSource}), "F")
	require.Equal(t, go121, none, "a go.mod without a go directive is go1.16: pre-1.22 loop variables")
}

// "Loop variables are per-iteration from go1.22, per file version". At go 1.21 a range loop's x is one
// variable for the whole loop: declared before the loop head and assigned each iteration, so the closures share it
// (the three-clause loop of the same version, control, declares i in the entry block b0). C02-golang-F6 (range half).
func TestRangeVariableBeforeGo122IsShared(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.21\n",
		"p.go": loopSource + "\nfunc G(xs []int) []func() int {\n\tvar fs []func() int\n\tfor _, x := range xs {\n" +
			"\t\tfs = append(fs, func() int { return x })\n\t}\n\treturn fs\n}\n",
	})
	require.Contains(t, blockText(printedBody(t, tr, "F"), "b0"), "Define.Copy L1", "control: i is declared once, before the loop")
	g := printedBody(t, tr, "G")
	require.Contains(t, g, "L2 x int var [Captured]")
	require.Contains(t, blockText(g, "b0"), "L2", "x is declared once, before the loop, at go1.21:\n%s", g)
}

// From go1.22 each iteration has its own i even when only an implicit address escapes: i.M with a pointer
// receiver takes &i, so each method value binds that iteration's i. The explicit &i of G (control) gets a
// per-iteration copy (a second local i); F must get one too. C02-golang-F6 (escape half).
func TestLoopVariableEscapingByImplicitAddressIsPerIteration(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go": "package p\n\ntype T struct{ n int }\n\nfunc (t *T) M() int { return t.n }\n\n" +
			"func F() []func() int {\n\tvar fs []func() int\n\tfor i := (T{}); i.n < 3; i.n++ {\n\t\tfs = append(fs, i.M)\n\t}\n\treturn fs\n}\n\n" +
			"func G() []*T {\n\tvar ps []*T\n\tfor i := (T{}); i.n < 3; i.n++ {\n\t\tps = append(ps, &i)\n\t}\n\treturn ps\n}\n",
	})
	require.Contains(t, printedBody(t, tr, "G"), "L1 i p.T var [AddressTaken] · L2 i p.T var [AddressTaken]", "control: explicit &i")
	f := printedBody(t, tr, "F")
	require.Contains(t, f, "L2 i p.T", "i.M takes &i: a per-iteration i:\n%s", f)
}

// A composite literal naming a field T does not have (a type error) writes no field: the type checker resolves
// Nope to nothing, so an exact write of T's first field A is a fact the source does not state. The keyed literal
// T{B: v} (control) writes B. C02-golang-F18.
func TestUnknownCompositeKeyWritesNoField(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go":   "package p\n\ntype T struct{ A, B int }\n\nfunc F(v int) T { return T{Nope: v} }\n\nfunc G(v int) T { return T{B: v} }\n",
	})
	require.Contains(t, printedBody(t, tr, "G"), "FieldWrite.Copy v1 p.T.B v2", "control")
	f := printedBody(t, tr, "F")
	require.NotContains(t, f, "FieldWrite.Copy v1 p.T.A", "Nope is no field of T:\n%s", f)
}

// A function whose translation passed the MaxOpsPerCallable fuse is stored Absent: one not-modeled record whose
// Open layers include control, and one NoReturn exit. That exit is typed exact: the store states "f never returns"
// as an exact fact although nothing proved it. C02-golang-F11 (stored-fact half; no reader found that derives a
// callee's never-returning from its body's exits).
func TestFuseTrippedBodyExitIsNotExact(t *testing.T) {
	saved := maxOps
	maxOps = 40
	defer func() { maxOps = saved }()
	src := "package p\n\nfunc f(x int) int {\n" + strings.Repeat("\tx = x + 1\n", 100) + "\treturn x\n}\n\nfunc h(x int) int { return x }\n"
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src})
	h := tr.bodies["h"]
	require.Equal(t, model.Prov(model.BasisTyped, model.CompletenessExact), h.Blocks.Prov[0], "control: h's return is typed exact")
	f := tr.bodies["f"]
	require.Equal(t, []model.ExitKind{model.ExitNoReturn}, f.Blocks.Exit)
	require.NotEqual(t, model.CompletenessExact, f.Blocks.Prov[0].Compl, "f's real exit is a return; the stored NoReturn is unproved")
}

// A declaration the translation drops must leave a record in the fragment (no silent loss): the second `var x` (a
// redeclaration, whose type error the unit records). Control: the first x is stored. C02-golang-F22.
func TestDroppedDeclarationsLeaveARecord(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go":   "package p\n\nvar x int\nvar x string\n",
	})
	f := tr.files["p.go"]
	var buf bytes.Buffer
	require.NoError(t, translate.PrintFile(&buf, f))
	text := buf.String()
	require.Contains(t, text, "Variable.Global x : int", "control")
	var typeErrors []string
	for _, r := range tr.recs {
		for _, e := range r.Errors {
			typeErrors = append(typeErrors, e.Message)
		}
	}
	require.NotEmpty(t, typeErrors, "the unit records the redeclaration's type error")
	require.True(t, len(f.Opaques.Kind)+len(f.Unresolveds.Name) > 0,
		"the dropped `var x string` leaves no not-modeled or unresolved record in the fragment:\n%s", text)
}

// An address taken in a call's first argument escapes whatever its sibling arguments are: at go1.21 the range
// variable x of G is one variable for the loop (Go spec, "For statements with range clause") whether register's
// second argument is a plain value (H, control) or a field selector (G); a later sibling must not undo the escape.
func TestEscapeSurvivesALaterSiblingSelector(t *testing.T) {
	src := "package p\n\ntype C struct{ N string }\n\nfunc register(p *int, n string) {}\n\n" +
		"func G(xs []int, c C) {\n\tfor _, x := range xs {\n\t\tregister(&x, c.N)\n\t}\n}\n\n" +
		"func H(xs []int, n string) {\n\tfor _, x := range xs {\n\t\tregister(&x, n)\n\t}\n}\n\n" +
		"func K(xs []int, c C) {\n\tfor _, x := range xs {\n\t\tgo func() { _ = x }()\n\t\tregister(nil, c.N)\n\t}\n}\n"
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.21\n", "p.go": src})
	h := printedBody(t, tr, "H")
	require.Contains(t, blockText(h, "b0"), "Zero : int", "control: x is declared once, before the loop:\n%s", h)
	g := printedBody(t, tr, "G")
	require.Contains(t, blockText(g, "b0"), "Zero : int", "&x escapes though c.N follows it:\n%s", g)
	k := printedBody(t, tr, "K")
	require.Contains(t, blockText(k, "b0"), "Zero : int", "a closure capture escapes though c.N follows it:\n%s", k)
}

// From go1.22 the three-clause loop's i gets a per-iteration copy when its address escapes, whatever follows the
// &i among the call's arguments (F: a field selector; G, control: a plain value).
func TestPerIterationCopySurvivesALaterSiblingSelector(t *testing.T) {
	src := "package p\n\ntype O struct{ X int }\n\nfunc reg(p *int, x int) {}\n\n" +
		"func F(n int, o O) {\n\tfor i := 0; i < n; i++ {\n\t\treg(&i, o.X)\n\t}\n}\n\n" +
		"func G(n int, x int) {\n\tfor i := 0; i < n; i++ {\n\t\treg(&i, x)\n\t}\n}\n"
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src})
	require.Equal(t, 2, strings.Count(printedBody(t, tr, "G"), " i int var"), "control: a per-iteration i")
	f := printedBody(t, tr, "F")
	require.Equal(t, 2, strings.Count(f, " i int var"), "&i escapes though o.X follows it: a per-iteration i:\n%s", f)
}

// Two closures of package-level variable initialisers each declare a local constant m of the named type Mode: two
// declarations (Go spec, "Declarations and scope": each function literal's body is its own block), so the unit
// translates and both are recorded. F's two m in one function (control) are numbered apart already.
func TestLocalConstantsOfTwoInitialiserClosuresAreTwoDeclarations(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go": "package p\n\ntype Mode int\n\nvar a = func() Mode { const m Mode = 1; return m }\n" +
			"var b = func() Mode { const m Mode = 2; return m }\n\n" +
			"func F(x bool) Mode {\n\tif x {\n\t\tconst m Mode = 3\n\t\treturn m\n\t}\n\tconst m Mode = 4\n\treturn m\n}\n",
	})
	require.Empty(t, tr.errs, "the unit translates")
	var buf bytes.Buffer
	require.NoError(t, translate.PrintFile(&buf, tr.files["p.go"]))
	text := buf.String()
	require.Equal(t, 4, strings.Count(text, "Variable.Constant m : p.Mode"), "four local constants m:\n%s", text)
}

// The same holds for local types: two initialiser closures each declaring type T, beside a package-level T.
func TestLocalTypesOfTwoInitialiserClosuresAreTwoDeclarations(t *testing.T) {
	tr := translateAll(t, map[string]string{
		"go.mod": "module p\n\ngo 1.25\n",
		"p.go": "package p\n\ntype T int\n\nvar a = func() any { type T struct{ x int }; return T{} }\n" +
			"var b = func() any { type T struct{ y int }; return T{} }\n",
	})
	require.Empty(t, tr.errs, "the unit translates")
	var buf bytes.Buffer
	require.NoError(t, translate.PrintFile(&buf, tr.files["p.go"]))
	text := buf.String()
	require.Equal(t, 3, strings.Count(text, "TypeDecl."), "three types T:\n%s", text)
}
