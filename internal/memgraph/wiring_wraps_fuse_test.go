package memgraph_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// layeredMiddleware is a program whose middleware calls layers of two helpers, each of which calls both of the next: the number of ways
// through them doubles with each. last is what the last one does.
func layeredMiddleware(t *testing.T, layers int, last string) *heldfixture.Held {
	t.Helper()
	var b strings.Builder
	b.WriteString("import express from 'express'\nconst app = express()\nfunction check(req: any, res: any, next: any) { a0(); next() }\napp.use(check)\napp.get('/x', (req: any, res: any) => { res.send('x') })\n" +
		"app.get('/y', (req: any, res: any) => { res.send('y') })\napp.listen(1)\n")
	for i := range layers {
		fmt.Fprintf(&b, "function a%d() { a%d(); b%d() }\nfunction b%d() { a%d(); b%d() }\n", i, i+1, i+1, i, i+1, i+1)
	}
	fmt.Fprintf(&b, "function a%d() { }\nfunction b%d() { %s }\n", layers, layers, last)
	return heldfixture.Hold(t, map[string]string{"package.json": `{"dependencies": {"express": "4"}}`, "app.ts": b.String()})
}

func wrapsOf(t *testing.T, h *heldfixture.Held) (*model.WiringRecord, int64) {
	t.Helper()
	lim, err := capacity.Effective(1<<30, 1)
	require.NoError(t, err)
	before := h.Graph.Stats.WrapWork.Load()
	rec, _, _, _, err := h.Graph.WiringRun(context.Background(), lim)
	require.NoError(t, err)
	return rec, h.Graph.Stats.WrapWork.Load() - before
}

// TestWraps_growWithTheProgram: whether a middleware raises is found in work that grows as the program does and not as the number of ways
// through it: a program whose libraries are read was not published for it.
func TestWraps_growWithTheProgram(t *testing.T) {
	for last, refuses := range map[string]model.FrontRefuses{"": model.FrontNo, "throw new Error('no')": model.FrontYes} {
		recs := map[int]*model.WiringRecord{}
		work := map[int]int64{}
		for _, n := range []int{9, 18} {
			recs[n], work[n] = wrapsOf(t, layeredMiddleware(t, n, last))
			require.NotEmpty(t, recs[n].FrontRefuse)
			for _, r := range recs[n].FrontRefuse {
				require.Equal(t, refuses, r, "%d layers that end in %q", n, last)
			}
		}
		require.Less(t, float64(work[18]), 2.6*float64(work[9]), "%q: %v", last, work)
	}
}

// TestWraps_pastTheirWorkLeaveTheRoutes: where the chains took the most work they may, the routes stand, and each that was not worked out
// says so and has no row. Not parallel: it sets the bound of the package.
func TestWraps_pastTheirWorkLeaveTheRoutes(t *testing.T) {
	h := layeredMiddleware(t, 4, "")
	whole, _ := wrapsOf(t, h)
	require.NotEmpty(t, whole.WrapTo)
	defer memgraph.WrapsFuse(-1)()
	cut, _ := wrapsOf(t, h)
	require.Equal(t, [][]uint32{whole.OnTo, whole.MountBy, whole.HandlerTo, whole.RootTo}, [][]uint32{cut.OnTo, cut.MountBy, cut.HandlerTo, cut.RootTo})
	require.Empty(t, cut.WrapTo)
	require.Empty(t, cut.FrontFn)
	routes := 0
	for x, c := range cut.ChainCompl {
		if whole.ChainCompl[x] == model.CompletenessInvalid {
			require.Equal(t, model.CompletenessInvalid, c)
			continue
		}
		routes++
		require.Equal(t, model.CompletenessOpen, c)
		require.Equal(t, uint32(1), cut.Chain[x].N)
		require.Contains(t, cut.Strings.At(cut.ChainKeys[cut.Chain[x].Off]), "what runs in front of this route was not worked out")
	}
	require.Equal(t, 2, routes)
}

// returnedMiddleware is a program whose middleware calls what layers of two helpers return, each of them what both of the next do: the number
// of ways to it doubles with each layer. The last two call each other, and one of them has it.
func returnedMiddleware(t *testing.T, layers int) *heldfixture.Held {
	t.Helper()
	var b strings.Builder
	b.WriteString("import express from 'express'\nconst app = express()\nfunction check(req: any, res: any, next: any) { a0(1)(req); next() }\napp.use(check)\napp.get('/x', (req: any, res: any) => { res.send('x') })\napp.listen(1)\n")
	for i := range layers {
		fmt.Fprintf(&b, "function a%d(n: number): any { return n ? a%d(n) : b%d(n) }\nfunction b%d(n: number): any { return n ? a%d(n) : b%d(n) }\n", i, i+1, i+1, i, i+1, i+1)
	}
	fmt.Fprintf(&b, "function a%d(n: number): any { return b%d(n) }\nfunction b%d(n: number): any { return n > 1 ? a%d(n - 1) : (req: any) => { if (!req.user) throw new Error('no') } }\n", layers, layers, layers, layers)
	return heldfixture.Hold(t, map[string]string{"package.json": `{"dependencies": {"express": "4"}}`, "app.ts": b.String()})
}

// TestWraps_returnedGrowWithTheProgram: what a function returns is read once for each function, not once for each way to it, and the function
// that runs in front is found behind all of them, and behind two that call each other.
func TestWraps_returnedGrowWithTheProgram(t *testing.T) {
	work := map[int]int64{}
	for _, n := range []int{8, 16} {
		rec, w := wrapsOf(t, returnedMiddleware(t, n))
		work[n] = w
		require.NotEmpty(t, rec.FrontRefuse, "%d layers", n)
		for _, r := range rec.FrontRefuse {
			require.Equal(t, model.FrontYes, r, "%d layers", n)
		}
	}
	require.Less(t, float64(work[16]), 2.6*float64(work[8]), "%v", work)
}
