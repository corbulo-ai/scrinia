package link

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestStableSorted: the order is a stable sort's: equal rows stay as they were.
func TestStableSorted(t *testing.T) {
	type row struct{ key, at int }
	rnd := rand.New(rand.NewSource(1)) //nolint:gosec // a fixed sequence of test rows
	for _, n := range []int{0, 1, 2, 50, 3000} {
		rows := make([]row, n)
		for i := range rows {
			rows[i] = row{key: rnd.Intn(n/4 + 1), at: i}
		}
		want := append([]row{}, rows...)
		sort.SliceStable(want, func(i, j int) bool { return want[i].key < want[j].key })
		require.Equal(t, want, stableSorted(rows, func(a, b *row) int { return a.key - b.key }))
	}
}

// TestNominalRows: each type is given its own completeness rows, and an interface's or abstract type's row is not among them.
func TestNominalRows(t *testing.T) {
	l := &linker{}
	k := func(i int) model.KeyHash { return digest([]byte(fmt.Sprint(i))) }
	for i := range 100 {
		l.hier = append(l.hier, hierRow{key: k(i), kind: model.HierarchyContract, noBody: uint8(i % 2)}, hierRow{key: k(i), kind: model.HierarchySub})
	}
	rows := l.nominalRows()
	require.Len(t, rows, 50)
	require.Equal(t, []int{4}, rows[k(2)])
	require.Empty(t, rows[k(1)])
}

// TestNominalNodes_shareWhatTheyRead: the nodes of one range read a class once, and each is opened by what is not known of it as
// if it had read it itself.
func TestNominalNodes_shareWhatTheyRead(t *testing.T) {
	k := func(s string) model.KeyHash { return digest([]byte(s)) }
	base := func(b string, why model.Reason) []hierPosting {
		return []hierPosting{{kind: model.HierarchyBase, sub: k(b), reason: why}}
	}
	read := newNominalRead()
	read.rows = map[model.KeyHash][]hierPosting{
		k("A"): base("Gone", 0), k("Gone"): nil, k("B"): base("Lib", model.ReasonOutsideCode), k("C"): nil}
	read.absent[k("Gone")] = model.ReasonInternalFailure
	var work int64
	for range 2 {
		for x, want := range map[string]struct {
			types []model.KeyHash
			why   model.Reason
		}{
			"A": {[]model.KeyHash{k("A"), k("Gone")}, model.ReasonInternalFailure},
			"B": {[]model.KeyHash{k("B"), k("Lib")}, model.ReasonOutsideCode},
			"C": {[]model.KeyHash{k("C")}, model.ReasonInvalid},
		} {
			r := &nominalReader{nominalRead: read, work: &work}
			require.Equal(t, want.types, r.linearise(k(x)), x)
			require.Equal(t, want.why, r.why, x)
		}
	}
	require.Equal(t, int64(5), work, "each class is linearised once")
}

// TestDirectoryParts: every row of the unit is in the directory of its body part, in the unit's order, and in no other.
func TestDirectoryParts(t *testing.T) {
	u := &store.Unit{}
	u.Rec.Parts.Addr = make([]store.Addr, 2)
	u.Rec.Files.Part = []uint32{1, 0}
	u.Rec.Decls.Key, u.Rec.Decls.File = make([]model.KeyHash, 3), []uint32{0, 1, 0}
	scan := &model.LinkScan{}
	scan.Callables.Part = []uint32{0, 1, 1}
	l := &linker{posts: []posting{{op: 3, part: 1}, {op: 1, part: 0}, {op: 2, part: 1}},
		edges: []edge{{kind: model.EdgeKFallback, part: 1}, {kind: model.EdgeKFallback, part: 1}, {kind: model.EdgeTOverrides, part: 0}}}
	d := l.directoryParts(u, scan, nil)
	require.Equal(t, []dirPart{
		{decls: []int{1}, callables: []int{0}, posts: []posting{{op: 1, part: 0}}, sum: map[string]int64{"edges " + model.EdgeTOverrides.String(): 1}},
		{decls: []int{0, 2}, callables: []int{1, 2}, posts: []posting{{op: 3, part: 1}, {op: 2, part: 1}},
			sum: map[string]int64{"edges " + model.EdgeKFallback.String(): 2}},
	}, d.parts)
}
