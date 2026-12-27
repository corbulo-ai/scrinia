package codepack

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// The fixture: one Go file of repository r, numbered as the expectations name its lines.
const aGo = `package a

// Run runs.
func Run(s Store, n int) error {
	if n > 0 {
		return s.Get(n)
	}
	return nil
}

type Store interface{ Get(int) error }

type disk struct{}

func (disk) Get(n int) error {
	x := n + 1
	_ = x
	return nil
}
`

const mainGo = `package a

func main() {
	Run(disk{}, 3)
}
`

func checkout() Checkout {
	return Checkout{FS: fstest.MapFS{"a.go": {Data: []byte(aGo)}, "main.go": {Data: []byte(mainGo)}}, Prefix: "r/"}
}

// TestCheckout_environmentFile: no line of an environment file is shown, and why is said.
func TestCheckout_environmentFile(t *testing.T) {
	co := Checkout{FS: fstest.MapFS{"deploy/prod.env": {Data: []byte("MODE=opensesame\n")}, "env.go": {Data: []byte("package a\n")}}, Prefix: "r/"}
	require.Equal(t, file{refused: "an environment file: its values are withheld"}, co.read("r/deploy/prod.env", ""))
	require.Equal(t, []string{"package a"}, co.read("r/env.go", "").lines)
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func digests() map[string]string {
	return map[string]string{"r/a.go": digest(aGo), "r/main.go": digest(mainGo)}
}

// siteDoc asks the call at a.go:6: its function, its callee, the guards on its paths, its argument 0's origins with
// their paths, and whether an entry reaches it.
const siteDoc = `{ at(place: "r/a.go:6", op: [Call]) { total rows { place op owner { name place endLine }
  callee { name place endLine } calleeComplete dispatch
  guards { total complete rows { place kind when distance } }
  a0: origins(argument: 0, path: true) { total complete gaps { kind reason place } rows { kind input at { place op owner { name place endLine } } path { total rows { place via } } } }
  assess { reachable { result witness gaps { kind reason place } } } } } }`

// siteAnswer is siteDoc's answer as the engine writes it: the call reaches disk.Get through the Store interface, the
// guard n > 0 must be true, argument 0 (n) comes from main's literal 3 through Run's parameter, and main reaches it.
const siteAnswer = `{"data":{"at":{"total":1,"rows":[{"place":"r/a.go:6","op":"Call",
 "owner":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9},
 "callee":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19}],"calleeComplete":true,"dispatch":"CandidateSet",
 "guards":{"total":1,"complete":true,"rows":[{"place":"r/a.go:5","kind":"Compare","when":true,"distance":0}]},
 "a0":{"total":1,"complete":false,"gaps":[{"kind":"open_caller_set","reason":"OutsideCode","place":"r/a.go:4"}],
   "rows":[{"kind":"Literal","input":null,"at":{"place":"r/main.go:4","op":"Literal","owner":{"name":"example.com/r/a.main","place":"r/main.go:3","endLine":5}},
     "path":{"total":2,"rows":[{"place":"r/a.go:4","via":"parameter ← argument"},{"place":"r/main.go:4","via":"argument"}]}}]},
 "assess":{"reachable":{"result":"Holds","witness":["example.com/r/a.main (Main) r/main.go:3"],"gaps":[]}}}]}}}`

const siteWant = "# Code package\n" +
	"Asked: at(op: [Call], place: a.go:6)\n" +
	"Each line: number, `>` a line the answer names, `+` a line the pull request added or changed; the facts the answer gives of a line follow it, marked ◀. `-` lines were removed by the pull request.\n" +
	"Not given: the pull request's changes, so no line is marked added, changed or removed.\n" +
	"\n## At a glance\n" +
	"a.go:6 │ return s.Get(n)\n" +
	"  ◀ calls a.disk.Get (a.go:15); dispatch CandidateSet\n" +
	"runs only when:\n" +
	"  a.go:5 │ if n > 0 {   ◀ must be true\n" +
	"\n## The asked site\n\n" +
	"### a.Run — a.go:4-9\n" +
	" >4 │ func Run(s Store, n int) error {\n" +
	"      ◀ argument 0 flows through here: enters as a parameter\n" +
	" >5 │ \tif n > 0 {\n" +
	"      ◀ guard: must be true here (Compare)\n" +
	" >6 │ \t\treturn s.Get(n)\n" +
	"      ◀ calls a.disk.Get (a.go:15); dispatch CandidateSet\n" +
	"  7 │ \t}\n" +
	"  8 │ \treturn nil\n" +
	"  9 │ }\n" +
	"\n## Verdicts\n" +
	"\nreachable of the operation at a.go:6: Holds\n" +
	"  witness 1: a.main (Main) main.go:3 │ func main() {\n" +
	"\n## What its calls run\n\n" +
	"### a.disk.Get — a.go:15-19\n" +
	"  15 │ func (disk) Get(n int) error {\n" +
	"  16 │ \tx := n + 1\n" +
	"  17 │ \t_ = x\n" +
	"  18 │ \treturn nil\n" +
	"  19 │ }\n" +
	"\n## Where the values come from\n\n" +
	"### a.main — main.go:3-5\n" +
	"(windows around its marked lines: this section shows the lines the answer names; the whole body is lines 3-5)\n" +
	"  3 │ func main() {\n" +
	" >4 │ \tRun(disk{}, 3)\n" +
	"      ◀ argument 0 comes from here: Literal\n" +
	"\n## Lists\n" +
	"3 other lists are whole and complete. Past an INCOMPLETE list's rows lies what the graph does not know, not nothing; its gaps say where it stops.\n" +
	"* at.rows[*].a0: 1; INCOMPLETE: open_caller_set (OutsideCode) at a.go:4\n"

func render(t *testing.T, in Input) string {
	t.Helper()
	out, err := Render(in)
	require.NoError(t, err)
	return out
}

func siteInput() Input {
	return Input{Document: siteDoc, Answer: []byte(siteAnswer), Checkout: checkout(), Digests: digests()}
}

// The whole package of a site, written from the fixture by the rules of the format: the first block (the asked line,
// its resolved call, its guard as code with its sense), the asked function whole with each fact on its line, the reach
// verdict with its witness as code, the interface-dispatched callee's body whole, the argument's origin as the lines
// the answer names (its start, the asked line, and its end, main.go:4, carry the notes; the path's middle step is the
// parameter at a.go:4), and the incomplete list named with its gap.
func TestRender_site(t *testing.T) {
	require.Equal(t, siteWant, render(t, siteInput()))
}

// The same document, answer and checkout give the same bytes.
func TestRender_deterministic(t *testing.T) {
	first := render(t, siteInput())
	for range 20 {
		require.Equal(t, first, render(t, siteInput()))
	}
}

// A callee body over the threshold is its signature and windows around its marked lines; under it, whole.
func TestRender_calleeThreshold(t *testing.T) {
	in := siteInput()
	in.BodyLines = 4 // disk.Get is 5 lines
	got := render(t, in)
	require.Contains(t, got, "### a.disk.Get — a.go:15-19\n"+
		"(windows around its marked lines: the body is 5 lines, over 4; the whole body is lines 15-19)\n"+
		"  15 │ func (disk) Get(n int) error {\n\n")
	require.NotContains(t, got, "x := n + 1")
	in.BodyLines = 5
	require.Contains(t, render(t, in), "  16 │ \tx := n + 1\n")
}

// The changed lines carry `+`; a removal is written after the head line it sits after, with its text when given.
func TestRender_changes(t *testing.T) {
	in := siteInput()
	in.Changes = &Changes{Changed: map[string][]int{"r/a.go": {5, 6}},
		Removed: map[string][]Removal{"r/a.go": {{After: 6, Lines: []string{"\t\treturn s.Get(n - 1)"}}, {After: 8}}}}
	got := render(t, in)
	require.Contains(t, got, "+>5 │ \tif n > 0 {\n")
	require.Contains(t, got, "+>6 │ \t\treturn s.Get(n)\n      ◀ calls a.disk.Get (a.go:15); dispatch CandidateSet\n-   │ \t\treturn s.Get(n - 1)\n")
	require.Contains(t, got, "  8 │ \treturn nil\n-   │ (lines removed here; their text was not given)\n")
	require.NotContains(t, got, "Not given: the pull request's changes")
}

// A file the checkout lacks, and a file whose bytes differ from the indexed one, are stated, never shown; a file
// with no recorded digest is shown, marked not verified.
func TestRender_unreadable(t *testing.T) {
	in := siteInput()
	in.Checkout.FS = fstest.MapFS{"a.go": {Data: []byte(aGo)}}
	require.Contains(t, render(t, in), "### a.main — main.go:3-5\n(windows around its marked lines: this section shows the lines the answer names; the whole body is lines 3-5)\n"+
		"Text not shown: not in the checkout.\n  line 4 ◀ argument 0 comes from here: Literal\n")

	in = siteInput()
	in.Checkout.FS = fstest.MapFS{"a.go": {Data: []byte(strings.Replace(aGo, "n > 0", "n > 1", 1))}, "main.go": {Data: []byte(mainGo)}}
	got := render(t, in)
	require.Contains(t, got, "### a.Run — a.go:4-9\nText not shown: the checkout's file differs from the indexed file.\n  line 4 ◀")
	require.NotContains(t, got, "n > 1")

	in = siteInput()
	in.Digests = map[string]string{"r/main.go": digest(mainGo)}
	require.Contains(t, render(t, in), "### a.Run — a.go:4-9\n(not verified: the generation records no digest of this file)\n >4 │")

	in = siteInput()
	in.Checkout.Prefix = "other/"
	require.Contains(t, render(t, in), "Text not shown: another repository's file: not in this checkout.\n")
}

// At three budgets: the last section is left out first, named with the field that gives it; then the callee's body
// falls back to its signature and windows; at a budget nothing fits, the package says by how much. The asked line
// with its facts and the verdict stay at every budget.
func TestRender_budget(t *testing.T) {
	full := render(t, siteInput())
	in := siteInput()
	in.Budget = len(full) - 10
	first := render(t, in)
	require.Contains(t, first, "## Where the values come from: left out for the budget\n1 places: a.main (main.go:3). Ask the document again with a larger budget, or ask its origins alone.\n")
	require.Contains(t, first, "  16 │ \tx := n + 1\n", "the callee's body is whole while a lower section can go")
	require.LessOrEqual(t, len(first), in.Budget)

	in.Budget = len(first) - 10
	second := render(t, in)
	require.Contains(t, second, "### a.disk.Get — a.go:15-19\n(windows around its marked lines: cut to the budget; the whole body is lines 15-19)\n  15 │ func (disk) Get(n int) error {\n")
	require.NotContains(t, second, "x := n + 1")

	in.Budget = 100
	third := render(t, in)
	require.True(t, strings.HasPrefix(third, "NOTE: this package is "), "a package that cannot fit says by how much")
	for _, got := range []string{first, second, third} {
		require.Contains(t, got, " >6 │ \t\treturn s.Get(n)\n      ◀ calls a.disk.Get (a.go:15); dispatch CandidateSet\n")
		require.Contains(t, got, "reachable of the operation at a.go:6: Holds\n")
	}
}

// Each role's note: a test reaching a function, a peer of its class, a caller's call site, an exit, the reach of a
// result and a field's declaration.
func TestRender_roles(t *testing.T) {
	doc := `{ function(name: "Run") { function { name place endLine
  callers { total complete rows { place owner { name place endLine } } }
  testedBy { total complete rows { name place endLine } }
  similar { total rows { basis key functions { total rows { name place endLine } } } }
  exits { total rows { exit returnOrigin first last } } } } }`
	answer := `{"data":{"function":{"function":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9,
  "callers":{"total":1,"complete":true,"rows":[{"place":"r/main.go:4","owner":{"name":"example.com/r/a.main","place":"r/main.go:3","endLine":5}}]},
  "testedBy":{"total":1,"complete":true,"rows":[{"name":"example.com/r/a.main","place":"r/main.go:3","endLine":5}]},
  "similar":{"total":1,"rows":[{"basis":"DirSignature","key":"(int)error","functions":{"total":2,"rows":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19}]}}]},
  "exits":{"total":2,"rows":[{"exit":"Return","returnOrigin":["CallResult"],"first":6,"last":6},{"exit":"Return","returnOrigin":["Nil"],"first":8,"last":8}]}}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	for _, w := range []string{
		" >4 │ func Run(s Store, n int) error {\n      ◀ the asked function\n",
		" >6 │ \t\treturn s.Get(n)\n      ◀ exit: Return, returns CallResult\n",
		" >8 │ \treturn nil\n      ◀ exit: Return, returns Nil\n",
		"## Who calls it, and what each caller passes\n\n### a.main — main.go:3-5\n",
		" >4 │ \tRun(disk{}, 3)\n      ◀ call site of a.Run\n",
		"## Peers: other call sites and similar functions\n\n### a.disk.Get — a.go:15-19\n >15 │ func (disk) Get(n int) error {\n       ◀ peer of a.Run: class DirSignature (int)error\n",
		"* function.function.similar.rows[*].functions: 2, 1 shown; the rest: rows(after:) on that list\n",
	} {
		require.Contains(t, got, w)
	}
	// main is a caller and a test reaching Run: shown once, in the first section that names it, with both notes
	require.Equal(t, 1, strings.Count(got, "### a.main"))
	require.Contains(t, got, "◀ a test reaching a.Run")
}

// A line outside every function: the asked line is shown in its file's block, saying no answered function holds it,
// and a package variable's declaration is a declaration.
func TestRender_outsideFunctions(t *testing.T) {
	doc := `{ at(place: "r/a.go:11") { total rows { place } } fields(in: "r/a.go") { total rows { name place } } }`
	answer := `{"data":{"at":{"total":0,"rows":[]},"fields":{"total":1,"rows":[{"name":"example.com/r/a.Store","place":"r/a.go:11"}]}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "### a.go — no function the answer gives holds these lines\n")
	require.Contains(t, got, " >11 │ type Store interface{ Get(int) error }\n       ◀ declaration of a.Store\n       ◀ the asked line: the graph holds no operation on it\n")
}

// A document the answer does not follow is refused: a package is the answer of the document it names.
func TestRender_answerOfAnotherDocument(t *testing.T) {
	_, err := Render(Input{Document: siteDoc, Answer: []byte(`{"data":{"function":null}}`), Checkout: checkout()})
	require.ErrorContains(t, err, "not this document's answer")
}

// Files are the files a package shows; DigestDocument asks their digests in one document, ParseDigests reads it.
func TestFilesAndDigests(t *testing.T) {
	files, err := Files(siteDoc, []byte(siteAnswer))
	require.NoError(t, err)
	require.Equal(t, []string{"r/a.go", "r/main.go"}, files)
	require.Equal(t, `{ f0: files(in: "r/a.go") { rows(first: 64) { path digest class } } f1: files(in: "r/main.go") { rows(first: 64) { path digest class } } }`,
		DigestDocument(files))
	d, err := ParseDigests([]byte(`{"data":{"f0":{"rows":[{"path":"r/a.go","digest":"ab"},{"path":"r/a.go.orig","digest":null}]},"f1":{"rows":[]}}}`))
	require.NoError(t, err)
	require.Equal(t, map[string]string{"r/a.go": "ab"}, d)
}

// ParseChanges reads the review's changed-lines JSON, with removed text when given, under the repository's prefix.
func TestParseChanges(t *testing.T) {
	c, err := ParseChanges([]byte(`{"changed_lines":{"a.go":[5,6]},"deleted_at":{"a.go":[6,8]},"removed":{"a.go":[{"after":6,"lines":["x"]}]}}`), "r/")
	require.NoError(t, err)
	require.Equal(t, map[string][]int{"r/a.go": {5, 6}}, c.Changed)
	require.Equal(t, []Removal{{After: 6, Lines: []string{"x"}}, {After: 8}}, c.Removed["r/a.go"])
	_, err = ParseChanges([]byte(`{"changed":{}}`), "r/")
	require.Error(t, err)
}

// ReadVerified reads lines checked against the digest.
func TestReadVerified(t *testing.T) {
	got, err := ReadVerified(t.Context(), strings.NewReader(aGo), "a.go", digest(aGo), []int{4, 6})
	require.NoError(t, err)
	require.Equal(t, map[int]string{4: "func Run(s Store, n int) error {", 6: "return s.Get(n)"}, got)
	_, err = ReadVerified(t.Context(), strings.NewReader(aGo), "a.go", digest(mainGo), []int{4})
	require.ErrorContains(t, err, "a.go differs from the indexed file")
	_, err = ReadVerified(t.Context(), strings.NewReader(aGo), "a.go", digest(aGo), []int{40})
	require.ErrorContains(t, err, "a.go has no line 40")
}

// The functions a lead names (NamedDocument: lead<N> aliases) are shown whole in their own section, a name no function
// has is listed; the asked function's other calls' callees are shown whole under OwnerBodyLines.
func TestRender_namedAndOwnerCallees(t *testing.T) {
	doc := NamedDocument(`{ owner: function(name: "r/a.go:6") { function { name place endLine
  ops(op: [Call]) { total rows { place callee { name place endLine } } } } } }`, []string{"disk.Get", "Nope"})
	require.Contains(t, doc, `lead0: function(name: "disk.Get")`)
	answer := `{"data":{
  "lead0":{"candidates":[],"nearest":[],"function":{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19,"doc":null}},
  "lead1":{"candidates":[],"nearest":["main"],"function":null},
  "owner":{"function":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9,
    "ops":{"total":1,"rows":[{"place":"r/a.go:6","callee":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19}]}]}}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "Named by the lead, not found in the graph: Nope\n")
	require.Contains(t, got, "## Named by the lead\n\n### a.disk.Get — a.go:15-19\n >15 │ func (disk) Get(n int) error {\n       ◀ named by the lead\n  16 │ \tx := n + 1\n")

	// without the lead's names the same callee is one of the function's other calls, shown whole
	got = render(t, Input{Document: `{ owner: function(name: "r/a.go:6") { function { name place endLine
  ops(op: [Call]) { total rows { place callee { name place endLine } } } } } }`,
		Answer: []byte(`{"data":{"owner":{"function":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9,
    "ops":{"total":1,"rows":[{"place":"r/a.go:6","callee":[{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19}]}]}}}}}`),
		Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "## What the function's other calls run\n\n### a.disk.Get — a.go:15-19\n  15 │ func (disk) Get(n int) error {\n  16 │ \tx := n + 1\n")
	require.Contains(t, got, " >6 │ \t\treturn s.Get(n)\n      ◀ calls a.disk.Get (a.go:15)\n")
}

// When no function but a module's initialiser holds the asked line and it is longer than BodyLines, the package shows
// InitWindow lines either side of the line and says why.
func TestRender_initialiserWindow(t *testing.T) {
	doc := `{ at(place: "r/a.go:11") { total rows { place owner { name place endLine kind } } } }`
	answer := `{"data":{"at":{"total":1,"rows":[{"place":"r/a.go:11","owner":{"name":"example.com/r/a.init","place":"r/a.go:1","endLine":19,"kind":"PackageInit"}}]}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests(), BodyLines: 5})
	require.Contains(t, got, "### a.init — a.go:1-19\n(windows around its marked lines: no function but the PackageInit initialiser (19 lines) holds the asked line: ±40 lines around it; the whole body is lines 1-19)\n")
	require.Contains(t, got, "  1 │ package a\n")
	require.Contains(t, got, " 19 │ }\n")
}

// A call whose answer names no callee and says its dispatch is Unresolved is stated as unresolved, even where the
// answer calls its callee set complete.
func TestRender_unresolvedCall(t *testing.T) {
	doc := `{ at(place: "r/a.go:6", op: [Call]) { total rows { place op callee { name place } calleeComplete dispatch } } }`
	answer := `{"data":{"at":{"total":1,"rows":[{"place":"r/a.go:6","op":"Call","callee":[],"calleeComplete":true,"dispatch":"Unresolved"}]}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "a.go:6 │ return s.Get(n)\n  ◀ calls code the graph does not resolve (dispatch Unresolved, no callee and no gap in the answer): ask the callee by its name\n")
}

// A long asked function is its signature, every function declared in it whole, InitWindow lines around the asked
// line and the lines the answer names: here Long (1-200) is asked at line 10, and its closure at 150-160 is shown whole
// though it is far from the line; line 100 is in none of them and is not shown.
func TestRender_longAskedFunction(t *testing.T) {
	var src strings.Builder
	src.WriteString("func Long() {\n")
	for l := 2; l < 200; l++ {
		fmt.Fprintf(&src, "\tx%d := %d\n", l, l)
	}
	src.WriteString("}\n")
	long := src.String()
	co := Checkout{FS: fstest.MapFS{"l.go": {Data: []byte(long)}}, Prefix: "r/"}
	doc := `{ at(place: "r/l.go:10") { total rows { place owner { name place endLine kind } } }
  function(name: "Long.func1") { function { name place endLine kind anonymous } } }`
	answer := `{"data":{"at":{"total":1,"rows":[{"place":"r/l.go:10","owner":{"name":"example.com/r.Long","place":"r/l.go:1","endLine":200,"kind":"Function"}}]},
  "function":{"function":{"name":"example.com/r.Long.func1","place":"r/l.go:150","endLine":160,"kind":"Closure","anonymous":true}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: co, Digests: map[string]string{"r/l.go": digest(long)}})
	require.Contains(t, got, "### r.Long — l.go:1-200\n(windows around its marked lines: the body is 200 lines, over 120: its signature, the functions declared in it whole, ±40 lines around the asked line and the lines the answer names; the whole body is lines 1-200)\n")
	require.Contains(t, got, "   50 │ \tx50 := 50\n")
	require.NotContains(t, got, "x51 := 51")
	require.NotContains(t, got, "x100 := 100")
	for l := 150; l <= 160; l++ {
		require.Contains(t, got, fmt.Sprintf(" │ \tx%d := %d\n", l, l), "the closure declared in it is shown whole")
	}
}

// A caller declared inside a span the answer also names (a method in a module) is shown as its own function, whole, not
// folded into windows of the module around it.
func TestRender_callerInModule(t *testing.T) {
	doc := `{ owner: function(name: "r/a.go:6") { function { name place endLine kind
    callers { total rows { place owner { name place endLine kind } } } } }
  m: function(name: "r/a.go:1") { function { name place endLine kind } } }`
	answer := `{"data":{"owner":{"function":{"name":"example.com/r/a.Run","place":"r/a.go:4","endLine":9,"kind":"Function",
    "callers":{"total":1,"rows":[{"place":"r/a.go:16","owner":{"name":"example.com/r/a.disk.Get","place":"r/a.go:15","endLine":19,"kind":"Method"}}]}}},
  "m":{"function":{"name":"example.com/r/a.init","place":"r/a.go:1","endLine":19,"kind":"PackageInit"}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "## Who calls it, and what each caller passes\n\n### a.disk.Get — a.go:15-19\n")
	require.Contains(t, got, "  17 │ \t_ = x\n", "the caller is shown whole")
}

// An anonymous function at a module's top level is the asked function: the module's initialiser is never preferred.
func TestRender_anonymousInModule(t *testing.T) {
	doc := `{ at(place: "r/a.go:16") { total rows { place owner { name place endLine kind anonymous } } }
  m: function(name: "r/a.go:1") { function { name place endLine kind } } }`
	answer := `{"data":{"at":{"total":1,"rows":[{"place":"r/a.go:16","owner":{"name":"example.com/r/a.func1","place":"r/a.go:15","endLine":19,"kind":"Closure","anonymous":true}}]},
  "m":{"function":{"name":"example.com/r/a.init","place":"r/a.go:1","endLine":19,"kind":"PackageInit"}}}}`
	got := render(t, Input{Document: doc, Answer: []byte(answer), Checkout: checkout(), Digests: digests()})
	require.Contains(t, got, "## The asked site\n\n### a.func1 — a.go:15-19\n")
}
