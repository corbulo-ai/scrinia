package memgraph

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// pubSubCase is n subscriptions of each form and n publications of protocol "mq" (and one subscription of another
// protocol to every topic): publication i's topic is "t<i>/x", the exact subscription i's "t<i>/x", the prefix
// subscription i's "t<i>/", and two glob subscriptions match every topic of one of two first letters.
func pubSubCase(n int) (subs []topicCall, pubs []topicCall) {
	for i := range n {
		subs = append(subs,
			topicCall{proto: "mq", form: topicExact, texts: []string{fmt.Sprintf("t%d/x", i)}},
			topicCall{proto: "mq", form: topicPrefix, texts: []string{fmt.Sprintf("t%d/", i)}},
		)
		pubs = append(pubs, topicCall{proto: "mq", texts: []string{fmt.Sprintf("t%d/x", i)}})
	}
	subs = append(subs,
		topicCall{proto: "mq", form: topicGlob, texts: []string{"t*/*"}},
		topicCall{proto: "mq", form: topicGlob, texts: []string{"u*"}},
		topicCall{proto: "dom", form: topicPrefix, texts: []string{""}},
		topicCall{proto: "mq", form: topicPrefix, texts: []string{""}},
	)
	return subs, pubs
}

// subsReached is the oracle: the subscriptions publication p reaches, asked of each subscription (topicMatches).
func subsReached(subs []topicCall, p topicCall) []int {
	var out []int
	for i, s := range subs {
		if s.proto == p.proto && topicMatches(p.texts, s.texts, s.form) {
			out = append(out, i)
		}
	}
	return out
}

// TestPubSubMatch_linear: matching n publications to n subscriptions of each form takes work
// linear in n: a publication's topic finds the exact subscriptions by its text and the prefix subscriptions through
// their trie, and only the glob subscriptions are tried one by one; each publication reaches what topicMatches says.
func TestPubSubMatch_linear(t *testing.T) {
	t.Parallel()
	sizes := []int{8, 16, 32, 64}
	var steps []int64
	for _, n := range sizes {
		subs, pubs := pubSubCase(n)
		x := subscriptionIndex(subs)
		var got []int
		for _, p := range pubs {
			got = x.reach(p.proto, p.texts, got[:0])
			require.Equal(t, subsReached(subs, p), got, "publication %v", p.texts)
			require.Len(t, got, 4, "its exact and prefix subscriptions, the glob t*/* and the empty prefix")
		}
		steps = append(steps, x.steps)
	}
	t.Logf("topic match steps at %v: %v", sizes, steps)
	require.Empty(t, growthOver(sizes, steps), "steps %v at %v", steps, sizes)
}

// TestTopicIndex_equalsPairwise: over topics and texts of a small alphabet, of every form and two
// protocols, what the index finds for a publication is the subscriptions topicMatches matches it to.
func TestTopicIndex_equalsPairwise(t *testing.T) {
	t.Parallel()
	c := &cases{x: 0x9e3779b97f4a7c15}
	alpha := []string{"", "a", "b", "a/", "a/b", "ab", "*", "a*", "?b", "[a", "a/*", "b/", "a/b/c"}
	protos := []string{"mq", "dom"}
	for range 200 {
		var subs []topicCall
		for range 1 + c.IntN(8) {
			s := topicCall{proto: protos[c.IntN(2)], form: topicForm(c.IntN(3))}
			for range c.IntN(3) {
				s.texts = append(s.texts, alpha[c.IntN(len(alpha))])
			}
			subs = append(subs, s)
		}
		x := subscriptionIndex(subs)
		for range 8 {
			p := topicCall{proto: protos[c.IntN(2)]}
			for range c.IntN(3) {
				p.texts = append(p.texts, alpha[c.IntN(len(alpha))])
			}
			want := subsReached(subs, p)
			got := x.reach(p.proto, p.texts, nil)
			if len(want) == 0 {
				require.Empty(t, got, "subs %v publication %v", subs, p)
				continue
			}
			require.Equal(t, want, got, "subs %v publication %v", subs, p)
		}
	}
}

// TestKeyedMatch_linear: matching n injections to n provisions (and n unstated invocations) of
// distinct keys takes work linear in n: an injection's key finds the provisions of its identities, and the unstated
// invocations open to every key of the protocol; each injection meets what meets says.
func TestKeyedMatch_linear(t *testing.T) {
	t.Parallel()
	sizes := []int{8, 16, 32, 64}
	var steps []int64
	for _, n := range sizes {
		var provides, unstated []keyedItem
		var keys []keySet
		for i := range n {
			k := keySet{ids: []keyID{{form: keyText, text: fmt.Sprintf("k%d", i)}, {form: keyNode, node: uint32(i)}}}
			provides = append(provides, keyedItem{proto: "ui", key: k})
			unstated = append(unstated, keyedItem{proto: "ui", key: keySet{ids: []keyID{{form: keyDecl, decl: [16]byte{byte(i), byte(i >> 8)}}}}})
			keys = append(keys, keySet{ids: []keyID{{form: keyNode, node: uint32(i)}}})
		}
		provides = append(provides, keyedItem{proto: "di", key: keys[0]}, keyedItem{proto: "ui", key: keySet{open: true}})
		unstated = append(unstated, keyedItem{proto: "ui", key: keySet{open: true}}, keyedItem{proto: "di", key: keySet{open: true}})
		px, ux := &keyIndex{}, &keyIndex{}
		for i, pv := range provides {
			px.add(i, pv.proto, pv.key, false)
		}
		for i, u := range unstated {
			ux.add(i, u.proto, u.key, u.key.open)
		}
		for i, k := range keys {
			require.Equal(t, []int{i}, px.meeting("ui", k, nil), "injection %d meets its own provision", i)
			require.Equal(t, []int{n}, ux.meeting("ui", k, nil), "injection %d is opened by the open invocation", i)
		}
		steps = append(steps, px.steps+ux.steps)
	}
	t.Logf("keyed match steps at %v: %v", sizes, steps)
	require.Empty(t, growthOver(sizes, steps), "steps %v at %v", steps, sizes)
}

// TestKeyIndex_equalsPairwise: over keys of a few identities, open or not, of two protocols, what the
// index finds for a key is the items meets (or their any) matches it to.
func TestKeyIndex_equalsPairwise(t *testing.T) {
	t.Parallel()
	c := &cases{x: 0x2545f4914f6cdd1d}
	ids := []keyID{{form: keyText, text: "a"}, {form: keyText, text: "b"}, {form: keyDecl, decl: [16]byte{1}},
		{form: keyNode, node: 1}, {form: keyNode, node: 2}, {form: keyText, text: ""}}
	protos := []string{"ui", "di"}
	key := func() keySet {
		var k keySet
		for range c.IntN(3) {
			k.ids = append(k.ids, ids[c.IntN(len(ids))])
		}
		k.open = c.IntN(3) == 0
		return k
	}
	for range 200 {
		type item struct {
			proto string
			key   keySet
			any   bool
		}
		var items []item
		x := &keyIndex{}
		for i := range c.IntN(8) {
			it := item{proto: protos[c.IntN(2)], key: key()}
			it.any = it.key.open && c.IntN(2) == 0
			items = append(items, it)
			x.add(i, it.proto, it.key, it.any)
		}
		for range 8 {
			proto, k := protos[c.IntN(2)], key()
			var want []int
			for i, it := range items {
				if it.proto == proto && (it.any || it.key.meets(k)) {
					want = append(want, i)
				}
			}
			got := x.meeting(proto, k, nil)
			require.True(t, slices.Equal(want, got), "items %v key %v: want %v got %v", items, k, want, got)
		}
	}
}

// growthOver are the doublings of sizes over which steps grow by more than 2.5 (the growth matrix's bound).
func growthOver(sizes []int, steps []int64) []string {
	var out []string
	for i := 1; i < len(steps); i++ {
		if r := float64(steps[i]) / float64(steps[i-1]); r > 2.5 {
			out = append(out, fmt.Sprintf("n=%d %d -> n=%d %d (x%.2f)", sizes[i-1], steps[i-1], sizes[i], steps[i], r))
		}
	}
	return out
}

// TestDecorated_linear: asking for each of n injections' parameters whether an injection decorates
// it reads the generation's wiring rows once, not once per ask; each parameter named by an injection is decorated and
// its neighbour is not.
func TestDecorated_linear(t *testing.T) {
	t.Parallel()
	sizes := []int{8, 16, 32, 64}
	var rows []int64
	for _, n := range sizes {
		gr := &Graph{}
		for i := range n {
			k := model.KeyHash{byte(i), byte(i >> 8), 1}
			x := &model.AcrossFacts{}
			w := &x.Wiring
			w.Op, w.Kind, w.Callable, w.SubParam, w.Keyed = []model.OpIx{0, 1}, []model.WiringItemKind{model.ItemInject, model.ItemProvide},
				[]model.KeyHash{k, k}, []uint32{0, 1}, []model.KeyedForm{0, 0}
			gr.fns = append(gr.fns, &fnInfo{x: x})
		}
		kr := &keyedRun{gr: gr}
		for i := range n {
			k := model.KeyHash{byte(i), byte(i >> 8), 1}
			require.True(t, kr.decorated(k, 0), "parameter 0 of callable %d", i)
			require.False(t, kr.decorated(k, 1), "parameter 1 of callable %d: a provision names it", i)
		}
		rows = append(rows, kr.decorRows)
	}
	t.Logf("decorated rows read at %v: %v", sizes, rows)
	require.Empty(t, growthOver(sizes, rows), "rows %v at %v", rows, sizes)
}
