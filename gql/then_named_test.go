package gql_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// namingPrograms are one program in each language: named keeps the function ask as a value and never runs it, called
// calls it, handed runs a function its caller gives it, which is ask or other, and given gives ask to the library, which may run it. Each begins with begin and
// ends with change, and named runs last.
var namingPrograms = map[string]map[string]string{
	"go": {"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package main

import "sync"

var once sync.Once

func begin()  {}
func ask()    {}
func other()  {}
func change() {}

var kept func()

func named()          { begin(); kept = ask; change() }
func called()         { begin(); ask(); change() }
func handed(f func()) { begin(); f(); change() }
func given()          { begin(); once.Do(ask); change() }

func main() { given(); called(); handed(ask); handed(other); named() }
`},
	"typescript": {"tsconfig.json": `{"compilerOptions": {"strict": true, "target": "es2022", "module": "commonjs"}, "include": ["*.ts"]}`,
		"package.json": `{"name": "m", "version": "1.0.0"}`, "a.ts": `function begin(): void {}
function ask(): void {}
function other(): void {}
function change(): void {}
let kept: () => void;
function named(): void { begin(); kept = ask; change(); }
function called(): void { begin(); ask(); change(); }
function handed(f: () => void): void { begin(); f(); change(); }
function given(): void { begin(); [1].forEach(ask); change(); }
given();
called(); handed(ask); handed(other); named();
`},
	"python": {"a.py": `import atexit

kept = None


def begin(): pass
def ask(): pass
def other(): pass
def change(): pass


def named():
    global kept
    begin()
    kept = ask
    change()


def called():
    begin()
    ask()
    change()


def handed(f):
    begin()
    f()
    change()


def given():
    begin()
    atexit.register(ask)
    change()


given()
called()
handed(ask)
handed(other)
named()
`},
	"java": {"src/m/A.java": `package m;
public class A {
    static Runnable kept;
    static void begin() {}
    static void ask() {}
    static void other() {}
    static void change() {}
    static void named() { begin(); kept = A::ask; change(); }
    static void called() { begin(); ask(); change(); }
    static void handed(Runnable f) { begin(); f.run(); change(); }
    public static void main(String[] args) { called(); handed(A::ask); handed(A::other); named(); }
}
`},
	"rust": {"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "src/main.rs": `fn begin() {}
fn ask() {}
fn other() {}
fn change() {}
struct Kept { f: fn() }
fn named(k: &mut Kept) { begin(); k.f = ask; change(); }
fn called() { begin(); ask(); change(); }
fn handed(f: fn()) { begin(); f(); change(); }
fn given(o: &std::sync::Once) { begin(); o.call_once(ask); change(); }
fn main() { given(&std::sync::Once::new()); let mut k = Kept { f: other }; called(); handed(ask); handed(other); named(&mut k); }
`},
	"c++": {"a.cpp": `#include <cstdlib>
static void begin() {}
static void ask() {}
static void other() {}
static void change() {}
static void (*kept)();
static void named() { begin(); kept = ask; change(); }
static void called() { begin(); ask(); change(); }
static void handed(void (*f)()) { begin(); f(); change(); }
static void given() { begin(); std::atexit(ask); change(); }
int main() { given(); called(); handed(ask); handed(other); named(); return 0; }
`},
}

// TestGQL_ThenIsACall: the callee of a claim about paths is met where it is called. A place that only names it runs
// nothing: a change after it is a change with nothing asked before. A call that runs ask or other decides nothing, nor does
// one that gives ask to code outside, also where calls into code outside are taken to return.
func TestGQL_ThenIsACall(t *testing.T) {
	t.Parallel()
	type claims struct{ Every, Some, Past string }
	for language, program := range namingPrograms {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, language, program)
			undecided := claims{Every: "Unresolved", Some: "Unresolved", Past: "Unresolved"}
			for fn, want := range map[string]claims{
				"named":  {Every: "Refuted", Some: "Refuted", Past: "Holds"},
				"called": {Every: "Holds", Some: "Holds", Past: "Refuted"},
				"handed": undecided,
				"given":  undecided,
			} {
				if fn == "given" && language == "java" { // a method reference is a function of its own there, which calls ask
					continue
				}
				got := fromBegin(t, rd, fn, `every: then(callee: ["ask"], claim: EveryPath, assume: [OutsideReturns]) { result }
					some: then(callee: ["ask"], claim: SomePath, assume: [OutsideReturns]) { result }
					past: then(callee: ["change"], claim: SomePath, before: {callee: ["ask"]}, assume: [OutsideReturns]) { result }`)
				require.Equal(t, want, claims{got["every"].Result, got["some"].Result, got["past"].Result}, fn)
			}
		})
	}
}

// TestGQL_ThenNamed: happensBefore reads its callee as then does, on into the callers. Where op says what is asked, that is
// what is met: FuncRef, the places that name the function.
func TestGQL_ThenNamed(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", namingPrograms["go"])
	for fn, want := range map[string][2]string{"named": {"Refuted", "Holds"}, "called": {"Holds", "Refuted"}} {
		got := fromBegin(t, rd, fn, `next: happensBefore(callee: ["ask"]) { result }
			names: then(callee: ["ask"], op: [FuncRef], claim: SomePath) { result }`)
		require.Equal(t, want, [2]string{got["next"].Result, got["names"].Result}, fn)
	}
}

// TestGQL_ThenIntoACallback: a library that runs the function it is given runs what that calls. Whether some path runs ask
// is answered by it, and one that leaves less out is a path too: a sort of nothing compares nothing. A timer's function runs
// later, on no path from here; what else the timer's call does is not known, so no path past it is decided.
func TestGQL_ThenIntoACallback(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package main

import (
	"slices"
	"time"
)

func begin()  {}
func ask()    {}
func change() {}

func less(a, b int) int    { ask(); return a - b }
func plain(a, b int) int   { return a - b }
func changes(a, b int) int { change(); return a - b }

func sorted(s []int)  { begin(); slices.SortFunc(s, less); change() }
func bare(s []int)    { begin(); slices.SortFunc(s, plain); change() }
func within(s []int)  { begin(); slices.SortFunc(s, changes) }
func asked(s []int)   { begin(); ask(); slices.SortFunc(s, changes) }
func literal(s []int) { begin(); slices.SortFunc(s, func(a, b int) int { ask(); return a - b }) }
func later()          { begin(); time.AfterFunc(time.Second, func() { ask() }) }

func main() { s := []int{2, 1}; sorted(s); bare(s); within(s); asked(s); literal(s); later() }
`})
	for fn, want := range map[string][3]string{
		"sorted": {"Holds", "Refuted", "Holds"}, "bare": {"Refuted", "Refuted", "Holds"}, "within": {"Refuted", "Refuted", "Holds"},
		"asked": {"Holds", "Holds", "Refuted"}, "literal": {"Holds", "Refuted", "Refuted"}, "later": {"Unresolved", "Unresolved", "Unresolved"},
	} {
		got := fromBegin(t, rd, fn, `some: then(callee: ["ask"], claim: SomePath) { result } every: then(callee: ["ask"], claim: EveryPath) { result }
			past: then(callee: ["change"], claim: SomePath, before: {callee: ["ask"]}) { result }`)
		require.Equal(t, want, [3]string{got["some"].Result, got["every"].Result, got["past"].Result}, fn)
	}
}

// TestGQL_ThenUnnamedCallee: a call of a value that code outside gives back names no function. That calls into code outside
// return does not say that it is not the one asked.
func TestGQL_ThenUnnamedCallee(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n", "a.go": `package main

import "example.com/dep"

func begin()  {}
func ask()    {}
func change() {}

func unnamed() { begin(); dep.Make()(); change() }

func main() { dep.Give(ask); unnamed() }
`})
	got := fromBegin(t, rd, "unnamed", `some: then(callee: ["ask"], claim: SomePath, assume: [OutsideReturns]) { result }
		past: then(callee: ["change"], claim: SomePath, before: {callee: ["ask"]}, assume: [OutsideReturns]) { result }`)
	require.Equal(t, [2]string{"Unresolved", "Unresolved"}, [2]string{got["some"].Result, got["past"].Result})
}

type resultOnly struct {
	Result string `json:"result"`
}

// fromBegin are the verdicts claims asks of the call of begin in function fn.
func fromBegin(t *testing.T, rd query.Reader, fn, claims string) map[string]resultOnly {
	t.Helper()
	var d struct {
		Ops gqlRows[map[string]resultOnly] `json:"ops"`
	}
	askGQL(context.Background(), t, rd, newSession(t), fmt.Sprintf(`{ ops(op: [Call], owner: %q, match: EndsWith, callee: ["begin"]) { rows { %s } } }`,
		fn, claims), &d)
	require.Len(t, d.Ops.Rows, 1, fn)
	return d.Ops.Rows[0]
}
