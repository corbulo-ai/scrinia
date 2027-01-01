package main

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// divideByZero is the entry of the table that most programs are about.
const divideByZero = "DivideByZero"

// failing is the document of the operations that may fail as the entry says.
func failing(by string) string {
	return "{ ops(mayPanic: [" + by + "]) { total complete rows(first: 1000) { id place } } }"
}

var divisions = failing(divideByZero)

// marked are the programs with the result beside each place, by the entry of the table that they are about.
func marked(t *testing.T) map[string][]string {
	t.Helper()
	in := repofile.Path(t, "cmd/regulus/testdata/never")
	of, err := os.ReadDir(in)
	ok(t, err)
	out := map[string][]string{divideByZero: heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/runs"), "*.txtar")}
	for _, by := range of {
		out[by.Name()] = heldfixture.Glob(t, filepath.Join(in, by.Name()), "*.txtar")
	}
	return out
}

// failingBy and ofBegun are the checks that the programs say the results of, with what asks for them.
func failingBy(entry string) checksOf {
	return checksOf{failing(entry), func(c codemodel.Check) bool { return c.By == entry }}
}

var ofBegun = checksOf{everyFunction, func(c codemodel.Check) bool { return c.Form == codemodel.CheckEnded }}

type checksOf struct {
	document string
	is       func(codemodel.Check) bool
}

// size is an engine that keeps how much it is asked.
type size struct {
	function.Engine
	sync.Mutex
	blocks, questions int // of the largest run, and in all
}

func (s *size) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	s.Lock()
	s.blocks, s.questions = max(s.blocks, len(q.Of.Blocks)), s.questions+1
	s.Unlock()
	return s.Engine.Ask(ctx, q)
}

// begun are the models of the program with what each check begins with: they grow by what it asks for.
func begun(t *testing.T, language string, files map[string]string, of string) *made {
	t.Helper()
	m, _ := madeIn(t, hold(t, language, files), 2, of, true)
	return m
}

// resultsOf gives each place of the program that such a check stands at its result.
func resultsOf(t *testing.T, of function.Checking, language string, files map[string]string, what checksOf) map[string]verification.Result {
	t.Helper()
	m := begun(t, language, files, what.document)
	of.Grower = m
	type check struct {
		of *codemodel.Model
		is codemodel.Check
	}
	var checks []check
	var units []capacity.Unit
	for _, is := range m.Models {
		for _, c := range is.Checks {
			if what.is(c) {
				checks = append(checks, check{is, c})
				units = append(units, capacity.Unit{Name: is.Procedures[c.At[0].Procedure].Blocks[c.At[0].Block].Steps[c.At[0].Step].Of.Place, Cost: 1})
			}
		}
	}
	lim, err := capacity.Effective(2<<30, 2) // as many as keptEngines has processes
	ok(t, err)
	found := map[string][]verification.Found{}
	ok(t, capacity.Ordered(t.Context(), lim, capacity.QuestionMemory, "checks of a program", units, nil,
		func(ctx context.Context, i int) (function.Checked, error) {
			return of.Check(ctx, checks[i].of, checks[i].is)
		},
		func(i int, checked function.Checked) error {
			found[units[i].Name] = append(found[units[i].Name], checked.Found...)
			return nil
		}))
	out := map[string]verification.Result{}
	for at, fs := range found {
		out[at] = verification.Decide(verification.Verdict{Status: verification.ToVerify}, fs)
	}
	return out
}

// withRole asks for the calls that a text from outside would do harm in.
const withRole = `{ ops(callRole: [sink]) { total complete rows(first: 1000) { id place } } }`

// cameFrom gives each place of the program, where a text from outside would do harm, its result.
func cameFrom(t *testing.T, language string, files map[string]string) map[string]verification.Result {
	t.Helper()
	m := begun(t, language, files, withRole)
	lim, err := capacity.Effective(4<<30, 4)
	ok(t, err)
	all, notRun, err := function.Prover{From: m.from, Cost: 1, Watch: func(string) func(string, int) { return func(string, int) {} }}.Checks(t.Context(), lim, onlyFrom(m.Models), m)
	ok(t, err)
	if len(notRun) > 0 {
		t.Errorf("not run: %v", notRun)
	}
	out := map[string]verification.Result{}
	for _, c := range all {
		if _, twice := out[c.Place]; twice {
			t.Errorf("%s has two results", c.Place)
		}
		out[c.Place] = c.Result
		t.Log(c.Text())
	}
	return out
}

// onlyFrom leaves the models their checks of where a value comes from.
func onlyFrom(models []*codemodel.Model) []*codemodel.Model {
	for _, m := range models {
		m.Checks = slices.DeleteFunc(m.Checks, func(c codemodel.Check) bool { return c.Form != codemodel.CheckNotFrom })
	}
	return models
}

// TestProveModels_programs: each place of the programs that may fail as their entry of the table says, and each place where something
// begins that has to be ended, has the result that stands beside it, and has it too where all is opened that there is: what a function
// alone or a call left out settles is not another with more of the program.
func TestProveModels_programs(t *testing.T) {
	engine(t)
	mark := regexp.MustCompile(`= (Gap|Not finished|Broken|Safe(?:: .*|, if .*)?)$`)
	for by, path := range each(marked(t)) {
		name := heldfixture.Name(path)
		t.Run(by+"/"+name, func(t *testing.T) {
			t.Parallel()
			language, _, _ := strings.Cut(name, "-")
			files, e := heldfixture.Read(t, path).Files, keptEngines(t)
			opened := []bool{false, true}
			if strings.HasSuffix(name, "-from") { // the graph follows a value: there is no more or less to open
				opened = opened[:1]
			}
			for _, all := range opened {
				var got map[string]verification.Result
				if len(opened) == 1 {
					got = cameFrom(t, language, files)
				} else {
					got = resultsOf(t, function.Checking{Engine: e, Room: 1 << 28, All: all}, language, files, failingBy(by))
					if by == divideByZero {
						maps.Copy(got, resultsOf(t, function.Checking{Engine: e, Room: 1 << 28, All: all}, language, files, ofBegun))
					}
				}
				marks := 0
				for file, text := range files {
					for i, line := range strings.Split(text, "\n") {
						want := mark.FindStringSubmatch(line)
						if want == nil {
							continue
						}
						marks++
						at := fmt.Sprintf("%s:%d", file, i+1)
						is := string(got[at].Status)
						if got[at].Reason != "" {
							is += ": " + got[at].Reason
						}
						for _, a := range got[at].RestsOn { // that two reads are one value is told from a result that needs no such thing
							if got[at].Status == verification.Safe && strings.HasPrefix(a.Text, "nothing else changes") {
								is += ", if " + a.Text
							}
						}
						if is != want[1] {
							t.Errorf("all opened %v, %s: %s, and the program says %s\n%+v", all, at, is, want[1], got[at])
						}
					}
				}
				if len(got) != marks {
					t.Errorf("%d places have a result, and the program says it of %d", len(got), marks)
				}
			}
		})
	}
}

// each gives each of the values with its key.
func each(of map[string][]string) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, key := range slices.Sorted(maps.Keys(of)) {
			for _, v := range of[key] {
				if !yield(key, v) {
					return
				}
			}
		}
	}
}

// TestProveModels_started: that the graph knows no way to a function is not that there is none. A place in one is not decided in either
// form of check (Not finished where the check is concluded, a Gap where it is a part of a proof), which names the function and each place where it is kept or given on as a value.
func TestProveModels_started(t *testing.T) {
	files := heldfixture.Read(t, repofile.Path(t, "cmd/regulus/testdata/runs/python-started-from.txtar")).Files
	got := cameFrom(t, "python", files)
	maps.Copy(got, resultsOf(t, function.Checking{Engine: engine(t), Room: 1 << 28}, "python", files, failingBy(divideByZero)))
	unknown := []string{noStart + ": steps.py:4"}
	held := append(slices.Clone(unknown), givenOn+": steps.py:14")
	none := []string{noStart + ": steps.py:9"}
	for at, is := range map[string]struct {
		status verification.Status
		lacks  []string
	}{
		"steps.py:5": {verification.NotFinished, held}, "steps.py:10": {verification.NotFinished, none}, "steps.py:18": {verification.Safe, nil},
		"steps.py:6": {verification.Gap, held}, "steps.py:11": {verification.Gap, none},
	} {
		var says []string
		for _, m := range got[at].Missing {
			if m.Kind == verification.LacksReach {
				says = append(says, m.What+": "+strings.Join(m.Places, ", "))
			}
		}
		if !slices.Equal(says, is.lacks) || got[at].Status != is.status {
			t.Errorf("%s: %s %q, want %s %q", at, got[at].Status, says, is.status, is.lacks)
		}
	}
}

// What a check says of a function that the graph knows no start of.
const (
	noStart = "what starts it: no start is known that comes to it"
	givenOn = "who runs it from here on, where it is kept or given on as a value"
)

// doubling is a program in which each of n functions calls the one before twice. The last calls lead to a division, or give
// what it divides by.
func doubling(n int, toTheDivision bool) map[string]string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"os\"\n\n")
	first, last := "\tif k > 3 {\n\t\treturn k\n\t}\n\treturn 1\n", fmt.Sprintf("10 / f%d(k)", n)
	if toTheDivision {
		first, last = "\treturn 10 / k\n", fmt.Sprintf("f%d(k)", n)
	}
	fmt.Fprintf(&b, "func f0(k int) int {\n%s}\n", first)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "func f%d(k int) int {\n\treturn f%d(k) + f%d(k+1)\n}\n", i, i-1, i-1)
	}
	fmt.Fprintf(&b, "func main() {\n\tk := len(os.Args)\n\tprint(%s)\n}\n", last)
	return map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": b.String()}
}

// TestProveModels_growth: a run has each function that leads to the check once, however many ways lead through it.
func TestProveModels_growth(t *testing.T) {
	e := keptEngine(t)
	of := map[int]*size{}
	for _, n := range []int{4, 8} {
		of[n] = &size{Engine: e}
		for at, is := range resultsOf(t, function.Checking{Engine: of[n], Room: 1 << 28}, "go", doubling(n, true), failingBy(divideByZero)) {
			t.Log(n, "functions:", at, is.Status, of[n].blocks, "blocks at most,", of[n].questions, "questions")
		}
	}
	if of[8].blocks > of[4].blocks*3 {
		t.Errorf("twice the functions make %d blocks of %d", of[8].blocks, of[4].blocks)
	}
}

// TestProveModels_room: where what is needed is more than a run may take, the place is not finished: it is named with the function
// in which there was no more room, and is neither safe nor said to lack a fact. It is so only where it had the room of all.
func TestProveModels_room(t *testing.T) {
	const little = 1 << 14
	m, _ := modelsOf(t, "go", doubling(4, false), 2, divisions)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	engines := keptEngines(t)
	for _, alone := range []int64{little, 1 << 28} {
		asked := 0
		p := function.Prover{Engine: engines, Cost: 1 << 20, Room: little, Alone: func() int64 { asked++; return alone },
			Watch: func(string) func(string, int) { return func(string, int) {} }}
		all, notRun, err := p.Checks(t.Context(), lim, m.Models, nil)
		ok(t, err)
		if len(all) != 1 || len(notRun) > 0 || asked != 1 {
			t.Fatalf("%d checks, not run %v, asked %d times what it may take alone", len(all), notRun, asked)
		}
		is := all[0]
		grew := slices.ContainsFunc(is.Missing, func(m verification.Missing) bool { return m.Kind == verification.LacksRoom && len(m.Places) == 1 })
		if is.Status != verification.NotFinished && alone == little || grew != (alone == little) {
			t.Errorf("with room for %d alone: %+v", alone, is)
		}
	}
}

// TestProveModels_full: a run counts some of what it takes, and not all. Where the memory of the program is used up it ends whatever it has
// counted: the place is asked again once nothing runs beside it, and is not finished, with its name, where that does not help either.
func TestProveModels_full(t *testing.T) {
	m, _ := modelsOf(t, "go", doubling(4, false), 2, divisions)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	engines := keptEngines(t)
	for _, still := range []bool{false, true} {
		var alone atomic.Bool
		p := function.Prover{Engine: engines, Cost: 1 << 20, Room: 1 << 28, Alone: func() int64 { alone.Store(true); return 1 << 28 },
			Full:  func() bool { return still || !alone.Load() },
			Watch: func(string) func(string, int) { return func(string, int) {} }}
		all, _, err := p.Checks(t.Context(), lim, m.Models, nil)
		ok(t, err)
		if len(all) != 1 || !alone.Load() || !all[0].Again {
			t.Fatalf("full to the end %v: %d checks, asked again alone: %v", still, len(all), alone.Load())
		}
		grew := slices.ContainsFunc(all[0].Missing, func(m verification.Missing) bool { return m.Kind == verification.LacksRoom && len(m.Places) == 1 })
		if grew != still {
			t.Errorf("full to the end %v: %+v", still, all[0])
		}
	}
}

// TestUsedUp: the memory of the program is used up where more is in use than it may take.
func TestUsedUp(t *testing.T) {
	if usedUp(1 << 40)() {
		t.Error("1 TB is used up")
	}
	if !usedUp(1 << 10)() {
		t.Error("1 KB is not")
	}
}

// stops is an engine whose question ends in a failure of its own, or in a panic.
type stops struct{ panics bool }

func (s stops) Ask(context.Context, function.Question) (function.Answer, error) {
	if s.panics {
		panic("the engine is gone")
	}
	return function.Answer{}, errors.New("its text: of a Other and a Other")
}

// TestProveModels_aCheckThatStops: a place whose check ends in a failure of its own is not finished and says why; the checks of the kind
// do not end with it, so the other places are answered.
func TestProveModels_aCheckThatStops(t *testing.T) {
	m, _ := modelsOf(t, "go", doubling(4, false), 2, divisions)
	lim, err := capacity.Effective(1<<30, 2)
	ok(t, err)
	for _, panics := range []bool{false, true} {
		p := function.Prover{Engine: stops{panics}, Cost: 1, Room: 1 << 28, Watch: func(string) func(string, int) { return func(string, int) {} }}
		all, _, err := p.Checks(t.Context(), lim, m.Models, nil)
		ok(t, err)
		if len(all) != 1 {
			t.Fatalf("%d checks", len(all))
		}
		said := slices.ContainsFunc(all[0].Missing, func(m verification.Missing) bool {
			return m.Kind == verification.LacksModel && strings.HasPrefix(m.What, "the check of it stopped: ")
		})
		if all[0].Status != verification.NotFinished || !said {
			t.Errorf("panics %v: %+v", panics, all[0].Result)
		}
	}
}
