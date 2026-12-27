// Command gate is the one check of the index: it builds and vets the index, checks formatting and the
// generated files, runs golangci-lint, then runs the whole suite (under -race but for the static rule tests) with
// -json and an explicit -timeout (testTimeout), and fails when any step or test fails or a test binary hangs. It
// prints the count of fixture "defect" lines (known wrong answers kept green) per testdata directory, and lists every
// stale defect — a defect line whose answer now passes, which its grader fails with a "stale defect: " message. The
// suite's and each test's time are reported against their budgets, never a reason to fail: under t.Parallel and
// -race a test's elapsed time measures waiting for CPU as much as the test, so it moves with machine load.
// Run it from the root of the repository:
//
//	go run ./internal/internal/gate
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var packages = []string{"./..."}

func main() {
	suiteBudget := flag.Duration("suite-budget", 3*time.Minute, "wall-time budget of the whole suite (TR1); reported, never failed on")
	testBudget := flag.Duration("test-budget", 30*time.Second, "time budget of any single test; reported, never failed on")
	lint := flag.String("lint", "golangci-lint", "golangci-lint binary; empty skips linting")
	flag.Parse()
	ok := true
	for _, step := range []struct {
		name string
		args []string
	}{
		{"build", append([]string{"go", "build"}, packages...)},
		{"vet", append([]string{"go", "vet"}, packages...)},
		{"generated files", []string{"go", "run", "./internal/internal/modelgen", "-dir", "internal/model", "-check"}},
	} {
		ok = runStep(step.name, step.args) && ok
	}
	ok = gofmt() && ok
	if *lint != "" {
		ok = runStep("golangci-lint", append([]string{*lint, "run"}, packages...)) && ok
	}
	ok = defects() && ok
	ok = tests(*suiteBudget, *testBudget) && ok
	if !ok {
		fmt.Println("gate: FAIL")
		os.Exit(1)
	}
	fmt.Println("gate: PASS")
}

func runStep(name string, args []string) bool {
	start := time.Now()
	cmd := exec.Command(args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Printf("%-16s FAIL (%s)\n%s\n", name, time.Since(start).Round(time.Millisecond), out)
		return false
	}
	fmt.Printf("%-16s ok   (%s)\n", name, time.Since(start).Round(time.Millisecond))
	return true
}

// gofmt checks the formatting of every Go file but those of internal/third_party: they are foreign code, and its
// grammar examples are unformatted on purpose.
func gofmt() bool {
	var files []string
	for _, root := range []string{"internal", "cmd", "gql", "held", "indexer", "libfetch", "scope", "fanout"} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p == filepath.Join("internal", "third_party") {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(p) == ".go" {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			fmt.Printf("%-16s FAIL\n%v\n", "gofmt", err)
			return false
		}
	}
	out, err := exec.Command("gofmt", append([]string{"-l"}, files...)...).CombinedOutput()
	if err != nil || len(bytes.TrimSpace(out)) > 0 {
		fmt.Printf("%-16s FAIL\n%s%v\n", "gofmt", out, err)
		return false
	}
	fmt.Printf("%-16s ok\n", "gofmt")
	return true
}

// defectMark starts every "defect" line of a fixture (internal/fixture's form and the entries,
// coverage and summary forms alike): a known wrong answer kept green until its fix.
const defectMark = "defect "

// staleMark starts the failure message of every grader of a defect line whose answer now passes.
const staleMark = "stale defect: "

// defects prints the count of defect lines per testdata directory of the index.
func defects() bool {
	counts, err := defectCounts("internal")
	if err != nil {
		fmt.Printf("%-16s FAIL\n%v\n", "defect lines", err)
		return false
	}
	dirs := make([]string, 0, len(counts))
	total := 0
	for d, n := range counts {
		dirs = append(dirs, d)
		total += n
	}
	sort.Strings(dirs)
	fmt.Printf("%-16s %d in %d directories\n", "defect lines", total, len(dirs))
	for _, d := range dirs {
		fmt.Printf("  %4d %s\n", counts[d], d)
	}
	return true
}

// defectCounts counts the defect lines of every file under a testdata directory below root, by the file's directory
// (a directory holding its own go.mod, a vendored foreign module, is skipped).
func defectCounts(root string) (map[string]int, error) {
	counts := map[string]int{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.Contains(filepath.ToSlash(p), "/testdata/") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimLeft(l, " \t"), defectMark) {
				counts[filepath.Dir(p)]++
			}
		}
		return nil
	})
	return counts, err
}

// staleDefects are the stale-defect messages in the failed tests' output, deduplicated and sorted.
func staleDefects(failed map[string][]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, lines := range failed {
		for _, l := range lines {
			for _, part := range strings.Split(l, "\n") {
				i := strings.Index(part, staleMark)
				if i < 0 {
					continue
				}
				m := strings.TrimSpace(part[i:])
				if !seen[m] {
					seen[m] = true
					out = append(out, m)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

type event struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

type timing struct {
	name string
	d    time.Duration
}

// tests runs the suite once under -race and reports its timings against the budgets.
// noRace are the packages tested without the race detector: static analysis of the source with no concurrency
// of its own, where -race only multiplies the type-checking time.
var noRace = map[string]bool{"github.com/corbulo-ai/scrinia/internal/conformance": true}

func tests(suiteBudget, testBudget time.Duration) bool {
	start := time.Now()
	list, err := exec.Command("go", append([]string{"list"}, packages...)...).Output()
	if err != nil {
		fmt.Println("tests: go list:", err)
		return false
	}
	var raced, plain []string
	for _, p := range strings.Fields(string(list)) {
		if noRace[p] {
			plain = append(plain, p)
		} else {
			raced = append(raced, p)
		}
	}
	times, failed, ok := runTests(append([]string{"-race"}, raced...))
	t2, f2, ok2 := runTests(plain)
	times, ok = append(times, t2...), ok && ok2
	for id, out := range f2 {
		failed[id] = out
	}
	return report(start, times, failed, ok, suiteBudget, testBudget)
}

// testTimeout is go test's -timeout for each package's test binary: past it the binary panics, naming the tests still
// running, and the gate fails on that as on any failure. It replaces Go's default of 10 minutes, a hidden budget that
// failed the gate with no test failing. Derivation: the slowest binary is internal/e2e under -race, measured
// (whole package, -count=1, 2026-11-19) at 441 s (load 6→65), 492 s (load 30→150) and 507 s (load 148→57); between
// load 5 and load 150 its tests ran 12-16 times slower than alone, so load alone moves it by that much again at most
// within the observed range. Four times the slowest measured run (2028 s), rounded up to 35 minutes, is beyond any
// load measured here; a binary still running then is hung, not slow.
const testTimeout = 35 * time.Minute

// runTests runs go test -json over args and returns every top-level test's time and the failures.
func runTests(args []string) ([]timing, map[string][]string, bool) {
	failed := map[string][]string{}
	cmd := exec.Command("go", append([]string{"test", "-count=1", "-json", "-timeout", testTimeout.String()}, args...)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Println("tests: ", err)
		return nil, failed, false
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		fmt.Println("tests: ", err)
		return nil, failed, false
	}
	var times []timing
	output := map[string][]string{}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		id := e.Package + " " + e.Test
		switch e.Action {
		case "output":
			output[id] = append(output[id], e.Output)
		case "pass", "fail":
			if e.Test != "" && !strings.Contains(e.Test, "/") {
				times = append(times, timing{id, time.Duration(e.Elapsed * float64(time.Second))})
			}
			if e.Action == "fail" {
				failed[id] = output[id]
			}
		}
	}
	waitErr := cmd.Wait()
	if waitErr != nil && len(failed) == 0 {
		fmt.Printf("go test: %v\n%s", waitErr, stderr.String())
	}
	return times, failed, waitErr == nil
}

// report prints the suite's outcome and its timings; only test failures decide it, the budgets are report lines.
func report(start time.Time, times []timing, failed map[string][]string, ok bool, suiteBudget, testBudget time.Duration) bool {
	wall := time.Since(start)
	sort.Slice(times, func(i, j int) bool { return times[i].d > times[j].d })
	ok = ok && len(failed) == 0
	for id, out := range failed {
		fmt.Printf("FAIL %s\n%s", id, strings.Join(out, ""))
	}
	if stale := staleDefects(failed); len(stale) > 0 {
		ok = false
		fmt.Printf("%-16s %d answered right now (delete their defect mark)\n", "stale defects", len(stale))
		for _, m := range stale {
			fmt.Printf("  %s\n", m)
		}
	}
	fmt.Printf("%-16s %d tests, suite %s (budget %s)\n", "tests", len(times), wall.Round(time.Millisecond), suiteBudget)
	for i, t := range times {
		if i >= 5 {
			break
		}
		fmt.Printf("  slowest %s %s\n", t.name, t.d.Round(time.Millisecond))
	}
	if wall > suiteBudget {
		fmt.Printf("suite took %s, over its budget %s (report only)\n", wall.Round(time.Millisecond), suiteBudget)
	}
	for _, t := range times {
		if t.d > testBudget {
			fmt.Printf("%s took %s, over the single-test budget %s (report only)\n", t.name, t.d.Round(time.Millisecond), testBudget)
		}
	}
	return ok
}
