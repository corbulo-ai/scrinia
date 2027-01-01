package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// toolchains names the machine's interpreter or compiler that the files of a fixture in the language are read with.
func toolchains(t *testing.T, language string) func(*indexer.Config) {
	t.Helper()
	program := func(name string) string {
		p, err := exec.LookPath(name)
		require.NoError(t, err)
		return p
	}
	shared, err := heldfixture.EmitterDir()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(shared, 0o755))
	return func(c *indexer.Config) {
		require.NoError(t, os.MkdirAll(c.Cache, 0o755))
		require.NoError(t, os.Symlink(shared, filepath.Join(c.Cache, "emitters"))) // each emitter is compiled once per machine
		switch language {
		case "python":
			c.Python = program("python3")
		case "java":
			c.Java = program("java")
		case "ruby":
			c.Ruby = program("ruby3.4")
		}
	}
}

// lockQuestions are the questions of a lock and what gives it back that read what object each lock is.
var lockQuestions = []string{
	`then(effect: [LockRelease], claim: EveryPath, same: Subject, assume: [OutsideReturns])`,
	`then(effect: [LockRelease], claim: SomePath, same: Subject, assume: [OutsideReturns])`,
	`then(effect: [LockAcquire], claim: SomePath, before: {effect: [LockRelease], same: Subject}, assume: [OutsideReturns])`,
}

// TestThen_listIsEachRow: a list's verdict of a row is the row's own, whatever other rows are beside it: the locks of a
// program and those of each of its functions, asked as a list and one by one, in every language whose locks have a
// subject, the rows decided side by side and one at a time.
func TestThen_listIsEachRow(t *testing.T) {
	t.Parallel()
	for _, language := range []string{"go", "python", "java", "ruby", "rust"} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			a := heldfixture.Read(t, filepath.Join("testdata", "locks", language+".txtar"))
			pin := pinnedWith(t, a.Files, toolchains(t, language))
			functions := listIsEachRow(t, pin, `effect: [LockAcquire], op: [Call]`, lockQuestions)
			require.Greater(t, functions, 3, "functions with locks")
			if language == "go" {
				listIsEachRow(t, pin, `callee: ["os.Open"]`, []string{
					`then(callee: ["os.File.Close"], claim: EveryPath, same: Result, assume: [OutsideReturns])`,
					`then(callee: ["os.File.Close"], claim: SomePath, same: Result)`})
			}
		})
	}
}

// listIsEachRow holds the verdicts of each question of the operations sel picks, asked of all of them and of those of
// each function as a list, to the verdict of each operation asked alone, and returns how many functions have some.
func listIsEachRow(t *testing.T, pin *held.Pin, sel string, questions []string) int {
	t.Helper()
	ledger, err := capacity.NewAnswers(1 << 30)
	require.NoError(t, err)
	m, err := ledger.Meter("the question", 1<<29)
	require.NoError(t, err)
	defer m.Close()
	widths := map[string]context.Context{"side by side": context.Background(), "one at a time": capacity.WithMeter(context.Background(), m)}
	owners := map[string]bool{}
	for _, then := range questions {
		var each struct {
			Data struct {
				Ops struct {
					Rows []struct {
						Place string
						Owner struct{ Name string }
						Then  struct{ Result string }
					}
				}
			}
		}
		ask(t, context.Background(), pin, fmt.Sprintf(`{ ops(%s) { rows(first: 1000) { place owner { name } %s { result } } } }`, sel, then), &each)
		alone := map[string]map[string][]string{"": {}} // the verdicts of the rows at each place, per function; "": of all
		for _, r := range each.Data.Ops.Rows {
			if alone[r.Owner.Name] == nil {
				alone[r.Owner.Name] = map[string][]string{}
			}
			for _, of := range []string{"", r.Owner.Name} {
				alone[of][r.Place] = append(alone[of][r.Place], r.Then.Result)
			}
			owners[r.Owner.Name] = true
		}
		for owner, want := range alone {
			for _, vs := range want {
				slices.Sort(vs)
			}
			in := sel
			if owner != "" {
				in += fmt.Sprintf(", owner: %q", owner)
			}
			for width, ctx := range widths {
				got := map[string][]string{}
				for _, g := range askList(t, ctx, pin, in, then) {
					for _, r := range g.Rows {
						got[r.Place] = append(got[r.Place], g.Key)
					}
				}
				for _, vs := range got {
					slices.Sort(vs)
				}
				require.Equal(t, want, got, "ops(%s) { %s }, %s", in, then, width)
			}
		}
	}
	return len(owners)
}

// TestThen_listSaysWhatTheProgramDoes: the verdicts of a list of locks are true of the program: a lock never given back is
// not held to be because one beside it is, where the list has the locks in another order than their objects (turns), and
// where the ways to both objects pass one helper (named).
func TestThen_listSaysWhatTheProgramDoes(t *testing.T) {
	t.Parallel()
	again := func(lock string) []string { return slices.Repeat([]string{lock}, 12) }
	for language, functions := range map[string]map[string]map[string][]string{
		"go": {
			"snapshot": {"Holds": {"b.mu.Lock()", "b.in.mu.RLock()"}},
			"leaves":   {"Refuted": {"b.mu.Lock()"}, "Holds": {"b.in.mu.Lock()"}},
			"crossed":  {"Refuted": {"b.mu.Lock()"}, "Holds": {"b.second.Lock()"}},
			"often":    {"Refuted": {"b.mu.Lock()"}, "Holds": again("b.second.Lock()")},
			"two":      {"Refuted": {"p.mu.Lock()"}, "Holds": {"q.mu.Lock()"}},
			"turns":    {"Refuted": {"first.Lock()"}, "Holds": again("other.Lock()")},
			"named":    {"Refuted": {"a.Lock()"}, "Holds": {"b.Lock()"}},
		},
		"python": {"turns": {"Refuted": {"first.acquire()"}, "Holds": again("other.acquire()")}},
		"java": {
			"turns": {"Refuted": {"first.lock();"}, "Holds": again("other.lock();")},
			"named": {"Refuted": {"a.lock();"}, "Holds": {"b.lock();"}},
		},
		"ruby": {"turns": {"Refuted": {"first.lock"}, "Holds": again("other.lock")}},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			a := heldfixture.Read(t, filepath.Join("testdata", "locks", language+".txtar"))
			pin := pinnedWith(t, a.Files, toolchains(t, language))
			for owner, want := range functions {
				got := map[string][]string{}
				for _, g := range askList(t, context.Background(), pin, fmt.Sprintf(`effect: [LockAcquire], op: [Call], owner: %q`, owner), lockQuestions[0]) {
					for _, r := range g.Rows {
						file, line, _ := strings.Cut(r.Place, ":")
						n, err := strconv.Atoi(line)
						require.NoError(t, err)
						got[g.Key] = append(got[g.Key], strings.TrimSpace(strings.Split(a.Files[file], "\n")[n-1]))
					}
				}
				for _, texts := range got {
					slices.Sort(texts)
				}
				for _, texts := range want {
					slices.Sort(texts)
				}
				require.Equal(t, want, got, owner)
			}
		})
	}
}

// TestOpsUnguardedBy_eachIndexIsItsOwn: of the indexes of one function, one is left out as checked only where its own list
// is: the check of the list beside it says nothing of it, whatever order the two are asked in.
func TestOpsUnguardedBy_eachIndexIsItsOwn(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package main

import "os"

func pick(bare, checked []string, i int) string {
	if len(checked) < 2 {
		return ""
	}
	s := bare[i]
` + strings.Repeat("\ts += checked[1]\n", 12) + `	return s
}

func main() { println(pick(os.Args, os.Environ(), len(os.Args))) }
`})
	var list struct {
		Data struct {
			Ops struct{ Rows []struct{ Place string } }
		}
	}
	ask(t, context.Background(), pin, `{ ops(mayPanic: [IndexRange], unguardedBy: Bounds) { rows(first: 100) { place } } }`, &list)
	require.Equal(t, []struct{ Place string }{{"m.go:9"}}, list.Data.Ops.Rows)
}

// ask answers document q on pin in a session of its own.
func ask(t *testing.T, ctx context.Context, pin *held.Pin, q string, into any) {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(ctx, gql.Config{Pin: pin, Session: sess}, q, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	require.NoError(t, json.Unmarshal([]byte(out), into), out)
}

type verdictGroup struct {
	Key  string
	Rows []struct{ Place string }
}

// askList are the verdict groups of question then of the operations sel picks, asked as a list.
func askList(t *testing.T, ctx context.Context, pin *held.Pin, sel, then string) []verdictGroup {
	t.Helper()
	var list struct {
		Data struct{ Ops struct{ Then []verdictGroup } }
	}
	ask(t, ctx, pin, fmt.Sprintf(`{ ops(%s) { %s { key rows(first: 1000) { place } } } }`, sel, then), &list)
	return list.Data.Ops.Then
}
