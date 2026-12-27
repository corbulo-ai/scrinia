package lang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// manySites is f(xs, g) { const cb = function (x) { g(x) }; each(xs, cb); … } with n calls of each, and
// each(ys, h) { h(ys[0]) }: one closure, handed to one callback-taking function at n sites with the same values.
func manySites(t *testing.T, n int) (*SummaryCode, source) {
	t.Helper()
	b := newBld(t)
	_, xs := b.param(0, "xs")
	g, _ := b.param(1, "g")
	cb := b.local("cb", model.LocalVar)
	b.Define(b.stmt(), model.AssignReference, cb, b.Closure(b.h(), b.sym(model.SymFunction, "lib", "f", "func1"), g))
	for range n {
		b.call(b.sumFn("lib", "each"), xs, b.Use(b.h(), cb))
	}
	c := newBld(t)
	cg := c.local("g", model.LocalCapture)
	c.CaptureIn(c.h(), model.CaptureByReference, cg, 0)
	_, x := c.param(0, "x")
	c.call(c.Use(c.h(), cg), x)
	inner := c.ret()
	e := newBld(t)
	_, ys := e.param(0, "ys")
	_, h := e.param(1, "h")
	e.call(h, e.ElemRead(e.h(), model.ElemIndex, ys, e.Zero(e.h())))
	each := &SummaryCode{Name: name("each"), Body: e.ret(), Params: 2}
	return &SummaryCode{Name: name("f"), Body: b.ret(), Params: 2,
		Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: inner}}, source{code: map[CalleeName]*SummaryCode{name("each"): each}}
}

// f(g) { let h; const cb = function () { h() }; cb(); h = g }: the closure is invoked before the cell it captures
// holds the input (a loop would run the call again after the assignment; the reading is flow-insensitive). A
// reading made while the cell was empty does not stand once the cell has grown: input 0 is invoked.
func TestSummarize_closureReadAgainWhenACapturedCellGrew(t *testing.T) {
	t.Parallel()
	b := newBld(t)
	g, _ := b.param(0, "g")
	h := b.local("h", model.LocalVar)
	cb := b.local("cb", model.LocalVar)
	b.Define(b.stmt(), model.AssignReference, cb, b.Closure(b.h(), b.sym(model.SymFunction, "lib", "f", "func1"), h))
	b.call(b.Use(b.h(), cb))
	b.Assign(b.stmt(), model.AssignReference, h, b.Use(b.h(), g))
	c := newBld(t)
	ch := c.local("h", model.LocalCapture)
	c.CaptureIn(c.h(), model.CaptureByReference, ch, 0)
	c.call(c.Use(c.h(), ch))
	code := &SummaryCode{Name: name("f"), Body: b.ret(), Params: 1,
		Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: c.ret()}}
	s, err := NewOpSummarizer(source{}, rules{}).Summarize(LibraryCallable{Pkg: "lib", Name: "f"}, code)
	require.NoError(t, err)
	require.Equal(t, []string{"callback 0()", "complete", "read lib.f"}, lines(s))
}

// f(v) { const o = {}; fill(o, v); return o } with fill(t, x) { t.x = x }: the object f makes is filled by the
// callee, so what f returns holds the input (computed from it), as when f writes the member itself.
func TestSummarize_objectFilledByACallee(t *testing.T) {
	t.Parallel()
	b := newBld(t)
	_, v := b.param(0, "v")
	o := b.local("o", model.LocalVar)
	b.Define(b.stmt(), model.AssignReference, o, b.ConstructObject(b.h(), model.ObjectValue))
	b.call(b.sumFn("lib", "fill"), b.Use(b.h(), o), v)
	code := &SummaryCode{Name: name("f"), Body: b.ret(b.Use(b.h(), o)), Params: 1, Results: 1}
	fb := newBld(t)
	_, ft := fb.param(0, "t")
	_, fx := fb.param(1, "x")
	fb.FieldWrite(fb.stmt(), model.AssignReference, ft, fb.sym(model.SymField, "lib", "", "x"), fx)
	fill := &SummaryCode{Name: name("fill"), Body: fb.ret(), Params: 2}
	s, err := NewOpSummarizer(source{code: map[CalleeName]*SummaryCode{name("fill"): fill}}, rules{}).Summarize(LibraryCallable{Pkg: "lib", Name: "f"}, code)
	require.NoError(t, err)
	require.Equal(t, []string{"complete", "flow 0->0 Derived", "read lib.f", "read lib.fill"}, lines(s))
}

// A closure is read once per invocation it is handed the same values at, whatever the number of sites that hand
// them: the summary of f is the same at 2 and at 32 sites — input 1 is invoked with a part of input 0 — and so is
// the number of times the closure's body was read.
func TestSummarize_closureReadOncePerInvocationShape(t *testing.T) {
	t.Parallel()
	read := func(n int) ([]string, int) {
		code, src := manySites(t, n)
		z := NewOpSummarizer(src, rules{})
		s, err := z.Summarize(LibraryCallable{Pkg: "lib", Name: "f"}, code)
		require.NoError(t, err)
		return lines(s), z.closureReads
	}
	few, fewReads := read(2)
	many, manyReads := read(32)
	want := []string{"callback 1(0<-0)", "complete", "read lib.each", "read lib.f"}
	require.Equal(t, want, few)
	require.Equal(t, want, many)
	require.Positive(t, fewReads)
	require.Equal(t, fewReads, manyReads, "the closure's body is read once per invocation shape, not once per site")
}
