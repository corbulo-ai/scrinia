package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// ruled is the one document that is asked of every program: a call of begin comes to finish and never to burn; where start did not fail
// finish follows, what open gives is shut, a task that is started is waited for, and
// where the function is called cut, burn comes only behind finish. What a call does itself is not behind it,
// and that calls of a library come back says nothing of a call that names no function.
const ruled = `{
	begins: ops(callee: ["begin"], op: [Call]) { total complete rows(first: 100) { id place
		must: then(callee: ["finish"], claim: EveryPath) { result witness }
		never: then(callee: ["burn"], claim: SomePath) { result witness }
	} }
	cuts: ops(callee: ["begin"], owner: "m.cut*", op: [Call]) { total complete rows(first: 100) { id place
		never_cut: then(callee: ["burn"], claim: SomePath, before: {callee: ["finish", "nobodys"]}) { result }
	} }
	starts: ops(callee: ["start"], op: [Call]) { total complete rows(first: 100) { id place must_started: then(callee: ["finish"], claim: EveryPath) { result } } }
	assumes: ops(callee: ["begin"], owner: "m.handed", op: [Call]) { total complete rows(first: 100) { id place
		never_taken: then(callee: ["burn"], claim: SomePath, assume: [OutsideReturns]) { result }
	} }
	runs: ops(callee: ["fmt.Println", "strings.Map", "time.AfterFunc", "m.atOnce", "m.later", "m.kick", "m.push"], op: [Call]) { total complete rows(first: 100) { id place
		never_ran: then(callee: ["burn"], claim: SomePath) { result }
	} }
	tasks: ops(callee: ["launch", "create_task", "tokio.task::spawn::spawn"], match: EndsWith, op: [Call, OpaqueCall]) { total complete rows(first: 100) { id place
		must_awaited: then(op: [Await], same: Result, claim: EveryPath) { result }
	} }
	opens: ops(callee: ["open"], op: [Call]) { total complete rows(first: 100) { id place must_opened: then(callee: ["shut"], claim: EveryPath, same: Result) { result } } }
}`

var saysRule = regexp.MustCompile(`(must|never|started|opened|ran|taken|awaited|cut): (Safe if|Not finished|Safe|Broken)`)

// TestProveModels_rules: each program says beside a call what is so of each rule there, and that is what comes out. The document is the
// same for all of them, so nothing in the bindings knows of a query or a language.
func TestProveModels_rules(t *testing.T) {
	t.Parallel()
	for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/rules"), "*.txtar") {
		name := heldfixture.Name(path)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := heldfixture.Read(t, path).Files
			got := map[string]function.Judged{}
			for _, j := range judgedOf(t, name, files, ruled) {
				got[j.Row.Place+" "+strings.TrimPrefix(strings.TrimPrefix(j.Rule, "must_"), "never_")] = j
			}
			n, told := 0, map[string]bool{}
			for file, text := range files {
				for i, line := range strings.Split(text, "\n") {
					for _, want := range saysRule.FindAllStringSubmatch(line, -1) {
						n++
						at := fmt.Sprintf("%s:%d %s", file, i+1, want[1])
						j, is := got[at]
						told[at] = true
						if !is || cmp.Or(string(j.Status), "not checked") != want[2] {
							t.Errorf("%s is %s, want %s\n%s", at, j.Status, want[2], j.Text())
						}
						if j.Status == verification.SafeIf && len(j.Granted) == 0 {
							t.Errorf("%s is Safe if, and does not say what is taken for granted\n%s", at, j.Text())
						}
					}
				}
			}
			if n == 0 || n != len(got) {
				t.Errorf("%d results, and the program says %d", len(got), n)
				for _, at := range slices.Sorted(maps.Keys(got)) {
					if !told[at] {
						t.Errorf("the program says nothing of %s: %s", at, got[at].Status)
					}
				}
			}
		})
	}
}

func judgedOf(t *testing.T, language string, files map[string]string, document string) []function.Judged {
	t.Helper()
	m, _ := madeIn(t, hold(t, language, files), 2, document, true)
	return judged(t, m)
}

// judged runs the checks of the models.
func judged(t *testing.T, m *made) []function.Judged {
	t.Helper()
	lim, err := capacity.Effective(2<<30, 2)
	ok(t, err)
	p := function.Prover{Engine: engine(t), Cost: 1 << 20, Room: 1 << 28, Alone: func() int64 { return 1 << 28 },
		Watch: func(string) func(string, int) { return func(string, int) {} }}
	p.Values = m.values
	_, _, err = m.checks(t.Context(), lim, p, m, nil)
	ok(t, err)
	return m.Judged
}

// TestProveModels_candidatesNotKnown: a call whose target is chosen when it runs is taken for one of a library where the graph gives a
// method of a library for it. Where it gives none, or not what function that is, the model has the call as one that may run anything, and
// each result then says that it rests on that.
func TestProveModels_candidatesNotKnown(t *testing.T) {
	t.Parallel()
	const (
		library = "a library runs no function of the application but those that it is handed: node sort.Interface.Len"
		unknown = "what is called here comes to an operation that the rule names: Call (main.go:"
	)
	h := hold(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "main.go": `package main

import "sort"

func begin()  {}
func finish() {}
func burn()   {}

func counted(x sort.Interface) {
	begin()
	x.Len()
	finish()
}

func main() {
	counted(sort.IntSlice{})
	burn()
}
`})
	for _, c := range []struct {
		name, find, put string // what is changed in the answers
		never, must     verification.Status
		says            string // what the first of them says
	}{
		{"a method of a library", `"candidates":\{`, `"candidates":{`, verification.Safe, verification.Broken, library},
		{"no candidates", `"candidates":\{"total":\d+,"rows":\[[^\]]*\]\}`, `"candidates":null`, verification.SafeIf, verification.SafeIf, unknown},
		{"a candidate that is no known function", `"function":\{"place":null\}`, `"function":null`, verification.SafeIf, verification.SafeIf, unknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			is, found := regexp.MustCompile(c.find), 0
			m, _ := madeFrom(t, h, 2, ruled, true, func(_, text string) string {
				found += len(is.FindAllString(text, -1))
				return is.ReplaceAllString(text, c.put)
			})
			if found == 0 {
				t.Fatalf("no answer has %s: nothing is changed", c.find)
			}
			got := map[string]function.Judged{}
			for _, j := range judged(t, m) {
				got[j.Rule] = j
			}
			if len(got) != 2 || got["never"].Status != c.never || got["must"].Status != c.must {
				t.Errorf("never is %s, want %s; must is %s, want %s; %d results, want 2", got["never"].Status, c.never, got["must"].Status, c.must, len(got))
			}
			if says := got["never"].Text(); !strings.Contains(says, c.says) {
				t.Errorf("the result does not say %q:\n%s", c.says, says)
			}
		})
	}
}

// TestProveModels_methodNothingImplements: where nothing in the program implements what is called, the graph has only the method's
// name for the call. Of an interface of the program nobody knows then what runs, and each result says that it rests on that. A
// method of a library's interface is taken for the library's, and a Safe says that.
func TestProveModels_methodNothingImplements(t *testing.T) {
	t.Parallel()
	const (
		before = "package main\n\n"
		after  = `
func begin()  {}
func finish() {}
func burn()   {}

func counted(x none) {
	begin()
	x.Len()
	finish()
}

func Run(x none) {
	counted(x)
	burn()
}

func main() {}
`
		leaves = `
func begin()  {}
func finish() {}
func burn()   {}

func counted(x none, n int) {
	begin()
	if n > 0 {
		return
	}
	x.Len()
	finish()
}

func Run(x none) {
	counted(x, 1)
	burn()
}

func main() {}
`
		ours    = before + "type none interface{ Len() int }\n" + after
		early   = before + "type none interface{ Len() int }\n" + leaves
		theirs  = before + "import \"sort\"\n\ntype none = sort.Interface\n" + after
		library = "a library runs no function of the application but those that it is handed: sort.Interface.Len"
		none    = "nothing in the graph implements it, so what runs there is not known: "
		script  = `interface None { len(): number }
function begin() {}
function finish() {}
function burn() {}
function counted(x: None) {
  begin();
  x.len();
  finish();
}
export function run(x: None) {
  counted(x);
  burn();
}
`
		enum = `package m;

public class Main {
  enum Kind { ONE, TWO }

  static void begin() {}
  static void finish() {}
  static void burn() {}

  static void counted() {
    begin();
    Kind.values();
    finish();
  }

  public static void main(String[] args) {
    counted();
    burn();
  }
}
`
		fake = `package main

import "testing"

type fake struct{}

func (fake) Len() int { burn(); return 1 }

func TestCounted(t *testing.T) { counted(fake{}) }
`
	)
	const transaction = `package main

import (
	"context"
	"database/sql"
)

type none interface {
	ExecContext(ctx context.Context, text string, args ...any) (sql.Result, error)
}

func begin()  {}
func finish() {}
func burn()   {}

func counted(x none) {
	begin()
	x.ExecContext(context.Background(), "")
	finish()
}

func Run(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	counted(tx)
	counted(db)
	burn()
	return tx.Commit()
}

func main() {}
`
	given := strings.Replace(before+"import \"sort\"\n\ntype none interface{ Len() int }\n"+after, "Run(x none) {\n\tcounted(x)", "Run() {\n\tcounted(sort.IntSlice{})", 1)
	for _, c := range []struct {
		name, program, test string
		never, must         verification.Status
		says                string
	}{
		{"an interface of the program", ours, "", verification.SafeIf, verification.SafeIf, none + "m.none.Len"},
		{"one that a test's type implements", ours, fake, verification.SafeIf, verification.SafeIf,
			"the graph has types that implement it and gives none for the call, so what runs there is not known: m.none.Len (m.fake)"},
		{"one of a TypeScript program", script, "", verification.SafeIf, verification.SafeIf, none},
		{"one that a library's type implements", given, "", verification.Safe, verification.Broken,
			"a library runs no function of the application but those that it is handed: m.none.Len (sort.IntSlice)"},
		{"one that two types of a library implement", transaction, "", verification.Safe, verification.SafeIf,
			"m.none.ExecContext (database/sql.DB, database/sql.Tx)"},
		{"what the compiler makes for an enum", enum, "", verification.Safe, verification.Broken, "a library runs no function of the application but those that it is handed: "},
		{"an interface of a library", theirs, "", verification.Safe, verification.SafeIf, library},
		{"a way out before the call, which is always taken", early, "", verification.Safe, verification.Broken, none + "m.none.Len"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"go.mod": "module m\n\ngo 1.22\n", "main.go": c.program}
			if c.test != "" {
				files["main_test.go"] = c.test
			}
			language := "go"
			if c.program == enum {
				language, files = "java", map[string]string{"m/Main.java": enum}
			}
			if c.program == script {
				language = "typescript"
				files = map[string]string{"package.json": `{"name": "m", "version": "1.0.0"}`, "tsconfig.json": `{"compilerOptions": {"strict": true}}`, "main.ts": script}
			}
			m, _ := madeFrom(t, hold(t, language, files), 2, ruled, true, func(_, text string) string { return text })
			got := map[string]function.Judged{}
			for _, j := range judged(t, m) {
				got[j.Rule] = j
			}
			if len(got) != 2 || got["never"].Status != c.never || got["must"].Status != c.must {
				t.Errorf("never is %s, want %s; must is %s, want %s; %d results, want 2", got["never"].Status, c.never, got["must"].Status, c.must, len(got))
			}
			for rule, j := range got {
				if says := j.Text(); j.Status != verification.Broken && !strings.Contains(says, c.says) {
					t.Errorf("%s does not say %q:\n%s", rule, c.says, says)
				}
				if says := j.Text(); strings.Contains(c.says, "so what runs there is not known") && (strings.Contains(says, "a call that runs one of several") || strings.Contains(says, "a library runs no function")) {
					t.Errorf("%s takes for given what nobody knows:\n%s", rule, says)
				}
			}
		})
	}
}

// transactions has a transaction with a statement beside it, one without, and a loop that counts.
const transactions = `package main

import "database/sql"

func beside(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := db.Exec("DELETE FROM a"); err != nil {
		return err
	}
	return tx.Commit()
}

func within(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM a"); err != nil {
		return err
	}
	return tx.Commit()
}

func main() {
	db, err := sql.Open("postgres", "")
	if err != nil {
		panic(err)
	}
	for i := 0; i < 3; i++ {
		println(beside(db), within(db))
	}
}
`

// TestRunRules: a rule that the program has is run by its number, by a proof or by the graph as it says, and in short beside others.
// It is not run beside other tests, since it sets the memory limit of the process.
func TestRunRules(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	e := engine(t)
	pin := pinnedOf(t, transactions)
	o := options{Flags: readcmd.Flags{Claim: 1 << 30, Width: 2}, z3: z3{path: e.Path, time: e.Time, memory: 1 << 28}, placeTime: time.Minute}
	run := func(o options, row string) (int, string) {
		var to strings.Builder
		code := runRules(t.Context(), o, pin, readcmd.NewAnswers(pin.ClaimLeft), row, t.TempDir(), &to)
		return code, to.String()
	}

	code, text := run(o, "rule 135")
	if code != readcmd.ExitAnswered || !strings.HasPrefix(text, "rule 135: All statements meant for a transaction run inside it, none beside it.\n") ||
		!strings.Contains(text, "Broken  m.beside (never_beside)") || !strings.Contains(text, "Safe  m.within (never_beside)") {
		t.Errorf("a proof: exit %d\n%s", code, text)
	}
	code, text = run(o, "rule 225")
	if lines := strings.SplitN(text, "\n", 3); code != readcmd.ExitAnswered || len(lines) < 3 || !strings.HasPrefix(lines[0], "rule 225: ") ||
		lines[1] != "this rule is answered by the graph, and no model is run" || !strings.Contains(lines[2], "f.go:") {
		t.Errorf("of the graph: exit %d\n%s", code, text)
	}
	if code, text = run(o, "rule 100000"); code != readcmd.ExitRefused || text != "" {
		t.Errorf("no such rule: exit %d\n%s", code, text)
	}

	all, err := verification.RuleFiles()
	ok(t, err)
	_, err = ruleNamed(all, "rule 100000")
	if says := fmt.Sprintf("there are %d with a file, with numbers from %d to %d", len(all), all[0].Number, all[len(all)-1].Number); err == nil || !strings.Contains(err.Error(), says) {
		t.Errorf("no such rule: %v, want %q", err, says)
	}
	for number, want := range map[string]string{
		"rule 135": "135 proof: 1 Safe, 0 Safe if, 1 Broken, 0 Not finished, there may be more of begins\n",
		"rule 225": "225 graph: 1 rows\n",
	} {
		r, err := ruleNamed(all, number)
		ok(t, err)
		if got := runInShort(t.Context(), o, pin, r, t.TempDir()); got.text() != want {
			t.Errorf("%s in short: %q, want %q", number, got.text(), want)
		}
	}
	wrong := verification.RuleFile{Number: 1, Kind: verification.ByGraph, Document: "{ nothing }"}
	if got := runInShort(t.Context(), o, pin, wrong, t.TempDir()); got.Error == "" || strings.Count(got.text(), "\n") != 1 {
		t.Errorf("a document that is refused: %q", got.text())
	}
	wrong.Kind = verification.ByProof
	if got := runInShort(t.Context(), o, pin, wrong, t.TempDir()); got.Error == "" || strings.Count(got.text(), "\n") != 1 {
		t.Errorf("a proof whose document is refused: %q", got.text())
	}
}

// Each rule has its line, one that fails among them, which the exit status says; a session that is ended does not count as a failure of
// the rules that are left.
func TestRunEachRule(t *testing.T) {
	t.Parallel()
	given := []ruleRun{
		{Rule: 1, Kind: verification.ByProof, Rows: 4, Results: map[string]int{"Safe": 1, "Safe if": 2, notChecked: 1}, More: []string{"calls: a", "calls: b", "ways: a"}},
		{Rule: 2, Kind: verification.ByProof, Error: "no such name"},
		{Rule: 3, Kind: verification.ByProof},
		{Rule: 4, Kind: verification.ByGraph, Rows: 7},
		{Rule: 5, Kind: verification.ByGraph},
		{Rule: 6, Kind: verification.ByProof, Rows: 1, Results: map[string]int{notChecked: 1}},
	}
	var all []verification.RuleFile
	for _, g := range given {
		all = append(all, verification.RuleFile{Number: g.Rule, Kind: g.Kind})
	}
	run := func(_ context.Context, r verification.RuleFile) ruleRun { return given[r.Number-1] }
	var to strings.Builder
	code := runEachRule(t.Context(), options{}, all, &to, run)
	const want = `1 proof: 1 Safe, 2 Safe if, 0 Broken, 0 Not finished, 1 not checked, there may be more of calls and ways
2 proof: failed: no such name
3 proof: no locations
4 graph: 7 rows
5 graph: no rows
6 proof: 0 Safe, 0 Safe if, 0 Broken, 0 Not finished, 1 not checked
6 rules: 2 gave at least one result, 2 had no locations, 1 failed, 1 had locations of which none was checked
`
	if code != readcmd.ExitFault || to.String() != want {
		t.Errorf("exit %d\n%s", code, to.String())
	}
	if code := runEachRule(t.Context(), options{}, all[2:], &strings.Builder{}, run); code != readcmd.ExitAnswered {
		t.Errorf("none fails: exit %d", code)
	}

	ctx, end := context.WithCancelCause(t.Context())
	to.Reset()
	code = runEachRule(ctx, options{}, all, &to, func(ctx context.Context, r verification.RuleFile) ruleRun {
		if r.Number == 3 {
			end(errors.New("ended"))
		}
		return run(ctx, r)
	})
	if code != readcmd.ExitFault || strings.Count(to.String(), "\n") != 2 {
		t.Errorf("ended at the third: exit %d\n%s", code, to.String())
	}
}
