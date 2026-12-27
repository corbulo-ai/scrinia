package derive

import (
	"fmt"

	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// tryGroupBody is `try { a() } catch (e) { a() }` (withTry) or the same blocks with no protected region and no
// Catch (the control): entry → body → after; the handler block continues at after.
func tryGroupBody(t *testing.T, withTry bool) *model.Body {
	t.Helper()
	x := newTyped()
	b, head := x.b, x.h
	fn := b.AddType(model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	a := b.AddSym(model.SymFunction, b.String("m"), b.String("a"), model.NoStr, 0, model.NoStr, model.NoStr, model.NoStr, 0)
	call := func() {
		fh := head
		fh.Type = fn
		b.Call(head, model.CallPlain, b.FuncRef(fh, model.FuncRefFunction, a, model.NoOp), model.NoOp)
	}
	entry, body, handler, after := b.NewBlock(), b.NewBlock(), b.NewBlock(), b.NewBlock()
	if withTry {
		r := b.AddTryRegion(model.TrySpec{Head: body, After: after, Handler: handler, Finally: model.NoBlock, Parent: model.NoRegion})
		b.Protect(body, r)
	}
	b.StartBlock(entry)
	b.Jump(model.Site{}, prov, model.EdgeCNext, body)
	b.StartBlock(body)
	call()
	b.Jump(model.Site{}, prov, model.EdgeCNext, after)
	b.StartBlock(handler)
	if withTry {
		b.Catch(head) // a handler block starts with the value in flight; with no region it is a plain block
	}
	call()
	b.Jump(model.Site{}, prov, model.EdgeCNext, after)
	b.StartBlock(after)
	b.Return(model.Site{}, prov)
	out, err := b.Finish()
	require.NoError(t, err)
	return out
}

// A function group holding a protected region is derived: the handler block is reachable through
// its region (dominated by the region's head). The control, the same blocks with no region, leaves the handler
// block unreachable (nothing enters it).
func TestTryRegionGroupDerives(t *testing.T) {
	const body, handler = 1, 2
	for _, tt := range []struct {
		name      string
		withTry   bool
		reachable bool
	}{
		{name: "protected region", withTry: true, reachable: true},
		{name: "no region (control)", withTry: false, reachable: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := []Input{{Body: tryGroupBody(t, tt.withTry)}, {Body: randomBody(t, newRng(3), 4), Ord: 1}}
			out := mustGroup(t, in, 1<<40, 0)
			for _, d := range out {
				require.Equal(t, model.DeriveComplete, d.Head.Status)
			}
			d := out[0]
			require.Equal(t, tt.reachable, d.Dom.Pre[handler] != model.NoIndex)
			if tt.reachable {
				require.Equal(t, model.BlockIx(body), d.Dom.Parent[handler])
			}
		})
	}
}

// throwBody is `try { throw 1 } catch (e) { return }` (withTry) or the same blocks with no region (the control):
// entry → body; body raises (ExitPanic); the handler block returns. With the region the throw goes to the handler,
// which the region's head reaches; without it the throw leaves and the handler block is dead.
func throwBody(t *testing.T, withTry bool) *model.Body {
	t.Helper()
	x := newTyped()
	b, head := x.b, x.h
	one := b.AddLit(model.LitInt, 1, b.String("1"))
	entry, body, handler := b.NewBlock(), b.NewBlock(), b.NewBlock()
	if withTry {
		r := b.AddTryRegion(model.TrySpec{Head: body, After: model.NoBlock, Handler: handler, Finally: model.NoBlock, Parent: model.NoRegion})
		b.Protect(body, r)
	}
	b.StartBlock(entry)
	b.Jump(model.Site{}, prov, model.EdgeCNext, body)
	b.StartBlock(body)
	b.Panic(model.Site{}, prov, b.Literal(head, one, model.NoSym))
	b.StartBlock(handler)
	if withTry {
		b.Catch(head)
	}
	b.Return(model.Site{}, prov)
	out, err := b.Finish()
	require.NoError(t, err)
	return out
}

// A raise in a protected block goes to its catcher: the handler is reachable and dominated by the
// region's head, the protected throw is no exit of the callable, and the internal edges are flow, never Succs
// (no decision, no post-dominator change). The control, the same blocks with no region, keeps today's graph.
func TestCatcherEdges(t *testing.T) {
	const entry, body, handler = 0, 1, 2
	for _, tt := range []struct {
		name                   string
		withTry                bool
		handlerReached, exitAt bool
		bodyFlow               []int
	}{
		{name: "protected throw", withTry: true, handlerReached: true, exitAt: false, bodyFlow: []int{handler, handler}},
		{name: "no region (control)", withTry: false, handlerReached: false, exitAt: true, bodyFlow: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := throwBody(t, tt.withTry)
			g := newGraph(b, map[int]cutAt{}, &work{max: 1 << 40})
			require.Equal(t, tt.handlerReached, g.rpoNum[handler] >= 0)
			require.Equal(t, tt.exitAt, g.exit[body], "the throw leaves the callable")
			require.Equal(t, !tt.exitAt, g.caught[body], "the throw is caught in the body")
			require.Equal(t, tt.bodyFlow, g.flow[body], "the throw's edge and the head's edge, both to the handler")
			require.Empty(t, g.succ[body], "no Succs row")
			if tt.withTry {
				idom := idoms(g.n, g.rpo, func(v int) []int { return g.pred[v] }, &work{max: 1 << 40})
				require.Equal(t, body, idom[handler], "the handler is dominated by the region's head")
				require.Equal(t, entry, idom[body])
				ipdom := g.postIdoms(&work{max: 1 << 40})
				require.Equal(t, g.n, ipdom[body], "a caught throw ends as an exit ends in the post-dominators")
				require.Equal(t, g.n, ipdom[handler])
			}
		})
	}
}

// Leave routes a protected raise to its catcher: with the region the callable returns (its
// catch returns) and does not panic; without it the throw leaves (Panic) and the handler block is dead.
func TestLeaveThroughCatcher(t *testing.T) {
	for _, tt := range []struct {
		name    string
		withTry bool
		want    Ways
		never   model.NoReturnKind
	}{
		{name: "protected throw", withTry: true, want: Ways{Returns: true}, never: model.LeaveInvalid},
		{name: "no region (control)", withTry: false, want: Ways{Panics: true}, never: model.LeavePanic},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := Leave(NewBodyGraph(throwBody(t, tt.withTry), nil))
			require.Equal(t, tt.want, w)
			require.Equal(t, tt.never, w.Never())
		})
	}
}

// fakeGraph is a Leave graph given by hand: one cut per block, a catcher per block.
type fakeGraph struct {
	exit  []model.ExitKind
	succ  [][]uint32
	cut   []model.NoReturnKind
	catch []int
}

func (f fakeGraph) Blocks() int                  { return len(f.exit) }
func (f fakeGraph) Exit(v int) model.ExitKind    { return f.exit[v] }
func (f fakeGraph) Succs(v int) []uint32         { return f.succ[v] }
func (f fakeGraph) Cut(v int) model.NoReturnKind { return f.cut[v] }
func (f fakeGraph) Catch(v int) int              { return f.catch[v] }
func (f fakeGraph) Recovers(int) bool            { return false }

// A call cut in a protected block: a Panic cut is caught (no panic of the callable; its catcher
// returns), a Mixed cut may still exit the process (Exit Mixed's process part) but its panic is caught, a process
// exit is an exit as today; unprotected, each leaves as today (the control).
func TestLeaveCutInRegion(t *testing.T) {
	for _, tt := range []struct {
		name  string
		cut   model.NoReturnKind
		catch int
		want  Ways
	}{
		{name: "panic caught", cut: model.LeavePanic, catch: 1, want: Ways{Returns: true}},
		{name: "mixed caught", cut: model.LeaveMixed, catch: 1, want: Ways{Returns: true, Exit: model.LeaveProcessExit}},
		{name: "process exit in a region", cut: model.LeaveProcessExit, catch: 1, want: Ways{Returns: true, Exit: model.LeaveProcessExit}},
		{name: "panic unprotected (control)", cut: model.LeavePanic, catch: -1, want: Ways{Panics: true}},
		{name: "mixed unprotected (control)", cut: model.LeaveMixed, catch: -1, want: Ways{Panics: true, Exit: model.LeaveProcessExit}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := fakeGraph{
				exit:  []model.ExitKind{model.ExitJump, model.ExitReturn},
				succ:  [][]uint32{{}, nil},
				cut:   []model.NoReturnKind{tt.cut, model.LeaveInvalid},
				catch: []int{tt.catch, -1},
			}
			require.Equal(t, tt.want, Leave(g))
		})
	}
}

// nestedTries is n nested try statements, each defining its own local and its catch reading it:
//
//	try { x0 = 1; try { x1 = 1; … try { x(n-1) = 1; return } catch { use x(n-1); return } … } catch { use x0; return }
//
// Region k protects head k (its Parent is region k-1); handler k is protected by region k-1.
func nestedTries(t *testing.T, n int) *model.Body {
	t.Helper()
	x := newTyped()
	b, head, eff := x.b, x.h, x.eff()
	lit := b.AddLit(model.LitInt, 1, model.NoStr)
	entry := b.NewBlock()
	heads, handlers := make([]model.BlockIx, n), make([]model.BlockIx, n)
	locals := make([]model.LocalIx, n)
	for k := 0; k < n; k++ {
		heads[k], handlers[k] = b.NewBlock(), b.NewBlock()
		locals[k] = b.AddLocal(b.String(fmt.Sprintf("x%d", k)), x.typ, model.LocalVar, 0, model.Site{})
	}
	parent := model.NoRegion
	for k := 0; k < n; k++ {
		r := b.AddTryRegion(model.TrySpec{Head: heads[k], After: model.NoBlock, Handler: handlers[k], Finally: model.NoBlock, Parent: parent})
		b.Protect(heads[k], r)
		if parent != model.NoRegion {
			b.Protect(handlers[k], parent)
		}
		parent = r
	}
	b.StartBlock(entry)
	for _, l := range locals {
		b.Define(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
	}
	b.Jump(model.Site{}, prov, model.EdgeCNext, heads[0])
	for k := 0; k < n; k++ {
		b.StartBlock(heads[k])
		b.Assign(eff, model.AssignCopy, locals[k], b.Literal(head, lit, model.NoSym))
		if k+1 < n {
			b.Jump(model.Site{}, prov, model.EdgeCNext, heads[k+1])
		} else {
			b.Return(model.Site{}, prov)
		}
		b.StartBlock(handlers[k])
		b.Catch(head)
		b.Use(head, locals[k])
		b.Return(model.Site{}, prov)
	}
	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

// The state at catchers of nested regions (cost): one merge per catcher read, each with two inputs (the
// value reaching its head and its range's one definition of the local), and work bounded by body × nesting depth.
func TestCatcherMergesCostGrowth(t *testing.T) {
	work := map[int]uint32{}
	for _, n := range []int{100, 1000} {
		d := mustGroup(t, []Input{{Body: nestedTries(t, n)}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		require.Len(t, d.Merges.Block, n, "n=%d: one merge per catcher", n)
		for m, sp := range d.Merges.In {
			require.Equal(t, model.MergeRecovered, d.Merges.Flags[m])
			require.Equal(t, uint32(2), sp.N, "n=%d: the head's value and the range's definition", n)
		}
		work[n] = d.Head.Work
	}
	t.Logf("work: %v", work)
	require.LessOrEqual(t, float64(work[1000]), 120*float64(work[100]), "work grows at most as body × nesting: %v", work)
}

// A raise keeps its EdgeCPanic row: To its catcher with Aux the region when a region protects it, To
// NoIndex (the callable's raise exit) in the control with no region.
func TestPanicRowGoesToCatcher(t *testing.T) {
	const body, handler = 1, 2
	for _, tt := range []struct {
		name    string
		withTry bool
		to, aux uint32
	}{
		{name: "protected throw", withTry: true, to: handler, aux: 0},
		{name: "no region (control)", withTry: false, to: model.NoIndex, aux: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := mustGroup(t, []Input{{Body: throwBody(t, tt.withTry)}}, 1<<40, 0)[0]
			var rows [][3]uint32
			for r, k := range d.Edges.Kind {
				if k == model.EdgeCPanic {
					rows = append(rows, [3]uint32{d.Edges.From[r], d.Edges.To[r], d.Edges.Aux[r]})
				}
			}
			require.Equal(t, [][3]uint32{{body, tt.to, tt.aux}}, rows)
		})
	}
}
