package query

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"slices"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

// trailAnswer is a group answer of trails over a chain of chain nodes from start p00000 that fans out to ends ends:
// each end's trail lists chain+1 members, ends×(chain+1) together. groupOf names end j's group node.
func trailAnswer(chain, ends int, by string, groupOf func(j int) string) *Section {
	var edges [][2]string
	for i := range chain - 1 {
		edges = append(edges, [2]string{fmt.Sprintf("p%05d", i), fmt.Sprintf("p%05d", i+1)})
	}
	for j := range ends {
		edges = append(edges, [2]string{fmt.Sprintf("p%05d", chain-1), fmt.Sprintf("q%05d", j)})
	}
	s := pathSection(edges, []string{"p00000"}, nil)
	for j := range ends {
		id := groupOf(j)
		s.Nodes = append(s.Nodes, Node{ID: id, Kind: NodeGroup})
		s.Result = append(s.Result, id)
		t := Trail{Group: id, By: by, End: fmt.Sprintf("q%05d", j)}
		if by == GroupStartEnd {
			t.Start = "p00000"
		}
		s.Trails = append(s.Trails, t)
	}
	return s
}

// listed is s's encoding as it reads with its trails listed: encoding/json's encoding of the materialized answer.
func listed(t *testing.T, s *Section) string {
	t.Helper()
	m, err := Materialized(s)
	require.NoError(t, err)
	return string(wholeEncoding(t, []*Section{m}))
}

// TestEncode_listsTrailsAsMaterialized: Encode writes an answer with trails byte for byte as the answer with them
// listed (Materialized) encodes, one group's members at a time: groups ordered before, between and after the
// answer's own edges' sources, a group with its own member edges beside its trail, two trails of one group, trails
// by start and end, an answer with no edges of its own (nil and empty), and an unordered answer.
func TestEncode_listsTrailsAsMaterialized(t *testing.T) {
	shapes := map[string]*Section{
		"groups after the paths":   trailAnswer(5, 7, GroupEnd, func(j int) string { return fmt.Sprintf("grp:%02d", j) }),
		"groups before the paths":  trailAnswer(5, 7, GroupEnd, func(j int) string { return fmt.Sprintf("a-grp:%02d", j) }),
		"groups between the paths": trailAnswer(5, 7, GroupEnd, func(j int) string { return fmt.Sprintf("p00002-g%02d", j) }),
		"by start and end":         trailAnswer(4, 3, GroupStartEnd, func(j int) string { return fmt.Sprintf("grp:%02d", j) }),
	}
	own := trailAnswer(4, 3, GroupEnd, func(j int) string { return fmt.Sprintf("grp:%02d", j) })
	own.Edges = append(own.Edges, Edge{From: "grp:01", To: "p00001", Kind: FamilyMember, Family: FamilyMember, Evidence: Exact},
		Edge{From: "grp:01", To: "zzz", Kind: "other", Evidence: Candidate})
	own.Nodes = append(own.Nodes, Node{ID: "zzz", Kind: NodeValue})
	own.Trails = append(own.Trails, Trail{Group: "grp:01", By: GroupEnd, End: "q00002"})
	shapes["a group with its own edges and two trails"] = own
	unordered := trailAnswer(6, 5, GroupEnd, func(j int) string { return fmt.Sprintf("m-grp:%02d", 4-j) })
	slices.Reverse(unordered.Nodes)
	slices.Reverse(unordered.Edges)
	shapes["unordered"] = unordered
	for name, edges := range map[string][]Edge{"no edges": nil, "empty edges": {}} {
		s := &Section{Query: Query{Starts: []string{"p00000"}}, Nodes: []Node{{ID: "p00000"}, {ID: "g:0", Kind: NodeGroup}},
			Edges: edges, Trails: []Trail{{Group: "g:0", By: GroupEnd, End: "p00000"}}}
		shapes[name] = s
	}
	for name, s := range shapes {
		t.Run(name, func(t *testing.T) {
			want := listed(t, s)
			trails := slices.Clone(s.Trails)
			var got bytes.Buffer
			require.NoError(t, Encode(&got, []*Section{s}))
			require.Equal(t, want, got.String())
			require.Equal(t, trails, s.Trails, "the answer keeps its trails")
			hash, err := AnswerHash(s)
			require.NoError(t, err)
			require.Equal(t, hashOf(want), hash, "an answer is named by its encoding with its trails listed")
		})
	}

	// a trail Materialize refuses is refused before anything is written
	bad := trailAnswer(3, 2, GroupEnd, func(j int) string { return fmt.Sprintf("grp:%02d", j) })
	bad.Trails = append(bad.Trails, Trail{Group: "no-such-group", By: GroupEnd, End: "q00001"})
	_, err := Materialized(bad)
	require.ErrorContains(t, err, "names no group node")
	var got bytes.Buffer
	require.ErrorContains(t, Encode(&got, []*Section{bad}), "names no group node")
	require.Zero(t, got.Len())
}

// hashOf is the name of an answer whose encoding is enc.
func hashOf(enc string) string {
	sum := sha256.Sum256([]byte(enc))
	return hex.EncodeToString(sum[:16])
}

// liveWriter discards what is written and, every every-th write, collects and keeps the most live heap seen.
type liveWriter struct {
	every, writes int
	most          uint64
}

func (w *liveWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes%w.every == 0 {
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		w.most = max(w.most, ms.HeapAlloc)
	}
	return len(p), nil
}

// TestAnswerHash_listsOneTrailGroupAtATime: naming an answer of trails holds one group's members at a time, never all
// of them. A chain of 100 nodes fanning out to 8,000 ends lists 808,000 member edges, about 100 MB listed at once
// (query.Materialize held 8.6 GB of them for one detector on a large project's generation, and its graph service was
// killed at its limit, 2026-12-11). Encoding it, the live heap stays within a tenth of that above what the answer
// itself holds.
func TestAnswerHash_listsOneTrailGroupAtATime(t *testing.T) {
	const chain, ends = 100, 8000
	s := trailAnswer(chain, ends, GroupEnd, func(j int) string { return fmt.Sprintf("grp:%05d", j) })
	Order(s)
	m, err := Materialized(s)
	require.NoError(t, err)
	members := len(m.Edges) - len(s.Edges)
	require.Equal(t, ends*(chain+1), members)
	m = nil
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc
	listedBytes := uint64(members) * uint64(unsafe.Sizeof(Edge{}))

	w := &liveWriter{every: 64}
	require.NoError(t, Encode(w, []*Section{s}))
	require.Greater(t, w.writes, 10*w.every, "the encoding was sampled while it was written")
	above := w.most - min(w.most, base)
	t.Logf("listed members %d (%d MB at once); live heap above the answer while encoding: %d MB", members,
		listedBytes>>20, above>>20)
	require.Less(t, above, listedBytes/10, "the trails' members were held together while the answer was written")
	runtime.KeepAlive(s)
}

// TestEncode_trailMembersAllocateNoEdge: listing a trail answer's member edges allocates per group (its members read
// and listed, a few allocations each; a group here has 101 members), not per member edge. Each member edge was written through its own copy and its own text (two allocations an edge) and each group's
// members grown an edge at a time and sorted as edges: naming EF's path answers was 44 s of a 65 s
// semaphore-not-released run. A chain of 100 nodes fanning out to 2,000 ends lists 202,000 member edges.
func TestEncode_trailMembersAllocateNoEdge(t *testing.T) {
	const chain, ends = 100, 2000
	s := trailAnswer(chain, ends, GroupEnd, func(j int) string { return fmt.Sprintf("grp:%05d", j) })
	Order(s)
	members := ends * (chain + 1)
	allocs := testing.AllocsPerRun(3, func() {
		require.NoError(t, Encode(&bytes.Buffer{}, []*Section{s}))
	})
	t.Logf("%.0f allocations for %d member edges", allocs, members)
	require.Less(t, allocs, float64(members)/4, "allocations per member edge")
}
