package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// manyWays is a program that opens a thing, shuts on each of n ways that part and meet again one that may be the same, and shuts it
// on two ways of which control takes one: that needs values, so the graph alone does not say it.
func manyWays(n int) string {
	var b strings.Builder
	b.WriteString("package main\n\nimport \"os\"\n\ntype thing struct{ n int }\n\nfunc open() *thing { return &thing{} }\nfunc shut(t *thing) { t.n = 0 }\n\nfunc many(k int, others []*thing) {\n\tt := open()\n")
	for i := range n {
		fmt.Fprintf(&b, "\tif k == %d {\n\t\tshut(others[%d])\n\t}\n", i, i)
	}
	b.WriteString("\tif k > 0 {\n\t\tshut(t)\n\t}\n\tif k <= 0 {\n\t\tshut(t)\n\t}\n}\n\nfunc main() { many(len(os.Args), []*thing{open()}) }\n")
	return b.String()
}

// TestProveModels_manyWays: a place ends when its time is over, also where what is opened may be shut on many ways that part and meet: what
// it holds then is made of what it held before on each of them, and going through that once for each way through all of them has no end.
func TestProveModels_manyWays(t *testing.T) {
	t.Parallel()
	const document = `{ opens: ops(callee: ["open"], op: [Call]) { total complete rows(first: 100) { id place must: then(callee: ["shut"], claim: EveryPath, same: Result) { result witness } } } }`
	m, _ := madeIn(t, hold(t, "go", map[string]string{"main.go": manyWays(40)}), 2, document, true)
	lim, err := capacity.Effective(2<<30, 2)
	ok(t, err)
	p := function.Prover{Engine: engine(t), Cost: 1 << 20, Room: 1 << 28, Alone: func() int64 { return 1 << 28 }, Time: 5 * time.Second,
		Watch: func(string) func(string, int) { return func(string, int) {} }}
	p.Values = m.values
	ended := make(chan error, 1)
	go func() {
		_, _, err := m.checks(t.Context(), lim, p, m, nil)
		ended <- err
	}()
	select {
	case err := <-ended:
		ok(t, err)
	case <-time.After(time.Minute):
		t.Fatal("it goes on after its time of 5 seconds")
	}
	// Each call of shut may fail, and that leaves it open: so it is Safe if none does, or not finished in its time. No way is Broken.
	many := slices.IndexFunc(m.Judged, func(j function.Judged) bool { return strings.HasSuffix(j.Function, "many") })
	if many < 0 || m.Judged[many].Status != verification.SafeIf && m.Judged[many].Status != verification.NotFinished {
		t.Errorf("%d results, that of many at %d: %+v", len(m.Judged), many, m.Judged)
	}
}

// TestRules_interrupted: an interrupt while the engine is asked ends the rule and those after it at once, by an exit status that says so,
// and leaves no process of the engine, not even one that has ended and that nobody waited for.
func TestRules_interrupted(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(-1))
	pin := pinnedOf(t, transactions)
	all, err := verification.RuleFiles()
	ok(t, err)
	graph, err := ruleNamed(all, "rule 225")
	ok(t, err)
	proof, err := ruleNamed(all, "rule 135")
	ok(t, err)
	for name, run := range map[string]func(ctx context.Context, o options, to *strings.Builder) int{
		"one rule": func(ctx context.Context, o options, to *strings.Builder) int {
			return runRules(ctx, o, pin, readcmd.NewAnswers(pin.ClaimLeft), "rule 135", t.TempDir(), to)
		},
		"each rule": func(ctx context.Context, o options, to *strings.Builder) int {
			return runEachRule(ctx, o, []verification.RuleFile{graph, proof, graph}, to, func(ctx context.Context, r verification.RuleFile) ruleRun {
				return runInShort(ctx, o, pin, r, t.TempDir())
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			started := filepath.Join(dir, "started")
			silent := filepath.Join(dir, "engine") // it is asked and never answers
			ok(t, os.WriteFile(silent, []byte("#!/bin/sh\necho $$ >> "+started+"\nexec tail -f /dev/null\n"), 0o755))
			ctx, interrupt := context.WithCancel(t.Context())
			defer interrupt()
			o := options{Flags: readcmd.Flags{Claim: 1 << 30, Width: 2}, z3: z3{path: silent, time: 5 * time.Minute, memory: 1 << 28}, placeTime: 5 * time.Minute}
			var to strings.Builder
			ended := make(chan int, 1)
			go func() { ended <- run(ctx, o, &to) }()
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			late := time.After(time.Minute)
			for asked := false; !asked; {
				select {
				case <-tick.C:
					text, _ := os.ReadFile(started)
					asked = len(text) > 0
				case code := <-ended:
					t.Fatalf("it ended before the engine was asked: exit %d\n%s", code, to.String())
				case <-late:
					t.Fatal("the engine was not asked")
				}
			}
			interrupt()
			select {
			case code := <-ended:
				if code != readcmd.ExitFault {
					t.Errorf("exit %d", code)
				}
			case <-late:
				t.Fatal("it goes on after the interrupt")
			}
			if name == "each rule" && strings.Count(to.String(), "\n") != 1 {
				t.Errorf("want the line of the rule before and no other:\n%s", to.String())
			}
			text, err := os.ReadFile(started)
			ok(t, err)
			for _, line := range strings.Fields(string(text)) {
				pid, err := strconv.Atoi(line)
				ok(t, err)
				if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
					t.Errorf("the engine's process %d is still there: %v", pid, err)
				}
			}
		})
	}
}
