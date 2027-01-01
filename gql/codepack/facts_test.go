package codepack

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// factsDoc asks what a function's context states beside its code.
const factsDoc = `{ function(name: "Run") { function { name place endLine reached tested testOnly exported complexity fanOut
  recovered { result witness }
  parameters { total rows { name type hasDefault default } }
  transitiveCallers { total complete rows { name place entry } }
  kinds: transitiveCallers { groups(by: entry) { key count exact } }
  routes { total complete rows { method path place handler { name } middleware { name } middlewareComplete middlewareOpen } }
  callers { total complete rows { place owner { name place endLine } arguments { position exact binds { name } }
    guards { total complete rows { place kind when distance } } } }
  ops(op: [Call]) { total rows { place open mayPanic effect callRoles { role kind } } }
  types { total rows { name place kind inherits { total rows { name } } implements { total rows { name } } } } } } }`

func factsPackage(t *testing.T, reached, tested, testOnly, exported, recovered string) string {
	t.Helper()
	answer := fmt.Sprintf(`{"data":{"function":{"function":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9,
  "reached":%s,"tested":%s,"testOnly":%s,"exported":%s,"complexity":null,"fanOut":2,"recovered":%s,
  "parameters":{"total":2,"rows":[{"name":"s","type":"Store","hasDefault":false,"default":null},{"name":"n","type":"int","hasDefault":true,"default":null}]},
  "transitiveCallers":{"total":3,"complete":false,"rows":[{"name":"example.com/r/a.main","place":"r/main.go:3","entry":["Main"]},{"name":"example.com/r/a.mid","place":"r/a.go:15","entry":[]}]},
  "kinds":{"groups":[{"key":"","count":2,"exact":true},{"key":"Main","count":1,"exact":false}]},
  "routes":{"total":1,"complete":true,"rows":[{"method":"Get","path":"/run","place":"r/main.go:4","handler":{"name":"example.com/r/a.main"},
    "middleware":[{"name":"example.com/r/a.auth"},{"name":"example.com/r/a.log"}],"middlewareComplete":false,"middlewareOpen":["alias_unknown OutsideCode"]}]},
  "callers":{"total":2,"complete":true,"rows":[
    {"place":"r/a.go:16","owner":{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19},"arguments":[{"position":0,"exact":false,"binds":[]},{"position":1,"exact":false,"binds":[{"name":"n"},{"name":"m"}]}],
     "guards":{"total":1,"complete":true,"rows":[{"place":"r/a.go:15","kind":"Compare","when":false,"distance":0}]}},
    {"place":"r/a.go:17","owner":{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19},"arguments":[{"position":0,"exact":true,"binds":[{"name":"s"}]}],
     "guards":{"total":0,"complete":true,"rows":[]}}]},
  "ops":{"total":1,"rows":[{"place":"r/a.go:6","open":"MissingType","mayPanic":["NilDeref"],"effect":["File"],"callRoles":[{"role":"sink","kind":"file_path"}]}]},
  "types":{"total":1,"rows":[{"name":"example.com/r/a.disk","place":"r/a.go:13","kind":"Struct","inherits":{"total":0,"rows":[]},"implements":{"total":3,"rows":[{"name":"example.com/r/a.Store"}]}}]}}}}}`,
		reached, tested, testOnly, exported, recovered)
	return render(t, Input{Document: factsDoc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
}

// Yes, no and not decided each read as what they are: a null of a function's verdict-like facts is stated, never
// left to be taken for the usual value, and a false is not left out either.
func TestRender_undecidedIsStated(t *testing.T) {
	undecided := factsPackage(t, "null", "null", "null", "false", "null")
	for _, w := range []string{"reached: not decided\n", "tested: not decided\n", "testOnly: not decided\n", "exported: false\n", "complexity: not measured\n",
		"\nrecovered of a.Run: not decided\n"} {
		require.Contains(t, undecided, w)
	}
	require.NotContains(t, undecided, "no witness path decided it")
	require.Contains(t, factsPackage(t, "null", "null", "null", "false", `{"result":"Unresolved","witness":[]}`), "\nrecovered of a.Run: Unresolved (not decided)\n")
	require.Contains(t, factsPackage(t, "null", "null", "null", "false", `{"result":"Holds","witness":[],"assumedTotal":7}`), "\n  assumed: 7 calls into code outside the graph return; ask assumed { place callee } for them\n")
	no := factsPackage(t, "false", "false", "false", "false", `{"result":"Refuted","witness":[]}`)
	for _, w := range []string{"reached: false\n", "tested: false\n", "testOnly: false\n", "\nrecovered of a.Run: Refuted\n"} {
		require.Contains(t, no, w)
	}
	require.NotContains(t, no, "not decided")
	yes := factsPackage(t, "true", "true", "true", "true", `{"result":"Holds","witness":[]}`)
	for _, w := range []string{"reached: true\n", "tested: true\n", "testOnly: true\n", "exported: true\n", "\nrecovered of a.Run: Holds\n"} {
		require.Contains(t, yes, w)
	}
}

// The facts of a function's context, each where the reader needs it: the entries among its transitive callers and
// their counts by kind, a route's middleware in order with why more may run, an argument the graph binds loosely, the
// conditions of each of two calls in one caller, a call's panic, effect, role and open reason, a type's relations.
func TestRender_contextFacts(t *testing.T) {
	got := factsPackage(t, "true", "true", "false", "true", `{"result":"Holds","witness":[]}`)
	for _, w := range []string{
		"parameters: s Store, n int = (a default)\n",
		"entries whose calls reach it: 1 among the first 2 of 3 transitive callers, the list is incomplete: a.main [Main] main.go:3\n",
		"transitive callers by entry kind: Main 1 or more\n",
		"◀ route Get /run → a.main; middleware: a.auth → a.log (more may run: alias_unknown OutsideCode)\n",
		"◀ call site of a.Run\n       ◀ argument 0 binds no known parameter; argument 1 binds one of n, m\n       ◀ this call runs only when a.go:15 is false\n",
		"◀ arguments bind s\n       ◀ this call runs under no condition the answer names\n",
		" >6 │ \t\treturn s.Get(n)\n      ◀ roles: sink (file_path)\n      ◀ effect: File\n      ◀ mayPanic: NilDeref\n      ◀ open: MissingType\n",
		"◀ declaration of type a.disk (Struct), implements a.Store, 2 more\n",
	} {
		require.Contains(t, got, w)
	}
}

// longFile is a file whose one function Long spans 1-200.
func longFile() (Checkout, map[string]string) {
	var src strings.Builder
	src.WriteString("func Long() {\n")
	for l := 2; l < 200; l++ {
		fmt.Fprintf(&src, "\tx%d := %d\n", l, l)
	}
	src.WriteString("}\n")
	return Checkout{FS: fstest.MapFS{"l.go": {Data: []byte(src.String())}}, Prefix: "r/"}, map[string]string{"r/l.go": digest(src.String())}
}

// A long asked function shows the pull request's changed lines wherever they are in it, up to a whole body's lines,
// the nearest to the asked line first; asked by its name with none of it changed it shows its first lines.
func TestRender_longFunctionShowsTheChange(t *testing.T) {
	co, digests := longFile()
	at := Input{Document: `{ at(place: "r/l.go:10") { total rows { place owner { name place endLine kind } } } }`,
		Answer:   []byte(`{"data":{"at":{"total":1,"rows":[{"place":"r/l.go:10","owner":{"name":"example.com/r.Long","place":"r/l.go:1","endLine":200,"kind":"Function"}}]}}}`),
		Checkout: co, Digests: digests, Changes: &Changes{Changed: map[string][]int{"r/l.go": {150}}, Removed: map[string][]Removal{}}}
	got := render(t, at)
	require.Contains(t, got, "+ 150 │ \tx150 := 150\n")
	require.Contains(t, got, "  153 │ ")
	require.NotContains(t, got, "x154 := ")
	require.NotContains(t, got, "x100 := ")

	var all []int
	for l := 1; l <= 200; l++ {
		all = append(all, l)
	}
	at.Changes.Changed["r/l.go"] = all
	got = render(t, at)
	require.Contains(t, got, "x100 := ")
	require.NotContains(t, got, "x130 := ", "a function written whole by the change shows a body's worth of it")

	byName := Input{Document: `{ function(name: "Long") { function { name place endLine } } }`,
		Answer:   []byte(`{"data":{"function":{"function":{"name":"example.com/r.Long","place":"r/l.go:1","endLine":200}}}}`),
		Checkout: co, Digests: digests}
	got = render(t, byName)
	require.Contains(t, got, "  120 │ \tx120 := 120\n")
	require.NotContains(t, got, "x121 := ")
	byName.Changes = &Changes{Changed: map[string][]int{"r/l.go": {150}}, Removed: map[string][]Removal{}}
	got = render(t, byName)
	require.Contains(t, got, "+ 150 │ \tx150 := 150\n")
	require.NotContains(t, got, "x50 := ")
}

// The callers are shown first, the first of them whole; a condition on the way to one in no function the answer gives is
// its line alone, after them, and takes no caller's place.
func TestRender_conditionsOutsideTheCallers(t *testing.T) {
	doc := `{ function(name: "Get") { function { name place endLine callers { total complete rows { place owner { name place endLine }
  guards { total complete rows { place kind when distance calls { when call { place } } } } } } } } }`
	answer := `{"data":{"function":{"function":{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19,
  "callers":{"total":1,"complete":true,"rows":[{"place":"r/a.go:6","owner":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9},
    "guards":{"total":1,"complete":true,"rows":[{"place":"r/main.go:3","kind":"Truth","when":true,"distance":1,"calls":[{"when":true,"call":{"place":"r/main.go:4"}}]}]}}]}}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "## Who calls it, and what each caller passes\n\n### a.Run — a.go:4-9\n  4 │ func Run(s Store, n int) error {\n")
	require.Contains(t, got, "  8 │ \treturn nil\n  9 │ }\n\n### main.go — no function the answer gives holds these lines\n"+
		" >3 │ func main() {\n      ◀ condition in a caller: decides the call at main.go:4 when true (Truth), 1 call(s) up\n\n## Lists\n")
}

// A field asked by its name with its accesses' operations shows each read and each write, under the field it is of; a
// document that selects no operation counts the reads on the declaration.
func TestRender_fieldAccesses(t *testing.T) {
	const doc = `{ fields(named: "n") { total complete rows { name place kind
  readers { total complete rows { place %[1]s owner { name place endLine } } } writers { total complete rows { place %[1]s owner { name place endLine } } } } } }`
	row := func(place, op, owner string, start, end int) string {
		if op != "" {
			op = `"op":"` + op + `",`
		}
		return fmt.Sprintf(`{"place":%q,%s"owner":{"name":%q,"place":"r/a.go:%d","endLine":%d}}`, place, op, owner, start, end)
	}
	answer := func(read, write string) string {
		return `{"data":{"fields":{"total":1,"complete":true,"rows":[{"name":"example.com/r/a.disk.n","place":"r/a.go:13","kind":"Field",
  "readers":{"total":1,"complete":true,"rows":[` + row("r/a.go:6", read, "example.com/r/a.Run", 4, 9) + `]},
  "writers":{"total":1,"complete":true,"rows":[` + row("r/a.go:16", write, "example.com/r/a.disk.Get", 15, 19) + `]}}]}}}`
	}
	got := render(t, Input{Document: fmt.Sprintf(doc, "op"), Answer: []byte(answer("FieldRead", "FieldWrite")), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, " >6 │ \t\treturn s.Get(n)\n      ◀ reads a.disk.n\n")
	require.Contains(t, got, " >16 │ \tx := n + 1\n       ◀ writes a.disk.n\n")
	require.Contains(t, got, "◀ declaration of a.disk.n (Field); read at 1 places")
	got = render(t, Input{Document: fmt.Sprintf(doc, ""), Answer: []byte(answer("", "")), Checkout: checkout(), Digests: digests()})
	require.NotContains(t, got, "reads a.disk.n")
	require.Contains(t, got, "◀ writes a.disk.n\n")
}

// Facts of one line's several operations each say whose they are; a line's one call needs no name.
func TestRender_whoseFact(t *testing.T) {
	doc := `{ at(place: "r/a.go:6") { total rows { place op mayPanic callee { name place } } }
  function(name: "main") { function { name place endLine ops(op: [Call]) { total rows { place mayPanic callee { name place } } } } } }`
	answer := `{"data":{"at":{"total":3,"rows":[
    {"place":"r/a.go:6","op":"ElemRead","mayPanic":["IndexRange"],"callee":[]},
    {"place":"r/a.go:6","op":"Call","mayPanic":["NilDeref"],"callee":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15"}]},
    {"place":"r/a.go:6","op":"Call","mayPanic":["CalleeMayPanic"],"callee":[{"name":"fmt.Sprintf","place":null}]}]},
  "function":{"function":{"name":"example.com/r/a.main","place":"r/main.go:3","endLine":5,
    "ops":{"total":1,"rows":[{"place":"r/main.go:4","mayPanic":["NilDeref"],"callee":[{"name":"example.com/r/a.Run","place":"r/a.go:4"}]}]}}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "◀ ElemRead: mayPanic: IndexRange\n")
	require.Contains(t, got, "◀ a.disk.Get: mayPanic: NilDeref\n")
	require.Contains(t, got, "◀ fmt.Sprintf: mayPanic: CalleeMayPanic\n")
	require.Contains(t, got, "◀ calls a.Run (a.go:4)\n      ◀ mayPanic: NilDeref\n")
}

// What an interface method dispatches to is stated by name where the document asks no body of it.
func TestRender_dispatchedTo(t *testing.T) {
	doc := `{ d0: functions(implements: "io.Closer.Close") { total complete rows { name place } } }`
	got := render(t, Input{Document: doc, Answer: []byte(`{"data":{"d0":{"total":3,"complete":false,"rows":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15"}]}}}`),
		Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "Note: io.Closer.Close dispatches to a.disk.Get (a.go:15) and 2 more; the list is incomplete\n")
	require.NotContains(t, got, "* d0")

	none := []byte(`{"data":{"d0":{"total":0,"complete":false,"rows":[]}}}`)
	got = render(t, Input{Document: doc, Answer: none, Checkout: checkout(), Digests: digests()})
	require.NotContains(t, got, "d0: 0", "a library function dispatches to nothing, which is no news")
	got = render(t, Input{Document: strings.Replace(doc, "name place", "name place endLine", 1), Answer: none, Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "* d0: 0; INCOMPLETE", "asked for their code, that there is none known is the answer")
}

// With several calls on the asked line, an argument's origin says which call passes it; the functions an interface
// method dispatches to are said to implement it.
func TestRender_whichCallAndImplementations(t *testing.T) {
	doc := `{ at(place: "r/a.go:6", op: [Call]) { total rows { place op callee { name place } origins(argument: 0) { total rows { kind at { place } } } } }
  functions(implements: "Store.Get") { total complete rows { name place endLine } } }`
	answer := `{"data":{"at":{"total":2,"rows":[
    {"place":"r/a.go:6","op":"Call","callee":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15"}],"origins":{"total":1,"rows":[{"kind":"Literal","at":{"place":"r/main.go:4"}}]}},
    {"place":"r/a.go:6","op":"Call","callee":[{"name":"example.com/r/a.Run","place":"r/a.go:4"}],"origins":{"total":1,"rows":[{"kind":"Allocation","at":{"place":"r/main.go:4"}}]}}]},
  "functions":{"total":1,"complete":true,"rows":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19}]}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "◀ argument 0 of the call to a.disk.Get comes from here: Literal\n")
	require.Contains(t, got, "◀ argument 0 of the call to a.Run comes from here: Allocation\n")
	require.Contains(t, got, "◀ implements Store.Get\n")
}

// A condition tested in a caller holds for the calls it decides: the first block states it apart from the line's own
// conditions, each with its calls and their sides (one test with a call on each side names both), and a document that
// does not ask the calls gets no claim about them.
func TestRender_callersConditionsNameTheirCalls(t *testing.T) {
	doc := `{ at(place: "r/a.go:6", op: [Call]) { total rows { place op owner { name place endLine }
  guards { total complete rows { place kind when distance %s } } } } }`
	answer := `{"data":{"at":{"total":1,"rows":[{"place":"r/a.go:6","op":"Call","owner":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9},
  "guards":{"total":2,"complete":true,"rows":[
    {"place":"r/main.go:3","kind":"Truth","when":%s,"distance":1%s},
    {"place":"r/a.go:5","kind":"Compare","when":true,"distance":0%s}]}}]}}}`
	in := func(doc, answer string) string {
		return render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	}
	const calls = `calls { when call { place } }`
	const own = "runs only when:\n  a.go:5 │ if n > 0 {   ◀ must be true\n"
	const callers = "conditions in its callers, each deciding only the calls it names:\n  main.go:3 │ func main() {   ◀ "

	got := in(fmt.Sprintf(doc, calls), fmt.Sprintf(answer, "true", `,"calls":[{"when":true,"call":{"place":"r/main.go:4"}}]`, `,"calls":[]`))
	require.Contains(t, got, own+callers+"decides the call at main.go:4 when true, 1 call(s) up\n")
	require.Contains(t, got, " >3 │ func main() {\n      ◀ condition in a caller: decides the call at main.go:4 when true (Truth), 1 call(s) up\n")
	require.NotContains(t, got, " >4 │ \tRun(disk{}, 3)", "the call a condition decides is named, not shown as a fact of its own")

	got = in(fmt.Sprintf(doc, calls), fmt.Sprintf(answer, "null",
		`,"calls":[{"when":true,"call":{"place":"r/main.go:4"}},{"when":false,"call":{"place":"r/main.go:5"}}]`, `,"calls":[]`))
	require.Contains(t, got, own+callers+"decides the call at main.go:4 when true and the call at main.go:5 when false, 1 call(s) up\n")

	got = in(fmt.Sprintf(doc, ""), fmt.Sprintf(answer, "true", "", ""))
	require.Contains(t, got, own+callers+"decides some of the calls on the way here; the answer does not name them, 1 call(s) up\n")
}
