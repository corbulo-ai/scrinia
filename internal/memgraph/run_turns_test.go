package memgraph_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRun_anyTurn: what a question is answered does not depend on the questions before it: asked of every value of a program in
// one order after another, each on a graph of its own, origins and guards answer the same. The program has what made answers depend on it: a call whose callee its callers decide, entered by another one
// each time, one of them over several functions; and a function asked for the list it returns and for the elements of it.
func TestRun_anyTurn(t *testing.T) {
	t.Parallel()
	files := map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": `package m

import "slices"

type I interface{ g(s string) string }
type A struct{ name string }
type B struct{ name string }
type C struct{}

func (a A) g(s string) string { return a.name }
func (b B) g(s string) string { return s }
func (C) g(s string) string   { return "from C" }

func call(i I, s string) string { return i.g(s) }
func twice(i I) string          { return call(i, call(C{}, "c")) }
func h1(s string) string        { return call(B{"b"}, s) }
func h2(s string) string        { return h1(s) }
func h3(s string) string        { return h2(s) }

func copied(src []string) []string {
	if src == nil {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}
func sorted(l []string) []string {
	s := copied(l)
	slices.SortStableFunc(s, func(a, b string) int { return len(a) - len(b) })
	return s
}
func first(l []string) string { s := sorted(l); return s[0] }

func sink(v ...any) {}

func Run(n int) {
	w := []string{"w", h3("x")}
	var l []string
	l = append(l, call(A{"a"}, "y"), twice(B{"z"}))
	x := call(A{"only a"}, "no")
	if n > 1 {
		x = h3("late")
	}
	var v any = copied(w)
	if n > 2 {
		v = first(l)
	}
	sink(x, v, first(w), twice(A{"t"}), h1(x), l, w)
}
`}
	questions := map[string]*memgraph.Desc{}
	for _, name := range []string{"origins", "guards"} {
		d, err := memgraph.Query(name)
		require.NoError(t, err)
		questions[name] = d
	}
	type ask struct {
		question string
		value    uint32
	}
	answers := func(gr *memgraph.Graph, asks []ask) map[ask]string {
		out := map[ask]string{}
		for _, a := range asks {
			res, err := gr.Run(t.Context(), questions[a.question], []uint32{a.value})
			require.NoError(t, err)
			sec, err := gr.Section(t.Context(), res)
			require.NoError(t, err)
			text, err := json.Marshal(sec)
			require.NoError(t, err)
			out[a] = string(text)
		}
		return out
	}
	gr := heldfixture.Hold(t, files).Graph
	var asks []ask
	for n, k := range gr.Kinds {
		if k == memgraph.KindValue && gr.Owner[n] != model.NoIndex {
			asks = append(asks, ask{"origins", uint32(n)}, ask{"guards", uint32(n)})
		}
	}
	first := answers(gr, asks)
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			turns := append([]ask(nil), asks...)
			rand.New(rand.NewPCG(seed, 1)).Shuffle(len(turns), func(i, j int) { turns[i], turns[j] = turns[j], turns[i] })
			gr := heldfixture.Hold(t, files).Graph
			for a, got := range answers(gr, turns) {
				require.Equal(t, first[a], got, "%s of value %d", a.question, a.value)
			}
		})
	}
}
