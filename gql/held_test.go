package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// keptAnswers holds the answers documents leave, as the graph service does for one generation, without a bound.
type keptAnswers struct {
	m           map[string]*gql.HeldAnswer
	taken, left int
}

func newKeptAnswers() *keptAnswers { return &keptAnswers{m: map[string]*gql.HeldAnswer{}} }

func (k *keptAnswers) Take(key string) *gql.HeldAnswer {
	a, ok := k.m[key]
	if !ok {
		return nil
	}
	delete(k.m, key)
	k.taken++
	return a
}

func (k *keptAnswers) Leave(a *gql.HeldAnswer) {
	k.m[a.Key()] = a
	k.left++
}

// madeReader counts what the reader made for a document: every node of every answer it returned. Making a list's
// answer costs its nodes, so this is the work a document did on the generation.
type madeReader struct {
	query.Reader
	nodes int
}

func (m *madeReader) count(s *query.Section, err error) (*query.Section, error) {
	if s != nil {
		m.nodes += len(s.Nodes)
	}
	return s, err
}

func (m *madeReader) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	return m.count(m.Reader.Run(ctx, w))
}

func (m *madeReader) On(ctx context.Context, earlier *query.Section, w query.Written) (*query.Section, error) {
	return m.count(m.Reader.On(ctx, earlier, w))
}

func (m *madeReader) Group(ctx context.Context, earlier *query.Section, g query.GroupSpec) (*query.Section, error) {
	return m.count(m.Reader.Group(ctx, earlier, g))
}

func (m *madeReader) Aggregate(ctx context.Context, a query.AggregateSpec) (*query.Section, error) {
	return m.count(m.Reader.Aggregate(ctx, a))
}

func (m *madeReader) Neighbours(ctx context.Context, handles, families []string, dir query.Direction) (*query.Section, error) {
	return m.count(m.Reader.Neighbours(ctx, handles, families, dir))
}

// pagedList is one list the insights read page by page (backend-go/internal/codegraph/insights/compute.go): the
// fields on the path to it, the list's own fields asked with its first page, and each row's fields.
type pagedList struct {
	path  []string
	first string // the list's fields asked with the first page only
	rows  string
}

// The lists the insights page through, asked with the fields the insights ask.
var insightLists = map[string]pagedList{
	"functions": {path: []string{"functions(tests: true)"}, first: "complete gaps { kind reason place at read }",
		rows: "name place kind exported fileClass complexity lines nesting params fanOut language unit role asserts doubles sleeps tested reached synthetic"},
	"types": {path: []string{"types"}, first: "complete gaps { kind reason place at read }",
		rows: "name place kind inherits { total complete rows(first: 1000000) { name place kind } }"},
	"files": {path: []string{"files"}, first: "complete gaps { kind reason place at read }",
		rows: "path origin class language nonBlank unit roles"},
	"units": {path: []string{"units"}, first: "complete gaps { kind reason place at read }",
		rows: "name package origin language exported edges { total complete rows(first: 1000000) { class target exactSites dispatchSites imported } } effects { total rows(first: 1000000) { class effect sites callables openSites } }"},
	"relations": {path: []string{"files(origin: Repository)", "relations"}, first: "complete gaps { kind reason place }",
		rows: "from to via count calls { total rows(first: 1000000) { calleeCount { total exported } } }"},
}

// listPage is one page of a list: its total, its first page's list fields, and its rows as they were answered.
type listPage struct {
	Total    int               `json:"total"`
	Complete *bool             `json:"complete"`
	Gaps     []json.RawMessage `json:"gaps"`
	Rows     []json.RawMessage `json:"rows"`
}

// readPage answers rows [after, after+first) of l in one document (first 0: every row), with the list's own fields
// when after is 0.
func readListPage(t *testing.T, cfg gql.Config, l pagedList, first, after int) listPage {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	cfg.Session = sess
	fields := "total"
	if after == 0 {
		fields += " " + l.first
	}
	rows := fmt.Sprintf(`rows(first: 1000000000) { %s }`, l.rows)
	if first > 0 {
		rows = fmt.Sprintf(`rows(first: %d, after: "%d") { %s }`, first, after, l.rows)
	}
	doc := fields + " " + rows
	for i := len(l.path) - 1; i >= 0; i-- {
		doc = l.path[i] + " { " + doc + " }"
	}
	out, err := gql.Run(context.Background(), cfg, "{ "+doc+" }", gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []json.RawMessage          `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	raw := json.RawMessage(nil)
	obj := answer.Data
	for i, field := range l.path {
		name, _, _ := strings.Cut(field, "(")
		raw = obj[name]
		if i < len(l.path)-1 {
			require.NoError(t, json.Unmarshal(raw, &obj))
		}
	}
	var p listPage
	require.NoError(t, json.Unmarshal(raw, &p))
	return p
}

// readPaged reads every row of l in pages of size rows, as the insights do.
func readPaged(t *testing.T, cfg gql.Config, l pagedList, size int) listPage {
	t.Helper()
	var all listPage
	for after := 0; ; {
		p := readListPage(t, cfg, l, size, after)
		if after == 0 {
			all.Total, all.Complete, all.Gaps = p.Total, p.Complete, p.Gaps
		}
		require.Equal(t, all.Total, p.Total, "the list's total changed between pages")
		all.Rows = append(all.Rows, p.Rows...)
		after += len(p.Rows)
		if after >= all.Total || len(p.Rows) == 0 {
			break
		}
	}
	return all
}

// TestHeldAnswers_pagesAnswerAsOneDocument: every list the insights page through answers, page by page with the
// answers left between documents, exactly what one document answering every row answers; and the pages made the
// list's answer once, where without held answers each page made it again.
func TestHeldAnswers_pagesAnswerAsOneDocument(t *testing.T) {
	t.Parallel()
	files := relationFiles(12)
	for p := range 8 { // units enough to page
		for k, v := range manyFunctions(10, 5) {
			if k != "go.mod" {
				files[fmt.Sprintf("p%d/%s", p, k)] = strings.Replace(v, "package m", fmt.Sprintf("package p%d", p), 1)
			}
		}
	}
	pin := pinned(t, files)
	for name, l := range insightLists {
		t.Run(name, func(t *testing.T) {
			whole := readListPage(t, gql.Config{Pin: pin}, l, 0, 0)
			require.Len(t, whole.Rows, whole.Total)
			require.Greater(t, whole.Total, 6, "the list has rows enough to page")
			size := max(1, whole.Total/7) // about 7 pages

			alone := &madeReader{Reader: pin.Internal().Reader}
			again := readPaged(t, gql.Config{Reader: alone}, l, size)
			require.Equal(t, whole, again, "pages without held answers")

			kept := newKeptAnswers()
			shared := &madeReader{Reader: pin.Internal().Reader}
			paged := readPaged(t, gql.Config{Reader: shared, Held: kept}, l, size)
			require.Equal(t, whole, paged, "pages with held answers")
			pages := (whole.Total + size - 1) / size
			// each page after the first takes the list's answer and its parent lists' (the files whose relations are
			// listed)
			require.Equal(t, (pages-1)*len(l.path), kept.taken, "answers taken")
			require.Empty(t, kept.m, "the last page leaves nothing: no row follows it")

			// the list alone: a document asking its total makes its answer and nothing else
			list := &madeReader{Reader: pin.Internal().Reader}
			doc := "total"
			for i := len(l.path) - 1; i >= 0; i-- {
				doc = l.path[i] + " { " + doc + " }"
			}
			sess, err := gql.OpenSession("")
			require.NoError(t, err)
			out, err := gql.Run(context.Background(), gql.Config{Reader: list, Session: sess}, "{ "+doc+" }", gql.JSON)
			require.NoError(t, err, out)
			// each page after the first took the list's answer instead of making it again; the rows' own reads are the
			// same either way
			saved := alone.nodes - shared.nodes
			require.Equal(t, (pages-1)*list.nodes, saved,
				"nodes made without held answers %d, with %d, by the list alone %d, pages %d", alone.nodes, shared.nodes, list.nodes, pages)
		})
	}
}

// manyFunctions is a package of n functions in files of perFile, each calling the next.
func manyFunctions(n, perFile int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for f := 0; f*perFile < n; f++ {
		var b strings.Builder
		b.WriteString("package m\n\n")
		for i := f * perFile; i < min(n, (f+1)*perFile); i++ {
			fmt.Fprintf(&b, "// F%[1]d calls F%[2]d.\nfunc F%[1]d(x int) int {\n\tif x > 0 {\n\t\treturn F%[2]d(x - 1)\n\t}\n\treturn x\n}\n\n", i, (i+1)%n)
		}
		files[fmt.Sprintf("f%04d.go", f)] = b.String()
	}
	return files
}

// TestHeldAnswers_pagingGrowsLinearly: reading a list of n functions in pages of a fixed size makes work linear in n
// with held answers: the list's answer is made once and each page makes its own rows. Without them every page made
// the whole list, n/size times n (the sentry generation's 146,000 functions: 58 pages of about 28 s each). Work is
// the nodes the reader made.
func TestHeldAnswers_pagingGrowsLinearly(t *testing.T) {
	t.Parallel()
	const size = 25
	l := insightLists["functions"]
	work := map[int][2]int{}
	for _, n := range []int{100, 400} {
		pin := pinned(t, manyFunctions(n, 50))
		alone := &madeReader{Reader: pin.Internal().Reader}
		readPaged(t, gql.Config{Reader: alone}, l, size)
		shared := &madeReader{Reader: pin.Internal().Reader}
		readPaged(t, gql.Config{Reader: shared, Held: newKeptAnswers()}, l, size)
		work[n] = [2]int{shared.nodes, alone.nodes}
	}
	t.Logf("nodes made (held answers, none): %v", work)
	// 4x the rows: linear work grows 4x, the old quadratic work 16x
	require.LessOrEqual(t, work[400][0], 5*work[100][0], "work with held answers grows linearly: %v", work)
	require.GreaterOrEqual(t, work[400][1], 12*work[100][1], "work without held answers grew quadratically: %v", work)
}

// TestHeldAnswerBytes_coverTheHeap: what a held answer is charged (HeldAnswer.Bytes) covers what holding it keeps on
// the heap, for the lists the insights page through: the functions list, and the relations list with the files list
// and the callable index its rows read.
func TestHeldAnswerBytes_coverTheHeap(t *testing.T) {
	pin := pinned(t, relationFiles(150))
	for _, name := range []string{"functions", "relations"} {
		l := insightLists[name]
		readListPage(t, gql.Config{Pin: pin}, l, 1, 0) // what the reader builds once per generation, built
		before := liveHeap()
		kept := newKeptAnswers()
		readListPage(t, gql.Config{Pin: pin, Held: kept}, l, 1, 0)
		held := liveHeap() - before
		var charged int64
		for _, a := range kept.m {
			charged += a.Bytes()
		}
		t.Logf("%s: %d answers held, %d bytes on the heap, %d charged", name, len(kept.m), held, charged)
		require.NotEmpty(t, kept.m)
		require.GreaterOrEqual(t, charged, held, "%s: the charge covers the heap", name)
		require.LessOrEqual(t, charged, 4*max(held, 1<<16), "%s: the charge is near the heap", name)
		runtime.KeepAlive(kept)
	}
}

// liveHeap is the heap's live bytes after a collection.
func liveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
