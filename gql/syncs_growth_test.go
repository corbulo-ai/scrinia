package gql_test

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// savesProgram is a program of n functions, each in a file of its own, that each replace a file and call the first of n functions which
// call each other in a row, all of them called by one function after another.
func savesProgram(n int) map[string]string {
	out := map[string]string{"go.mod": "module example.com/saves\n\ngo 1.22\n"}
	var b strings.Builder
	b.WriteString("package main\n\nfunc main() {\n")
	for i := range n {
		fmt.Fprintf(&b, "\tsave%d(\"d\", nil)\n", i)
		out[fmt.Sprintf("save%d.go", i)] = fmt.Sprintf(`package main

import (
	"os"
	"path/filepath"
)

func save%[1]d(dir string, data []byte) error {
	f, err := os.Create(filepath.Join(dir, "next%[1]d"))
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	step0(%[1]d)
	if err := f.Sync(); err != nil {
		return err
	}
	return os.Rename(filepath.Join(dir, "next%[1]d"), filepath.Join(dir, "now%[1]d"))
}
`, i)
	}
	b.WriteString("}\n")
	for i := range n {
		next := "print(x)"
		if i+1 < n {
			next = fmt.Sprintf("step%d(x + 1)", i+1)
		}
		fmt.Fprintf(&b, "\nfunc step%d(x int) {\n\tif x > %d {\n\t\tprint(x)\n\t}\n\t%s\n}\n", i, i, next)
	}
	out["main.go"] = b.String()
	return out
}

// syncsWork is the work of asking the syncs after the write of save0 in savesProgram(n), and after the rename for its directory.
func syncsWork(t *testing.T, n int) (work int64) {
	pin := pinned(t, savesProgram(n))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	own := &collect{}
	out, err := gql.Run(held.ObserveQueries(context.Background(), own), gql.Config{Pin: pin, Session: sess}, `{
		w: ops(callee: ["os.File.Write"], in: "save0.go") { rows { syncs { rows { op { place } } } } }
		r: ops(callee: ["os.Rename"], in: "save0.go") { rows { syncs(argument: 1, directory: true) { rows { op { place } } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	require.Contains(t, out, `"w":{"rows":[{"syncs":{"rows":[{"op":{"place":"save0.go:17"}}]}}]}`, out)
	own.mu.Lock()
	defer own.mu.Unlock()
	for _, e := range own.events {
		if e.Kind == indexer.EventQueryAnswered {
			work += e.Query.Expanded + e.Query.Scanned + int64(e.Query.Nodes)
		}
	}
	return work
}

// TestSyncs_workLinear: the syncs after one write are looked for in what the program runs after it: a program four times as large takes
// about four times the work (band 6). A question for each sync of the program, or one that goes on from each caller by itself, takes
// sixteen times.
func TestSyncs_workLinear(t *testing.T) {
	t.Parallel()
	var small, large int64
	t.Run("sizes", func(t *testing.T) {
		t.Run("4", func(t *testing.T) { t.Parallel(); small = syncsWork(t, 4) })
		t.Run("16", func(t *testing.T) { t.Parallel(); large = syncsWork(t, 16) })
	})
	t.Logf("4 functions: %d, 16 functions: %d", small, large)
	require.LessOrEqual(t, large, 6*small)
}

// syncsAsks ask the syncs after each write, and those of the directory after each rename.
var syncsAsks = []string{
	`{ ops(callee: ["os.File.Write"]) { rows(first: 100) { place syncs { complete gaps { place at read } rows { op { place } calledAt { place } syncCalledAt { place } } } } } }`,
	`{ ops(callee: ["os.Rename"]) { rows(first: 100) { place syncs(argument: 1, directory: true) { complete gaps { place at read } rows { op { place } calledAt { place } syncCalledAt { place } } } } } }`,
}

// askSyncs is the answer of rd to one of syncsAsks, as text, and the facts followed for what runs after its operations.
func askSyncs(ctx context.Context, rd query.Reader, ask string) (answer string, followed int64, err error) {
	sess, err := gql.OpenSession("")
	if err != nil {
		return "", 0, err
	}
	own := &collect{}
	answer, err = gql.Run(held.ObserveQueries(ctx, own), gql.Config{Reader: rd, Session: sess}, ask, gql.JSON)
	own.mu.Lock()
	defer own.mu.Unlock()
	for _, e := range own.events {
		if e.Kind == indexer.EventQueryAnswered && e.Query.Name == "what comes after it" {
			followed += e.Query.Expanded
		}
	}
	return answer, followed, err
}

// notKept asks every question without its kept lane and with every break listed.
type notKept struct{ query.Reader }

func (r notKept) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	w.Text = bytes.ReplaceAll(w.Text, []byte(`"kept":"after",`), nil)
	w.Text = bytes.ReplaceAll(w.Text, []byte(`"firstBreaks":true,`), nil)
	return r.Reader.Run(ctx, w)
}

// TestSyncs_keptOnce: what runs after an operation is followed once for all the writes of a program, and each answers what it answers with
// nothing kept. A program three times as large has three times the writes, and is followed about three times as far (band 5); with each
// write on its own it is followed about eight times as far.
func TestSyncs_keptOnce(t *testing.T) {
	t.Parallel()
	const small, large = 2, 6
	// by the number of writes, the answer and the facts followed: with what is kept, and with each write on its own
	var answers [large + 1][2]string
	var followed [large + 1][2]int64
	t.Run("sizes", func(t *testing.T) {
		for _, n := range []int{small, large} {
			t.Run(strconv.Itoa(n), func(t *testing.T) {
				t.Parallel()
				rd := pinned(t, savesProgram(n)).Internal().Reader
				for i, asked := range []query.Reader{rd, notKept{rd}} {
					t.Run([]string{"kept", "alone"}[i], func(t *testing.T) {
						t.Parallel()
						var err error
						answers[n][i], followed[n][i], err = askSyncs(context.Background(), asked, syncsAsks[0])
						require.NoError(t, err, answers[n][i])
					})
				}
			})
		}
	})
	t.Logf("followed for %d writes: %d, for %d: %d; each on its own: %d, %d", small, followed[small][0], large, followed[large][0], followed[small][1], followed[large][1])
	require.Equal(t, answers[small][1], answers[small][0])
	require.Equal(t, answers[large][1], answers[large][0])
	require.Positive(t, followed[small][0])
	require.LessOrEqual(t, followed[large][0], 5*followed[small][0])
	require.Greater(t, followed[large][1], 6*followed[small][1], "the program is one whose writes share what runs after them")
}
