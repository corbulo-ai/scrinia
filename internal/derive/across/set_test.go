package across

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// members expands stored set id in order.
func members(t *model.SetTable, id model.SetID) []uint32 {
	var out []uint32
	var expand func(n uint32)
	expand = func(n uint32) {
		if t.Left[n] == model.NoIndex {
			out = append(out, t.Key[n])
			return
		}
		expand(t.Left[n])
		expand(t.Right[n])
	}
	if r := t.Root[id]; r != model.NoIndex {
		expand(r)
	}
	return out
}

// Origin sets are tries over their members: the same members give one setID whatever their order; the empty set and
// an Open set are distinct rows; Open absorbs every union, keeping the first reason in reason order; a union is
// memoised per pair. The stored table holds only the sets the rows name, each node once, over the stored object rows.
func TestSets(t *testing.T) {
	s := newSets(unlimited())
	a := s.of(3, 1, 2, 1)
	require.Equal(t, []uint32{1, 2, 3}, s.at(a))
	require.Equal(t, 3, s.len(a))
	require.Equal(t, a, s.of(2, 3, 1))
	require.Equal(t, emptySet, s.of())
	_, open := s.isOpen(emptySet)
	require.False(t, open)

	reflect := s.open(model.ReasonReflection)
	outside := s.open(model.ReasonOutsideCode)
	require.NotEqual(t, emptySet, reflect)
	require.NotEqual(t, reflect, outside)
	require.Equal(t, reflect, s.union(a, reflect), "Open absorbs")
	r, ok := s.isOpen(s.union(outside, reflect))
	require.True(t, ok)
	require.Equal(t, min(model.ReasonOutsideCode, model.ReasonReflection), r, "the first reason in reason order")

	b := s.of(2, 5)
	u := s.union(a, b)
	require.Equal(t, []uint32{1, 2, 3, 5}, s.at(u))
	before := s.w.n
	require.Equal(t, u, s.union(b, a))
	require.Equal(t, before, s.w.n, "memoised per pair")
	require.Equal(t, a, s.union(a, emptySet))

	x := &model.AcrossFacts{Origins: model.AcrossOrigins{Set: []model.SetID{u, a, u, reflect, emptySet}}}
	stored := []uint32{model.NoIndex, 0, 1, 2, model.NoIndex, 3} // interned rows 1, 2, 3, 5 are stored as 0, 1, 2, 3
	s.store(x, stored, nil)
	tb := &x.Sets
	require.Equal(t, []model.SetID{0, 1, 0, 2, 3}, x.Origins.Set, "renumbered in first-use order, each set once")
	require.Equal(t, []uint32{0, 1, 2, 3}, members(tb, x.Origins.Set[0]))
	require.Equal(t, []uint32{0, 1, 2}, members(tb, x.Origins.Set[1]))
	require.Equal(t, model.ReasonReflection, tb.Reason[x.Origins.Set[3]])
	require.Equal(t, model.NoIndex, tb.Root[x.Origins.Set[3]])
	require.Empty(t, members(tb, x.Origins.Set[4]))
	require.Equal(t, model.ReasonInvalid, tb.Reason[x.Origins.Set[4]])
	require.Len(t, tb.Key, 8, "{0,1,2,3} is 4 leaves, {0,1}, {2,3} and its root; {0,1,2} shares its leaves and {0,1} and adds its root")
}
