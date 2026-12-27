package query

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEdgeJSONPlain: an edge's JSON form is the bytes encoding/json writes for its wire form, whether its text is
// plain (written by appendPlain) or needs escaping (left to encoding/json), for every combination of its optional
// fields.
func TestEdgeJSONPlain(t *testing.T) {
	texts := []string{"", "n12", "member", "a b", "x<y", "a&b", "q\"t", "back\\slash", "tab\tx", "é", " ", "~!@#$%^*()_+{}|:?[];',./`"}
	// a fixed walk over the combinations: x steps by a large odd constant, its bits choosing each field
	x := uint64(0)
	draw := func(n int) int {
		x = x*6364136223846793005 + 1442695040888963407
		return int((x >> 33) % uint64(n))
	}
	plainTexts := []string{"", "n12", "member", "a b", "~!@#$%^*()_+{}|:?[];',./`"}
	pick := func() string {
		if draw(10) > 0 {
			return plainTexts[draw(len(plainTexts))]
		}
		return texts[draw(len(texts))]
	}
	plain := 0
	for range 20000 {
		e := Edge{From: pick(), To: pick(), Kind: pick(), Family: pick(), EdgeKind: pick(), Against: draw(2) == 0,
			Made: draw(2) == 0, Creation: draw(2) == 0, Evidence: Evidence(pick()), Handle: pick(),
			Slot: uint32(draw(1 << 20)), HasSlot: draw(2) == 0, Part: uint32(draw(9)), HasPart: draw(2) == 0,
			Template: draw(2) == 0, Crossed: pick(), Form: pick()}
		w := edgeWire{edgeFields: edgeFields(e)}
		if e.HasSlot {
			s := e.Slot
			w.Slot = &s
		}
		if e.HasPart {
			p := e.Part
			w.Part = &p
		}
		want, err := json.Marshal(w)
		require.NoError(t, err)
		got, err := e.MarshalJSON()
		require.NoError(t, err)
		require.Equal(t, string(want), string(got))
		if _, ok := e.appendPlain(nil); ok {
			plain++
		}
	}
	require.Greater(t, plain, 5000, "edges of plain text took the plain path")
}

// TestEdgeJSONPlainAllocs: a plain edge (a trajectory's member edge) is written with one allocation, its bytes; before,
// encoding/json's reflection allocated its wire form and an encoder state for each, and naming a path answer
// (AnswerHash) wrote every member edge of every trajectory so.
func TestEdgeJSONPlainAllocs(t *testing.T) {
	e := Edge{From: "grp1:12", To: "n4711", Kind: FamilyMember, Family: FamilyMember, Evidence: Exact}
	allocs := testing.AllocsPerRun(1000, func() {
		if _, err := e.MarshalJSON(); err != nil {
			t.Fatal(err)
		}
	})
	require.LessOrEqual(t, allocs, 1.0, "allocations per member edge written")
}
