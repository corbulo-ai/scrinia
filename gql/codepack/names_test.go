package codepack

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"
)

// The fixture: Close is declared by five types over four files; Run (run/run.go) closes a store.
var closers = map[string]string{
	"run/run.go":     "package run\n\nvar limits = map[string]int{\n\t\"a(\": 1,\n\t\"b\":  2,\n}\n\ntype T struct{ s Store }\n\nfunc (t T) Run() error {\n\tif limits[\"a(\"] > 0 {\n\t\treturn t.s.Close()\n\t}\n\treturn nil\n}\n\nfunc (t T) Close() error { return nil }\n",
	"store/disk.go":  "package store\n\ntype Disk struct{}\n\nfunc (Disk) Close() error {\n\treturn errDisk\n}\n",
	"store/mem.go":   "package store\n\ntype Mem struct{}\n\nfunc (Mem) Close() error {\n\treturn errMem\n}\n",
	"run/sub/sub.go": "package sub\n\ntype S struct{}\n\nfunc (S) Close() error {\n\treturn errSub\n}\n",
	"zed/zed.go":     "package zed\n\ntype Z struct{}\n\nfunc (Z) Close() error {\n\treturn errZed\n}\n",
}

func closersInput(document, answer string) Input {
	fs, sums := fstest.MapFS{}, map[string]string{}
	for f, src := range closers {
		fs[f] = &fstest.MapFile{Data: []byte(src)}
		sums["r/"+f] = digest(src)
	}
	return Input{Document: document, Answer: []byte(answer), Checkout: Checkout{FS: fs, Prefix: "r/"}, Digests: sums}
}

func closeAt(typ, place string, end int) string {
	return fmt.Sprintf(`{"name":"example.com/r/%s.Close","place":"r/%s","endLine":%d,"doc":null}`, typ, place, end)
}

var (
	closeT    = closeAt("run.T", "run/run.go:17", 17)
	closeDisk = closeAt("store.Disk", "store/disk.go:5", 7)
	closeMem  = closeAt("store.Mem", "store/mem.go:5", 7)
	closeSub  = closeAt("sub.S", "run/sub/sub.go:5", 7)
	closeZed  = closeAt("zed.Z", "zed/zed.go:5", 7)
)

const runDoc = `{ owner: function(name: "r/run/run.go:12") { function { name place endLine
  ops(op: [Call]) { total rows { place callee { name place endLine } } } } } }`

func runAnswer(leads, callee string) string {
	return `{"data":{` + leads + `"owner":{"function":{"name":"example.com/r/run.T.Run","place":"r/run/run.go:10","endLine":15,
    "ops":{"total":1,"rows":[{"place":"r/run/run.go:12","callee":[` + callee + `]}]}}}}}`
}

func shared(alias string, candidates ...string) string {
	return fmt.Sprintf(`%q:{"candidates":[%s],"nearest":[],"function":null},`, alias, strings.Join(candidates, ","))
}

// A name five functions have means those the asked function's own call site calls and those its type declares. The
// others are not presented as the lead's: they come after, while the budget has room.
func TestRender_sharedNameIsResolvedAtTheCallSite(t *testing.T) {
	in := closersInput(NamedDocument(runDoc, []string{"Close"}),
		runAnswer(shared("lead0", closeZed, closeMem, closeDisk, closeSub, closeT), closeDisk))
	got := render(t, in)
	require.Contains(t, got, "the lead's Close is the name of 5 functions; the lead's own code calls, is called by or declares 2 of them")
	named, others, ok := strings.Cut(got, "## Other functions of the same names\n")
	require.True(t, ok, got)
	require.Contains(t, named, "return errDisk")
	require.Contains(t, named, "func (t T) Close() error { return nil }")
	for _, body := range []string{"errMem", "errSub", "errZed"} {
		require.NotContains(t, named, body)
		require.Contains(t, others, body)
	}
	require.Less(t, strings.Index(others, "errSub"), strings.Index(others, "errMem"), "the nearest directory first")
	require.NotContains(t, got, "stay open")

	in.Budget = len(named)
	got = render(t, in)
	require.LessOrEqual(t, len(got), in.Budget)
	require.Contains(t, got, "return errDisk")
	require.NotContains(t, got, "errZed", "the others take only what the rest leaves")
}

// A name nothing around the asked line decides: the function the change touches is shown first, every other is a place,
// their number is stated, and two names of the same functions give one list, at any budget.
func TestRender_openNameIsCountedAndListedOnce(t *testing.T) {
	all := []string{closeZed, closeMem, closeDisk, closeSub}
	in := closersInput(NamedDocument(runDoc, []string{"Close", "Closer.Close"}), runAnswer(shared("lead0", all...)+shared("lead1", all...), ""))
	in.Changes = &Changes{Changed: map[string][]int{"r/store/mem.go": {6}}, Removed: map[string][]Removal{}}
	want := "* Close, Closer.Close: 4 functions, 1 of them changed by the pull request and in \"Named by the lead\"; the others, " +
		"nearest the lead first: run/sub/sub.go:5; zed/zed.go:5; store/disk.go:5\n"
	got := render(t, in)
	require.Contains(t, got, want)
	require.Contains(t, got, "## Named by the lead\n\n### store.Mem.Close — store/mem.go:5-7\n")
	require.Equal(t, 1, strings.Count(got, "store/disk.go:5;")+strings.Count(got, "store/disk.go:5\n"), "one list")

	in.Budget = 400
	require.Contains(t, render(t, in), want, "a list of places is never cut")
}

// The other files of the lead decide a name as the asked line's own file does.
func TestNear_leadFiles(t *testing.T) {
	cands := []Candidate{{Name: "store.Disk.Close", Place: "r/store/disk.go:5", End: 7}, {Name: "zed.Z.Close", Place: "r/zed/zed.go:5", End: 7}}
	near, err := NearOf(runDoc, []byte(runAnswer("", "")), nil)
	require.NoError(t, err)
	require.Empty(t, near.Of(cands))
	near, err = NearOf(runDoc, []byte(runAnswer("", "")), []string{"r/zed/zed.go"})
	require.NoError(t, err)
	require.Equal(t, cands[1:], near.Of(cands))
	require.Empty(t, (&Near{}).Of(cands), "no asked line decides nothing")
}

// The variable a function reads is shown with its whole initialiser: a bracket inside a string closes nothing.
func TestDeclarationEnd(t *testing.T) {
	lines := strings.Split(closers["run/run.go"], "\n")
	require.Equal(t, 6, declarationEnd(lines, 3))
	require.Equal(t, 8, declarationEnd(lines, 8))
	require.Equal(t, 1, declarationEnd([]string{"x = ("}, 1), "a bracket never closed: the line alone")
	require.Equal(t, 2, declarationEnd([]string{`x = ["\"(",`, `"b"]`}, 1))
}

const limitsDoc = `{ function(name: "r/run/run.go:12") { function { name place endLine } }
  used: fields(in: "r/run/run.go") { total rows { name place kind readers { total complete rows { place } } } } }`

const limitsAnswer = `{"data":{"function":{"function":{"name":"example.com/r/run.T.Run","place":"r/run/run.go:10","endLine":15}},
  "used":{"total":1,"rows":[{"name":"example.com/r/run.limits","place":"r/run/run.go:3","kind":"Variable",
    "readers":{"total":1,"complete":true,"rows":[{"place":"r/run/run.go:11"}]}}]}}}`

// The state the asked function reads stands right after it, whole with its initialiser, and is the last section a
// budget cuts.
func TestRender_stateTheAskedFunctionReads(t *testing.T) {
	in := closersInput(limitsDoc, limitsAnswer)
	got := render(t, in)
	require.Contains(t, got, "## The state it reads and the types it is declared with\n\n### run/run.go — declarations\n")
	require.Contains(t, got, "   4 │ \t\"a(\": 1,\n   5 │ \t\"b\":  2,\n   6 │ }\n")
	require.Equal(t, secState, cutOrder[len(cutOrder)-1])
}

// A declaration on a line its function already shows is written there once; when a budget leaves that function out, the
// asked function's state still shows it.
func TestRender_stateOnALineShownForAnotherFact(t *testing.T) {
	in := closersInput(`{ function(name: "r/run/run.go:12") { function { name place endLine } }
  used: fields(in: "r/run/run.go") { total rows { name place kind readers { total complete rows { place } } } }
  lead0: function(name: "limitsInit") { function { name place endLine } } }`, strings.Replace(limitsAnswer, `{"data":{`,
		`{"data":{"lead0":{"function":{"name":"example.com/r/run.limitsInit","place":"r/run/run.go:3","endLine":6}},`, 1))
	got := render(t, in)
	require.Equal(t, 1, strings.Count(got, "var limits = map[string]int{"), got)
	require.Contains(t, got, "◀ declaration of run.limits")
	in.Off = []string{"named", "types"} // the sections its function can stand in
	got = render(t, in)
	require.Contains(t, got, "## The state it reads and the types it is declared with\n\n### run/run.go — declarations\n > 3 │ var limits")
}

// A type whose fields stand across its methods is shown whole while the budget lasts; the methods between the fields
// are the first thing cut, its head and its fields are not.
func TestRender_aTypeSpreadOverItsMethods(t *testing.T) {
	var src strings.Builder
	src.WriteString("class C:\n    first = 1\n    def m(self):\n")
	for l := 4; l <= 90; l++ {
		fmt.Fprintf(&src, "        x%d = %d\n", l, l)
	}
	src.WriteString("    last = 2\n    def run(self):\n        return self.last\n")
	in := Input{Document: `{ function(name: "r/c.py:93") { function { name place endLine types { rows { name place kind fields { rows { name place } } } } } } }`,
		Answer: []byte(`{"data":{"function":{"function":{"name":"c.C.run","place":"r/c.py:92","endLine":93,
  "types":{"rows":[{"name":"c.C","place":"r/c.py:1","kind":"Class","fields":{"rows":[{"name":"c.C.first","place":"r/c.py:2"},{"name":"c.C.last","place":"r/c.py:91"}]}}]}}}}}`),
		Checkout: Checkout{FS: fstest.MapFS{"c.py": {Data: []byte(src.String())}}, Prefix: "r/"}, Digests: map[string]string{"r/c.py": digest(src.String())}}
	whole := render(t, in)
	require.Contains(t, whole, "x50 = 50")
	in.Budget = len(whole) / 2
	got := render(t, in)
	require.LessOrEqual(t, len(got), in.Budget)
	require.NotContains(t, got, "x50 = 50")
	for _, line := range []string{"class C:", "first = 1", "last = 2", "return self.last"} {
		require.Contains(t, got, line)
	}
}

// A section too large for the budget takes those cut before it along; those that fit without it come back.
func TestRender_cutGivesBackWhatFits(t *testing.T) {
	big := strings.Repeat("\t_ = 1\n", 60)
	in := closersInput(NamedDocument(limitsDoc, []string{"Big"}), strings.Replace(limitsAnswer, `{"data":{`,
		`{"data":{"lead0":{"candidates":[],"nearest":[],"function":{"name":"example.com/r/big.Big","place":"r/big.go:1","endLine":62,"doc":null}},`, 1))
	in.Checkout.FS.(fstest.MapFS)["big.go"] = &fstest.MapFile{Data: []byte("func Big() {\n" + big + "}\n")}
	in.Digests["r/big.go"] = digest("func Big() {\n" + big + "}\n")
	p := &pack{in: in}
	require.Equal(t, "x", p.refill("x", level{}), "nothing left out: nothing to give back")
	require.Contains(t, render(t, in), "_ = 1")

	in.Budget = 1300
	got := render(t, in)
	require.LessOrEqual(t, len(got), in.Budget)
	require.Contains(t, got, "   4 │ \t\"a(\": 1,\n", "the state fits")
	require.NotContains(t, got, "_ = 1")
}

// Holds reads which lines a package shows, by the file its blocks name.
func TestHolds(t *testing.T) {
	holds := Holds(render(t, siteInput()))
	require.True(t, holds("a.go", 15, 19))
	require.True(t, holds("main.go", 4, 4))
	require.False(t, holds("main.go", 3, 5), "one of its lines is not shown")
	require.False(t, holds("b.go", 4, 4))
}
