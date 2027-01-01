package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/component"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// everyLock asks for the locks and what else is waited for, with whoever acts on it.
const everyLock = "{ syncObjects { total complete rows(first: 1000) { id name place } } }"

// statesOfWaits is far more than one of these programs has.
const statesOfWaits = 20000

// waitsOf are the models of the program with only their checks that a wait ends, and the results of these by place.
func waitsOf(t *testing.T, language string, files map[string]string, document string) map[string]function.CheckedPlace {
	t.Helper()
	m := begun(t, language, files, document)
	for _, is := range m.Models {
		is.Checks = slices.DeleteFunc(is.Checks, func(c codemodel.Check) bool { return c.Form != codemodel.CheckWaits })
	}
	e := lockEngine(t)
	defer machine(t)()
	lim, err := capacity.Effective(1<<30, 1)
	ok(t, err)
	waits := component.Waits{Engine: e, States: statesOfWaits, Watch: func(locks string) func(functions, steps, states int) {
		return func(functions, steps, states int) {
			t.Logf("%s: %d functions, %d steps, %d states", locks, functions, steps, states)
		}
	}}
	all, notRun, err := function.Prover{Waits: waits.Check, Cost: 1}.Checks(t.Context(), lim, m.Models, m)
	ok(t, err)
	if len(notRun) > 0 {
		t.Errorf("not run: %v", notRun)
	}
	out := map[string]function.CheckedPlace{}
	for _, c := range all {
		out[c.Place] = c
	}
	return out
}

// TestWaits_programs: of each place that a program marks, whether a wait there ends is what the mark says.
func TestWaits_programs(t *testing.T) {
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	t.Run("programs", aProgramEach)
}

// TestWaits_candidates: a call that may run others than the functions that the graph names is a gap that names these.
func TestWaits_candidates(t *testing.T) {
	path := repofile.Path(t, "cmd/regulus/testdata/waits/java-candidates.txtar")
	got := waitsOf(t, "java", heldfixture.Read(t, path).Files, everyLock)
	at := "Counter.java:11"
	is := got[at]
	if len(is.Missing) == 0 || !strings.HasSuffix(is.Missing[0].What, "which function runs is not known; the graph names java/program.Counter.next") {
		t.Errorf("the gap at %s names the function Counter.next that the call may run, and it is\n%s", at, is.Text())
	}
}

// TestWaits_unnamed: a call of which the graph has only the word that stands there is a gap that names no function.
func TestWaits_unnamed(t *testing.T) {
	got := waitsOf(t, "python", map[string]string{"main.py": `import threading

lock = threading.Lock()


def tell(who):
    with lock:
        who.told()


tell(input())
`}, everyLock)
	at := "main.py:7"
	is := got[at]
	if len(is.Missing) == 0 || !strings.HasSuffix(is.Missing[0].What, "which function runs is not known") {
		t.Errorf("the gap at %s names no function, and it is\n%s", at, is.Text())
	}
}

func aProgramEach(t *testing.T) {
	mark := regexp.MustCompile(`(?://|#|/\*) = (Broken|Safe if|Safe|Not finished)(?:: (.*?))?\s*(?:\*/)?$`)
	for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/waits"), "*.txtar") {
		name := heldfixture.Name(path)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			language, _, _ := strings.Cut(name, "-")
			files := heldfixture.Read(t, path).Files
			got := waitsOf(t, language, files, everyLock)
			for file, text := range files {
				for i, line := range strings.Split(text, "\n") {
					want := mark.FindStringSubmatch(line)
					if want == nil {
						continue
					}
					at := fmt.Sprintf("%s:%d", file, i+1)
					is := got[at]
					open := is.Missing
					if is.Status == verification.SafeIf { // what it names is not missing for the result, but taken for granted by it
						open = nil
						for _, way := range is.Granted {
							open = append(open, way.All...)
						}
					}
					if string(is.Status) != want[1] || want[2] != "" && (len(open) == 0 || string(open[0].Kind) != want[2]) || is.Status == verification.SafeIf && len(is.Granted) == 0 {
						t.Errorf("the program says of %s %s %s, and it is\n%s", at, want[1], want[2], is.Text())
					}
				}
			}
		})
	}
}
