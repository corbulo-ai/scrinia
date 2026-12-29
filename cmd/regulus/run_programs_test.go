package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// TestPrograms_run runs the Go and Python programs themselves: nothing that is Safe fails as the entry of the table says,
// whatever a function is called with that others may call, and each that is Broken does. The models grow as they do for the product.
// A run does not find each wrong Safe: a program that ends at its first failure never comes to the next one. So each result is held
// against what the program says beside the place too: what it says is Broken must be Broken, and what it says is Safe must not be. That
// is so for the programs of Go and Python, and for those of C, C++, Java, Ruby, Rust, Solidity and TypeScript, which are not run.
func TestPrograms_run(t *testing.T) {
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	engine(t)
	programs := marked(t)
	says := regexp.MustCompile(`(?:= |// |/\* |# )(Safe|Broken)\b`)
	divided := []string{"callers", "function"}
	for _, in := range divided {
		programs[divideByZero] = append(programs[divideByZero], heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/"+in), "*.txtar")...)
	}
	folders := map[string]bool{}
	for _, path := range each(programs) {
		folders[filepath.Dir(path)] = true
	}
	buildGo(t, slices.Sorted(maps.Keys(folders))...)
	for by, path := range each(programs) {
		in, name := filepath.Base(filepath.Dir(path)), heldfixture.Name(path)
		language, _, _ := strings.Cut(name, "-")
		run := map[string]func(*testing.T, string, string, []string, bool, string) map[string][]string{"go": runGo, "python": runPython}[language]
		if run == nil && !slices.Contains(divided, in) { // TestProveModels_programs has them, with all that they say
			continue
		}
		runs := func(t *testing.T, dir string, from []string, goesOn bool, architecture string) map[string][]string {
			t.Helper()
			return run(t, saysOf[language][by], dir, from, goesOn, architecture)
		}
		t.Run(in+"/"+name, func(t *testing.T) {
			t.Parallel()
			files, e := heldfixture.Read(t, path).Files, keptEngine(t)
			found, starts := map[string][]verification.Found{}, map[string]map[string]bool{}
			m := begun(t, language, files, failing(by))
			for _, is := range m.Models {
				for _, c := range is.Checks {
					if c.By != by {
						continue
					}
					checked, err := function.Checking{Engine: e, Room: 1 << 28, Grower: m}.Check(t.Context(), is, c)
					ok(t, err)
					is, c := checked.Of, checked.Check
					in := is.Procedures[c.At[0].Procedure]
					at := in.Blocks[c.At[0].Block].Steps[c.At[0].Step].Of.Place
					found[at] = append(found[at], checked.Found...)
					if starts[at] == nil {
						starts[at] = map[string]bool{}
					}
					if checked.Alone {
						starts[at][in.Of.Place] = true
					}
					for _, p := range is.Procedures {
						if p.Callers != codemodel.None || len(p.Begins) > 0 {
							starts[at][p.Of.Place] = true
						}
					}
				}
			}
			for file, text := range files {
				for i, line := range strings.Split(text, "\n") {
					want, at := says.FindStringSubmatch(line), fmt.Sprintf("%s:%d", file, i+1)
					fs, has := found[at]
					if want == nil || !has {
						continue
					}
					is := verification.Decide(verification.Verdict{Status: verification.ToVerify}, fs)
					if broken := string(verification.Broken); (want[1] == broken) != (string(is.Status) == broken) {
						t.Errorf("%s is %s, and the program says %s\n%+v", at, is.Status, want[1], is)
					}
				}
			}
			if run == nil {
				return
			}
			dir := t.TempDir()
			for name, text := range files {
				if !strings.HasSuffix(name, "_test.go") {
					ok(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700))
					ok(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
				}
			}
			all := map[string]bool{}
			for _, of := range starts {
				maps.Copy(all, of)
			}
			from := slices.Sorted(maps.Keys(all))
			fails, passing, narrow := runs(t, dir, from, false, ""), map[string][]string{}, map[string][]string{}
			count := map[verification.Status]int{}
			for at, fs := range found {
				is := verification.Decide(verification.Verdict{Status: verification.ToVerify}, fs)
				count[is.Status]++
				stops := fails
				switch {
				case is.Status == verification.Gap:
					continue
				case is.Status == verification.Broken && len(is.Bits) > 0:
					if len(narrow) == 0 {
						narrow = runs(t, dir, from, true, "386")
					}
					stops = narrow
				case is.Status == verification.Broken:
					if len(passing) == 0 {
						passing = runs(t, dir, from, true, "")
					}
					stops = passing
				}
				if orderLeftOpen[in+"/"+name+" "+at] {
					continue
				}
				if len(is.Input) > 0 {
					t.Errorf("%s is Broken with %+v, and with that it is not run yet", at, is.Input)
				}
				failed := slices.ContainsFunc(slices.Collect(maps.Keys(starts[at])), func(s string) bool { return slices.Contains(stops[s], at) })
				if failed != (is.Status == verification.Broken) {
					t.Errorf("%s is %s, and that it fails (%s) when it is run from %v is %v", at, is.Status, by, slices.Sorted(maps.Keys(starts[at])), failed)
				}
			}
			t.Log(count, len(from), "functions run")
		})
	}
}

// orderLeftOpen are the places that are Broken by the order the graph has the operations in, where the language leaves the order
// open: in x/n + f(n-1) the compiler has f called first, which never comes back.
var orderLeftOpen = map[string]bool{"callers/go main.go:190": true}

// saysOf is what a language says where an operation fails as the entry of the table says.
var saysOf = map[string]map[string]string{
	"go": {divideByZero: "integer divide by zero", "NilDeref": "nil pointer dereference", "IndexRange": "index out of range",
		"NilMapWrite": "assignment to entry in nil map", "MakeSize": "makeslice: ", "NegativeShift": "negative shift amount"},
	"python": {divideByZero: "ZeroDivisionError", "IndexRange": "IndexError"},
}

// runPython gives by where it begins the places that fail and say so. In goesOn a statement that fails is passed over, for
// what is Broken rests on what comes before it not failing.
func runPython(t *testing.T, says, dir string, from []string, goesOn bool, _ string) map[string][]string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(dir, "main.py"))
	ok(t, err)
	args := []string{"-I", "testdata/calls.py", says, filepath.Join(dir, "main.py"), strconv.FormatBool(goesOn)}
	lines := map[string]string{}
	for _, at := range from {
		lines[at] = "0"
		if n, err := strconv.Atoi(strings.TrimPrefix(at, "main.py:")); err == nil && n > 0 && strings.HasPrefix(strings.Split(string(text), "\n")[n-1], "def ") {
			lines[at] = strconv.Itoa(n)
		}
		args = append(args, lines[at])
	}
	said, err := exec.CommandContext(t.Context(), "python3", args...).Output()
	ok(t, err)
	var fails map[string][]int
	ok(t, json.Unmarshal(said, &fails))
	out := map[string][]string{}
	for at, line := range lines {
		for _, n := range fails[line] {
			out[at] = append(out[at], fmt.Sprintf("main.py:%d", n))
		}
	}
	return out
}

var (
	callsAt = regexp.MustCompile(`(?m)^@call (\d+)$`)
	failsAt = regexp.MustCompile(`(?m)^@fail (\S+)`)
)

// runGo is as runPython, on a platform of the architecture, "" for that of the machine. The functions run beside each other, each in
// a process of its own, for some of their calls only wait to be ended.
func runGo(t *testing.T, says, dir string, from []string, goesOn bool, architecture string) map[string][]string {
	t.Helper()
	program, built := goBuilt.programs[filesIn(t, dir)]
	if !built {
		t.Fatal("the program is in no folder that buildGo is given")
	}
	from = slices.DeleteFunc(slices.Clone(from), func(at string) bool {
		return !slices.Contains(goBuilt.declared[program], at) // a function within one of these: whoever runs that runs it
	})
	way := wayToRun{goesOn, architecture}
	out := map[string][]string{}
	if len(from) == 0 {
		return out
	}
	units := make([]capacity.Unit, len(from))
	for i, at := range from {
		units[i].Name = at
	}
	lim, err := capacity.Effective(int64(1)<<30, len(from)) // the few functions of a program that was written for the test
	ok(t, err)
	ok(t, capacity.Ordered(t.Context(), lim, capacity.QuestionMemory, "functions of a program", units, nil, func(ctx context.Context, i int) ([]string, error) {
		return callGo(ctx, goBuilt.of[way], filepath.Join(goBuilt.in[way], program), program+"/"+from[i], says)
	}, func(i int, fails []string) error {
		out[from[i]] = fails
		return nil
	}))
	return out
}

// callGo calls the function with each of its inputs, and gives the places in the folder that fail and say so.
func callGo(ctx context.Context, binary, in, of, says string) (fails []string, err error) {
	// An actor beside the call that fails ends the program: the first place of its trace is where.
	endsAt := regexp.MustCompile(says + `(?s:.*?)\n\t(\S+:\d+)`)
	for next := 0; next >= 0; {
		run := exec.CommandContext(ctx, binary, "-test.run=^TestCalls$")
		run.Env = append(os.Environ(), "CALLS_OF="+of, fmt.Sprintf("CALLS_FROM=%d", next), "CALLS_DIR="+in, "CALLS_SAYS="+says)
		said, err := run.CombinedOutput()
		if of := (*exec.ExitError)(nil); err != nil && !errors.As(err, &of) {
			return nil, err
		}
		for _, m := range failsAt.FindAllSubmatch(said, -1) {
			fails = append(fails, string(m[1]))
		}
		if m := endsAt.FindSubmatch(said); m != nil {
			fails = append(fails, strings.TrimPrefix(string(m[1]), in+"/"))
		}
		ended := strings.Contains(string(said), "\n@end\n") // else the call ended the program, and the next one goes on
		begun := callsAt.FindAllSubmatch(said, -1)
		if len(begun) == 0 && ended {
			break
		}
		if len(begun) == 0 {
			return nil, fmt.Errorf("%s from %d: %w: %s", of, next, err, said)
		}
		if next, err = strconv.Atoi(string(begun[len(begun)-1][1])); err != nil {
			return nil, err
		}
		if next++; ended {
			next = -1
		}
	}
	return fails, nil
}

var (
	declares  = regexp.MustCompile(`^func (?:\((?:\w+ )?(\*?\w+)\) )?(\w+)\(`)
	callsOnly = regexp.MustCompile(`^(\t+)([\w.]+)\((.*)\)(\s*(?://.*)?)$`)
	comment   = regexp.MustCompile(`\s*//.*$`)
)

// changed is the text of a file, which has a statement on a line, with a body for each function that has none; its package and its
// functions by their line. In goesOn each statement that calls a function is passed over where that fails, and what is
// printed at once is printed apart.
func changed(text string, goesOn bool) (now, name string, functions map[int]string) {
	functions = map[int]string{}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if of, is := strings.CutPrefix(line, "package "); is {
			name = of
		}
		if m := declares.FindStringSubmatch(line); m != nil {
			functions[i+1] = m[2]
			if m[1] != "" {
				functions[i+1] = "(" + m[1] + ")." + m[2]
			}
			if of := comment.ReplaceAllString(line, ""); !strings.HasSuffix(of, "{") && !strings.HasSuffix(of, "}") { // it may give another number each time
				lines[i] = of + " { given++; return given % 3 }; var given int"
			}
		}
		if m := callsOnly.FindStringSubmatch(line); goesOn && m != nil && closed(m[3]) {
			passes := []string{m[3]}
			if strings.HasPrefix(m[2], "print") {
				passes = arguments(m[3])
			}
			lines[i] = m[1]
			for _, p := range passes {
				lines[i] += "once(func() { " + m[2] + "(" + p + ") }); "
			}
		}
	}
	return strings.Join(lines, "\n"), name, functions
}

// closed says whether each bracket of the text is closed in it: else the line is the end of a statement that begins above it.
func closed(of string) bool {
	depth := 0
	for _, c := range of {
		if strings.ContainsRune("([{", c) {
			depth++
		} else if strings.ContainsRune(")]}", c) {
			depth--
		}
		if depth < 0 {
			return false
		}
	}
	return depth == 0
}

// arguments are the parts between the commas that stand in no bracket.
func arguments(of string) []string {
	var out []string
	depth, from := 0, 0
	for i, c := range of {
		switch {
		case strings.ContainsRune("([{", c):
			depth++
		case strings.ContainsRune(")]}", c):
			depth--
		case c == ',' && depth == 0:
			out, from = append(out, of[from:i]), i+1
		}
	}
	return append(out, of[from:])
}
