package link

import (
	"bytes"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// postingTable is a method-posting table built row by row, sorted on demand like a portion.
type postingTable struct {
	p  *model.MethodPostings
	in *model.Interner
	ut *unitTable
}

func newPostingTable() *postingTable {
	p := &model.MethodPostings{}
	in := model.NewInterner(&p.Strings)
	return &postingTable{p: p, in: in, ut: newUnitTable(&p.Units, in)}
}

func (t *postingTable) add(match string, sig model.KeyHash, pkg, typ string, ptr uint8) {
	p := t.p
	owner := t.ut.row(unitID{path: pkg, kind: model.LinkUnitRepo})
	p.Key, p.Match, p.Sig = append(p.Key, postingKey(match, sig)), append(p.Match, t.in.Intern(match)), append(p.Sig, sig)
	p.Owner, p.Pkg, p.Type = append(p.Owner, owner), append(p.Pkg, t.in.Intern(pkg)), append(p.Type, t.in.Intern(typ))
	p.TypeKey = append(p.TypeKey, digest([]byte(pkg+"."+typ)))
	p.Unit, p.Decl = append(p.Unit, owner), append(p.Decl, model.StableKey{Package: pkg, Receiver: typ, Name: match}.Hash())
	p.Recv, p.Name, p.Ptr, p.Open = append(p.Recv, model.NoStr), append(p.Name, model.NoStr), append(p.Ptr, ptr), append(p.Open, 0)
}

// sorted returns the table's rows in posting order (key, package, type) as a new table.
func (t *postingTable) sorted() *model.MethodPostings {
	p := t.p
	idx := make([]int, len(p.Key))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool {
		i, j := idx[a], idx[b]
		if c := bytes.Compare(p.Key[i][:], p.Key[j][:]); c != 0 {
			return c < 0
		}
		if x, y := p.Strings.At(p.Pkg[i]), p.Strings.At(p.Pkg[j]); x != y {
			return x < y
		}
		return p.Strings.At(p.Type[i]) < p.Strings.At(p.Type[j])
	})
	out := newPostingTable()
	for _, i := range idx {
		out.add(p.Strings.At(p.Match[i]), p.Sig[i], p.Strings.At(p.Pkg[i]), p.Strings.At(p.Type[i]), p.Ptr[i])
	}
	return out.p
}

func runOf(p *model.MethodPostings, match string, sig model.KeyHash) postingRun {
	k := postingKey(match, sig)
	lo, hi := store.KeyRange{Prefix: k, Depth: 128}.Rows(p.Key)
	return postingRun{p: p, lo: lo, hi: hi}
}

// The implementer join reads each posting row of the interface's methods once at most: k methods with postings of size P cost at most k·P row reads, and 10⁴ unrelated types (other method keys)
// leave the cost and the answer unchanged.
func TestImplementerJoinCost(t *testing.T) {
	t.Parallel()
	sig := digest([]byte("func()"))
	const k, p = 4, 500
	build := func(unrelated int) (int64, []implementer) {
		tb := newPostingTable()
		for i := 0; i < p; i++ {
			for m := 0; m < k; m++ {
				// Every type has methods m0..m(k-2); only even types have the last one.
				if m < k-1 || i%2 == 0 {
					tb.add(fmt.Sprintf("m%d", m), sig, fmt.Sprintf("p%03d", i), "T", uint8(i%3/2))
				}
			}
		}
		for i := 0; i < unrelated; i++ {
			tb.add(fmt.Sprintf("other%d", i%7), sig, fmt.Sprintf("q%05d", i), "U", 0)
		}
		pt := tb.sorted()
		runs := make([]postingRun, k)
		for m := range runs {
			runs[m] = runOf(pt, fmt.Sprintf("m%d", m), sig)
		}
		var work int64
		ims := join(runs, &work)
		return work, ims
	}
	w0, im0 := build(0)
	w1, im1 := build(10_000)
	require.Len(t, im0, p/2, "the types with every method")
	ids := func(ims []implementer) []string {
		var out []string
		for _, im := range ims {
			out = append(out, fmt.Sprintf("%s.%s %v %d", im.pkg, im.typ, im.owner, im.ptr))
		}
		return out
	}
	require.Equal(t, ids(im0), ids(im1))
	require.Equal(t, w0, w1, "unrelated types add no work")
	require.LessOrEqual(t, w0, int64(k*p), "each posting row is read once at most")
	for _, im := range im0 {
		require.Equal(t, "T", im.typ)
	}
}
