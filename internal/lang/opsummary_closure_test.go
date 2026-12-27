package lang

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Closures are read as deep as the code nests them, and a closure met again while it is being read is a recursion:
// each case states the summary read from the source written in its comment.
func TestSummarize_closureChains(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func(t *testing.T) *SummaryCode
		want  []string
	}{
		{
			// f(a) { return (function (x1) { return (function (x2) { … return (function (x12) { return x12 })(x11) …
			// })(x1) })(a) }: twelve closures, each made and invoked inside the one before; the input is returned.
			name: "closures nested past any count are each read",
			build: func(t *testing.T) *SummaryCode {
				const nest = 12
				closures := map[SummaryClosure]*model.Body{}
				var inner *model.Body
				for i := nest; i >= 1; i-- {
					c := newBld(t)
					_, x := c.param(0, fmt.Sprintf("x%d", i))
					if inner == nil {
						inner = c.ret(x)
					} else {
						clo := c.sym(model.SymFunction, "lib", "f", fmt.Sprintf("func%d", i+1))
						inner = c.ret(c.call(c.Closure(c.h(), clo), x))
					}
					closures[SummaryClosure{Pkg: "lib", Recv: "f", Name: fmt.Sprintf("func%d", i)}] = inner
				}
				b := newBld(t)
				_, a := b.param(0, "a")
				clo := b.sym(model.SymFunction, "lib", "f", "func1")
				return &SummaryCode{Name: name("f"), Body: b.ret(b.call(b.Closure(b.h(), clo), a)), Params: 1, Results: 1,
					Closures: closures}
			},
			want: []string{"complete", "flow 0->0 Copy", "read lib.f"},
		},
		{
			// f(a) { let g; g = function (x) { return g(x) }; return g(a) }: the closure invokes itself through the
			// cell it captured; its second reading is the recursion, which opens the summary.
			name: "a closure invoking itself is a recursion",
			build: func(t *testing.T) *SummaryCode {
				c := newBld(t)
				cg := c.local("g", model.LocalCapture)
				c.CaptureIn(c.h(), model.CaptureByReference, cg, 0)
				_, x := c.param(0, "x")
				inner := c.ret(c.call(c.Use(c.h(), cg), x))
				b := newBld(t)
				_, a := b.param(0, "a")
				g := b.local("g", model.LocalVar)
				clo := b.sym(model.SymFunction, "lib", "f", "func1")
				b.Define(b.stmt(), model.AssignReference, g, b.Closure(b.h(), clo, g))
				return &SummaryCode{Name: name("f"), Body: b.ret(b.call(b.Use(b.h(), g), a)), Params: 1, Results: 1,
					Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: inner}}
			},
			want: []string{"open NotBuilt recursion through a closure of lib.f", "read lib.f"},
		},
		{
			// run(fn) { fn() } and f(a) { run(function () { a }) }: what runs is the closure. The value it captured is not
			// called, though the closure is computed from it.
			name: "what a closure captured is not invoked by calling the closure",
			build: func(t *testing.T) *SummaryCode {
				b, clo := capturing(t)
				run := b.sumFn("lib", "run")
				b.call(run, clo)
				return captured(b)
			},
			want: []string{"complete", "read lib.f", "read lib.run"},
		},
		{
			// f(a) { let g = function () { a }; g = a; run(g) }: what runs may be the closure or the input.
			name: "a value that may be a closure or an input is a callback of the input",
			build: func(t *testing.T) *SummaryCode {
				b, clo := capturing(t)
				g := b.local("g", model.LocalVar)
				b.Define(b.stmt(), model.AssignReference, g, clo)
				b.Assign(b.stmt(), model.AssignReference, g, b.Use(b.h(), 0))
				b.call(b.sumFn("lib", "run"), b.Use(b.h(), g))
				return captured(b)
			},
			want: []string{"callback 0()", "complete", "read lib.f", "read lib.run"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code := tt.build(t)
			s, err := NewOpSummarizer(runs(t), rules{}).Summarize(LibraryCallable{Pkg: code.Name.Pkg, Name: code.Name.Name}, code)
			require.NoError(t, err)
			require.Equal(t, tt.want, lines(s))
		})
	}
}

// runs serves lib.run(fn) { fn() }.
func runs(t *testing.T) source {
	b := newBld(t)
	_, fn := b.param(0, "fn")
	b.call(fn)
	return source{code: map[CalleeName]*SummaryCode{name("run"): {Name: name("run"), Body: b.ret(), Params: 1}}}
}

// capturing begins f(a), whose parameter is local 0, and gives a closure over a.
func capturing(t *testing.T) (*bld, model.ValIx) {
	b := newBld(t)
	a, _ := b.param(0, "a")
	return b, b.Closure(b.h(), b.sym(model.SymFunction, "lib", "f", "func1"), a)
}

// captured is f, begun by capturing, with the closure's body: it reads what it captured.
func captured(b *bld) *SummaryCode {
	c := newBld(b.t)
	ca := c.local("a", model.LocalCapture)
	c.CaptureIn(c.h(), model.CaptureByReference, ca, 0)
	c.Use(c.h(), ca)
	return &SummaryCode{Name: name("f"), Body: b.ret(), Params: 1,
		Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: c.ret()}}
}
