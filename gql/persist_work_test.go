package gql_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/registry"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// TestPersistRun_asksWhatMayAnswer: the persisted-data run asks for the origins of a receiver of no known type only where they can come
// to a library type with a rule for the method. each, find and update are methods with rules of a library whose objects no rule makes: a
// program that calls them on values of any kind is asked nothing, however many the calls, and what its store calls touch is
// found all the same. execute has a rule on what connect makes, and is asked for.
func TestPersistRun_asksWhatMayAnswer(t *testing.T) {
	t.Parallel()
	for _, n := range []int{4, 40} {
		var b strings.Builder
		b.WriteString("class Item < ActiveRecord::Base\nend\n")
		for i := range n {
			fmt.Fprintf(&b, "def f%d(rows, other)\n  Item.find(%d)\n  rows.each { |r| r.update(other.find(r)) }\n  rows.count\nend\n", i, i)
		}
		counts, rec := persistCounts(t, heldfixture.HoldRuby(t, map[string]string{"all.rb": b.String()}).Graph)
		require.Zero(t, counts["values whose origins were asked"], "%d functions", n)
		require.Len(t, rec.AccMode, n, "each find is an access")
	}
	counts, rec := persistCounts(t, heldfixture.Hold(t, map[string]string{"m.py": `import sqlite3

def make():
    return sqlite3.connect("x")

def read():
    con = make()
    return con.execute("SELECT name FROM items").fetchone()
`}).Graph)
	require.Positive(t, counts["values whose origins were asked"])
	require.NotEmpty(t, rec.AccMode, "the connection's own rule is found by where it comes from")
}

// TestPersistRun_wideDispatch: what a call through a parameter runs is worked out once for all its candidates, not again for each: the
// answer names them all, and one a candidate made a question through a wide dispatch cost their square.
func TestPersistRun_wideDispatch(t *testing.T) {
	t.Parallel()
	made := map[int]int64{}
	for _, n := range []int{4, 32} {
		var b strings.Builder
		b.WriteString("import sqlite3\n\nclass Base:\n    def make(self):\n        return None\n")
		for i := range n {
			fmt.Fprintf(&b, "\nclass F%d(Base):\n    def make(self):\n        return sqlite3.connect(\"%d\")\n", i, i)
		}
		b.WriteString("\ndef go(f: Base):\n    return f.make()\n\ndef read():\n    return go(F1()).execute(\"SELECT name FROM items\")\n")
		counts, rec := persistCounts(t, heldfixture.Hold(t, map[string]string{"m.py": b.String()}).Graph)
		require.NotEmpty(t, rec.AccMode)
		made[n] = counts["flow answers made"]
	}
	require.Positive(t, made[4])
	require.Equal(t, made[4], made[32])
}

// persistCounts makes the persisted-data record of gr again, with what the run counted.
func persistCounts(t *testing.T, gr *memgraph.Graph) (map[string]int64, *model.PersistRecord) {
	t.Helper()
	p := irun.NewProfile(func() time.Time { return time.Time{} }) // the counts alone are read
	gr.UseProfile(p)
	defer gr.UseProfile(nil)
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 2)
	require.NoError(t, err)
	gr.UseRelations(lim, t.TempDir())
	defer gr.UseRelations(nil, "")
	formats, err := registry.Formats()
	require.NoError(t, err)
	cat, err := registry.Catalogue()
	require.NoError(t, err)
	rec, err := pipeline.PersistRecord(t.Context(), gr, formats, cat)
	require.NoError(t, err)
	counts := map[string]int64{}
	for _, l := range p.Lines(model.StagePublish, "") {
		counts[strings.TrimSpace(l.Label)] += l.N
	}
	return counts, rec
}
