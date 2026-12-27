package link

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func vkey(s string) model.KeyHash { return digest([]byte("virtualCands test"), []byte(s)) }

// candImpls is virtualCands' answer as method → implementer keys.
func candImpls(cs []nodeCand) map[model.KeyHash][]model.KeyHash {
	out := map[model.KeyHash][]model.KeyHash{}
	for _, c := range cs {
		out[c.key] = append(out[c.key], c.impl)
	}
	return out
}

// TestVirtualCands_semantics: class A declares target m; B extends A and overrides it with mB; C extends A and does
// not; D extends B and C (several bases: it runs what each runs); X and Y extend each other, Y also A (a cyclic chain
// the type checker rejects: it must end, each running m through A). An instance runs its own declaration, else what
// its bases run.
func TestVirtualCands_semantics(t *testing.T) {
	A, B, C, D, X, Y := vkey("A"), vkey("B"), vkey("C"), vkey("D"), vkey("X"), vkey("Y")
	m, mB := vkey("m"), vkey("mB")
	tk := func(x model.KeyHash) model.KeyHash { return digest([]byte("type"), x[:]) }
	order := []model.KeyHash{A, B, C, D, X, Y}
	tkey := map[model.KeyHash]model.KeyHash{}
	for _, x := range order {
		tkey[x] = tk(x)
	}
	bases := map[model.KeyHash][]model.KeyHash{B: {A}, C: {A}, D: {B, C}, X: {Y}, Y: {X, A}}
	declares := map[model.KeyHash][]hierPosting{B: {{sub: mB, owner: B}}}
	methods := []hierPosting{{sub: m}, {sub: mB, owner: B}}
	got := candImpls(virtualCands(A, m, order, bases, tkey, map[model.KeyHash]bool{}, declares, methods))
	require.Equal(t, map[model.KeyHash][]model.KeyHash{
		m:  {tk(A), tk(C), tk(D), tk(X), tk(Y)},
		mB: {tk(B), tk(D)},
	}, got)
}

// TestVirtualCands_deepChain: a chain of classes each extending the previous, none overriding target m, runs m in
// every class. The chain is walked without recursion: its depth is the hierarchy's, which no limit
// bounds, so the walk holds under a small goroutine stack.
func TestVirtualCands_deepChain(t *testing.T) {
	const n = 200000
	order := make([]model.KeyHash, n)
	tkey := map[model.KeyHash]model.KeyHash{}
	bases := map[model.KeyHash][]model.KeyHash{}
	for i := range order {
		order[i] = digest([]byte("chain"), []byte{byte(i), byte(i >> 8), byte(i >> 16)})
		tkey[order[i]] = digest([]byte("type"), order[i][:])
		if i > 0 {
			bases[order[i]] = []model.KeyHash{order[i-1]}
		}
	}
	m := vkey("m")
	// the deepest class first: its walk goes down the whole chain at once
	rev := make([]model.KeyHash, n)
	for i := range order {
		rev[i] = order[n-1-i]
	}
	saved := debug.SetMaxStack(1 << 20)
	defer debug.SetMaxStack(saved)
	got := candImpls(virtualCands(order[0], m, rev, bases, tkey, map[model.KeyHash]bool{}, nil, []hierPosting{{sub: m}}))
	require.Len(t, got[m], n)
}
