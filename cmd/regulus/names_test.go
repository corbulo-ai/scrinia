package main

import (
	"context"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// cachedNames is a program with a cache of what a store holds: Rename drops the entry, Remove forgets to.
const cachedNames = `package main

type Users struct{ of map[string]string }

func (u *Users) Write(id, name string) { u.of[id] = name }

type Names struct{ of map[string]string }

func (n *Names) Drop(id string) { delete(n.of, id) }

type App struct {
	users *Users
	names *Names
}

func (a *App) Rename(id, name string) {
	a.users.Write(id, name)
	a.names.Drop(id)
}

func (a *App) Remove(id string) { a.users.Write(id, "") }

func main() {
	a := &App{&Users{map[string]string{}}, &Names{map[string]string{}}}
	a.Rename("1", "a")
	a.Remove("1")
}
`

// Each rule file says which of its names are of an example. Each rule that has such names has at least one that can be given, and stays a
// document of the schema with others in their place, everything else in it as it was.
func TestRuleFiles_sayTheirNames(t *testing.T) {
	t.Parallel()
	all, err := verification.RuleFiles()
	ok(t, err)
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	ok(t, err)
	need := 0
	for _, r := range all {
		if !strings.Contains(r.Document, "\n# names: ") {
			t.Errorf("rule %d does not say whose names it has", r.Number)
		}
		if r.CallRoles != slices.Contains(rulesByCallRole, r.Number) {
			t.Errorf("rule %d: asks call roles: %t", r.Number, r.CallRoles)
		}
		if r.Names == "" {
			continue
		}
		need++
		in, err := namesIn(r.Document)
		ok(t, err)
		if len(in) == 0 {
			t.Errorf("rule %d has names of an example, and none that can be given", r.Number)
			continue
		}
		var to ownNames
		back := r.Document
		for i, name := range eachName(in) {
			own := "own" + strings.Repeat("x", i+1)
			ok(t, to.Set(name+"="+own))
		}
		given, err := withNames(r, to)
		ok(t, err)
		if _, errs := gqlparser.LoadQuery(schema, given.Document); len(errs) > 0 {
			t.Errorf("rule %d with other names: %v", r.Number, errs)
		}
		for _, x := range slices.Backward(to) { // the longest first
			given.Document = strings.ReplaceAll(given.Document, `"`+x.new[0]+`"`, `"`+x.old+`"`)
		}
		if !strings.Contains(back, "|") && given.Document != back {
			t.Errorf("rule %d: more than its names changed:\n%s", r.Number, given.Document)
		}
	}
	if need == 0 {
		t.Error("no rule needs names")
	}
}

func TestWithNames(t *testing.T) {
	t.Parallel()
	r := verification.RuleFile{Number: 1, Names: "of an example", Document: `# "Old" stays here — and here
{ a: ops(callee: ["Old", "Lib.F"], literal: "Old") { rows { then(callee: "Old", claim: SomePath) { result } } }
  b: functions(named: "Old") { cohorts(along: Calls, target: {callee: "Old|Lib.F"}) { key } } }`}
	for name, c := range map[string]struct {
		given []string
		want  string // the document, or a part of the error
	}{
		"one": {[]string{"Old=New"}, `# "Old" stays here — and here
{ a: ops(callee: ["New", "Lib.F"], literal: "Old") { rows { then(callee: "New", claim: SomePath) { result } } }
  b: functions(named: "New") { cohorts(along: Calls, target: {callee: "New|Lib.F"}) { key } } }`},
		"several where one goes": {[]string{"Old=A,B"}, "it stands where one name goes, and 2 are given"},
		"none of its names":      {[]string{"Gone=A"}, "-name Gone: rule 1 has no such name; it has Old, Lib.F"},
	} {
		var n ownNames
		for _, g := range c.given {
			ok(t, n.Set(g))
		}
		got, err := withNames(r, n)
		if err == nil && got.Document != c.want || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v\n%s", name, err, got.Document)
		}
	}
	var n ownNames
	ok(t, n.Set("Lib.F=A.x, B.y"))
	got, err := withNames(r, n)
	ok(t, err)
	if !strings.Contains(got.Document, `["Old", "A.x", "B.y"]`) || !strings.Contains(got.Document, `"Old|A.x|B.y"`) {
		t.Error(got.Document)
	}
}

// Names that do not fit are refused before a graph is read.
func TestParseOptions_names(t *testing.T) {
	t.Parallel()
	for says, args := range map[string][]string{
		"rule 136 has no such name; it has CircuitBreakerStore.DeleteObject": {"-name", "Gone=X", "rule", "136"},
		"want OLD=NEW":                      {"-name", "LocationCache.Set", "rule", "136"},
		"given twice":                       {"-name", "LocationCache.Set=A", "-name", "LocationCache.Set=B", "rule", "136"},
		"-name goes with one rule":          {"-name", "LocationCache.Set=A", "rules"},
		"-ready goes with rules":            {"-ready", "rule", "136"},
		"model takes one rule":              {"model", "rules"},
		"rule \"100000\": there is no such": {"model", "rule", "100000"},
	} {
		if _, _, err := parseOptions(args); readcmd.ExitCode(err) != readcmd.ExitRefused || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", args, err, says)
		}
	}
	o, command, err := parseOptions([]string{"-ready", "rules"})
	ok(t, err)
	var ready, whole strings.Builder
	printRules(o, command, &ready)
	printRules(options{}, command, &whole)
	if n, all := strings.Count(ready.String(), "\n"), strings.Count(whole.String(), "\n"); n == 0 || n >= all || strings.Contains(ready.String(), ", needs ") ||
		n+strings.Count(whole.String(), ", needs ") != all || !strings.Contains(whole.String(), "\n136 proof, needs names [") || !strings.Contains(whole.String(), "\n9 proof, needs ") {
		t.Errorf("%d of %d rules are ready\n%s", n, all, whole.String())
	}
}

// A rule whose names are of an example says so; with the repository's own it finds the places. It is not run beside other tests, since it
// sets the memory limit of the process.
func TestRunRules_names(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	e := engine(t)
	pin := pinnedOf(t, cachedNames)
	run := func(row string, given ...string) (int, string) {
		t.Helper()
		o := options{Flags: readcmd.Flags{Claim: 1 << 30, Width: 2}, z3: z3{path: e.Path, time: e.Time, memory: 1 << 28}, placeTime: time.Minute}
		for _, g := range given {
			ok(t, o.names.Set(g))
		}
		var to strings.Builder
		code := runRules(t.Context(), o, pin, readcmd.NewAnswers(pin.ClaimLeft), row, t.TempDir(), &to)
		return code, to.String()
	}
	_, text := run("rule 136")
	if lines := strings.Split(text, "\n"); len(lines) < 2 || !strings.HasPrefix(lines[1], "its names are of an example, so it may find nothing here.") || !strings.Contains(lines[1], "LocationCache.Delete") {
		t.Errorf("without names:\n%s", text)
	}
	names := []string{"CircuitBreakerStore.DeleteObject=Users.Write", "CircuitBreakerStore.MoveObjectLocation=Users.Write", "CircuitBreakerStore.RecordObject=Users.Write",
		"LocationCache.Delete=Names.Drop", "LocationCache.Set=Names.Drop", "LocationCache.Clear=Names.Drop"}
	code, text := run("rule 136", names...)
	if code != readcmd.ExitAnswered || strings.Contains(text, "of an example") || !strings.Contains(text, "Safe  m.App.Rename (must_renew)") || !strings.Contains(text, "Broken  m.App.Remove (must_renew)") {
		t.Errorf("exit %d\n%s", code, text)
	}

	var o options
	for _, n := range names {
		ok(t, o.names.Set(n))
	}
	document, err := o.documentOf("rule 136")
	ok(t, err)
	if !strings.Contains(document, `"Names.Drop"`) || strings.Contains(document, `"LocationCache.`) {
		t.Errorf("model rule 136 is of\n%s", document)
	}
}

// The rules that cannot run as they are, are counted apart and not run.
func TestRunEachRule_needs(t *testing.T) {
	t.Parallel()
	all := []verification.RuleFile{{Number: 1, Kind: verification.ByGraph}, {Number: 2, Names: "x"}, {Number: 3, CallRoles: true}, {Number: 4, Names: "x", CallRoles: true}}
	var to strings.Builder
	code := runEachRule(t.Context(), options{}, all, &to, func(_ context.Context, r verification.RuleFile) ruleRun {
		return ruleRun{Rule: r.Number, Kind: r.Kind, Rows: 2, Seconds: 1.25}
	})
	const want = "1 graph: 2 rows, 1.2 s\n1 rules: 1 gave at least one result, 0 had no locations, 0 failed; " +
		"2 not run, as they need names of this repository (prove rule <number> says which); 1 not run, as they need the table of call roles\n"
	if code != readcmd.ExitAnswered || to.String() != want {
		t.Errorf("exit %d\n%s", code, to.String())
	}
}
