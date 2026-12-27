package cfamily

import (
	"path"
	"strings"
)

// testFramework is a test framework's macros that define a test, and the file name part that identifies the header
// defining them (the framework's own, wherever it is installed or vendored).
type testFramework struct {
	header string
	macros map[string]bool
	body   string // the name of the function holding the test's body ("": the one function the macro defines)
}

// testFrameworks are the C++ test frameworks whose tests are entries: googletest's TEST family defines a class whose
// TestBody holds the test; Catch2's and doctest's TEST_CASE family define one function holding it.
var testFrameworks = []testFramework{
	{header: "gtest", body: "TestBody", macros: map[string]bool{"TEST": true, "TEST_F": true, "TEST_P": true, "TYPED_TEST": true,
		"TYPED_TEST_P": true}},
	{header: "catch", macros: map[string]bool{"TEST_CASE": true, "SCENARIO": true, "TEST_CASE_METHOD": true,
		"TEMPLATE_TEST_CASE": true, "TEMPLATE_PRODUCT_TEST_CASE": true}},
	{header: "doctest", macros: map[string]bool{"TEST_CASE": true, "SCENARIO": true, "TEST_CASE_FIXTURE": true,
		"TEST_CASE_TEMPLATE": true}},
}

// testRunner is a C test framework's runner function: a call of it whose argument Arg is a function registers that
// function as a test the runner calls. Unity's RUN_TEST(fn) expands to UnityDefaultTestRun(fn, "fn", line), the
// function its header unity_internals.h declares and unity.c defines (Unity 2.x src/): clang names the callee by the
// file of the declaration it resolved, either.
type testRunner struct {
	files map[string]bool
	name  string
	arg   int
}

var testRunners = []testRunner{{files: map[string]bool{"unity_internals.h": true, "unity.c": true}, name: "UnityDefaultTestRun", arg: 0}}

// registeredTests are the USRs of the functions a test framework's runner call registers in the bodies of decls
// (testRunners): the callee is the framework's function, by its name and the header declaring it, and the argument
// names a function.
func registeredTests(decls []*Decl) map[string]bool {
	out := map[string]bool{}
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		if callClass[n.C] && n.Callee != nil {
			for _, r := range testRunners {
				if n.Callee.Name == r.name && r.files[path.Base(n.Callee.File)] && len(n.N) > r.arg+1 {
					if f := functionNamed(n.N[r.arg+1]); f != nil {
						out[f.USR] = true
					}
				}
			}
		}
		for _, k := range n.N {
			walk(k)
		}
		for _, k := range []*Node{n.Init, n.CondVar, n.Cond, n.Then, n.Else, n.Inc, n.Body, n.Value, n.RHS} {
			walk(k)
		}
	}
	for _, d := range decls {
		walk(d.Body)
		for _, m := range d.Methods {
			walk(m.Body)
		}
	}
	return out
}

// functionNamed is the function an argument names (through the implicit decay to a pointer and parentheses), or nil.
func functionNamed(n *Node) *Ref {
	for n != nil {
		if n.Ref != nil && n.Ref.Kind == "Function" {
			return n.Ref
		}
		if len(n.N) != 1 {
			return nil
		}
		n = n.N[0]
	}
	return nil
}

// testMacro reports a function defined by a test framework's test macro (the macro the source wrote, defined by the
// framework's header): its body is a test the framework's runner calls.
func testMacro(d *Decl) bool {
	if d.Macro == "" {
		return false
	}
	for _, f := range testFrameworks {
		if f.macros[d.Macro] && strings.Contains(strings.ToLower(d.MacroFile), f.header) && (f.body == "" || d.Self.Name == f.body) {
			return true
		}
	}
	return false
}
