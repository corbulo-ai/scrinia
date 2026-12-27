package lang

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// either is the body of `name(a) { let r = a; if (…) r = callee(a); return r }`: the value returned is the input or
// what callee returns of it.
func either(t *testing.T, self, callee string) *SummaryCode {
	t.Helper()
	b := newBld(t)
	_, a := b.param(0, "a")
	r := b.local("r", model.LocalVar)
	b.Define(b.stmt(), model.AssignReference, r, a)
	b.Assign(b.stmt(), model.AssignReference, r, b.call(b.sumFn("lib", callee), a))
	return &SummaryCode{Name: name(self), Body: b.ret(b.Use(b.h(), r)), Params: 1, Results: 1}
}

// through is the body of `name(a) { return callee(a) }`.
func through(t *testing.T, self, callee string) *SummaryCode {
	t.Helper()
	b := newBld(t)
	_, a := b.param(0, "a")
	return &SummaryCode{Name: name(self), Body: b.ret(b.call(b.sumFn("lib", callee), a)), Params: 1, Results: 1}
}

// A recursive callable is summarised by a fixed point: each case states the summary read from the source written in
// its comment.
func TestSummarize_recursion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func(t *testing.T) (map[CalleeName]*SummaryCode, rules)
		want  map[string][]string // per callable summarised, in the order asked
		order []string
	}{
		{
			// f(a) { return f(a) }: the only value returned is the recursion's own; no input reaches the result.
			name: "a recursion that returns only itself has no flow",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				return map[CalleeName]*SummaryCode{name("f"): through(t, "f", "f")}, nil
			},
			order: []string{"f"},
			want:  map[string][]string{"f": {"complete", "read lib.f"}},
		},
		{
			// f(a) { let r = a; if (…) r = g(a); return r } where the source gives f's own code for the name g (a
			// callable reached under a second name, as a function called with new is under its constructor's): the
			// call is the recursion.
			name: "recursion under another name of the same code",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				f := either(t, "f", "g")
				return map[CalleeName]*SummaryCode{name("f"): f, name("g"): f}, nil
			},
			order: []string{"f"},
			want:  map[string][]string{"f": {"complete", "flow 0->0 Copy", "read lib.f"}},
		},
		{
			// f(a) { let r = a; if (…) r = f(a); return r }: the input is returned unchanged, at any depth.
			name: "direct recursion",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				return map[CalleeName]*SummaryCode{name("f"): either(t, "f", "f")}, nil
			},
			order: []string{"f"},
			want:  map[string][]string{"f": {"complete", "flow 0->0 Copy", "read lib.f"}},
		},
		{
			// f(a) { return g(a) }; g(b) { let r = b; if (…) r = f(b); return r }: each returns its input unchanged
			// through the other. g, read while f was being read, has the same summary asked alone afterwards, and
			// asked first.
			name: "mutual recursion",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				return map[CalleeName]*SummaryCode{name("f"): through(t, "f", "g"), name("g"): either(t, "g", "f")}, nil
			},
			order: []string{"f", "g"},
			want: map[string][]string{
				"f": {"complete", "flow 0->0 Copy", "read lib.f", "read lib.g"},
				"g": {"complete", "flow 0->0 Copy", "read lib.f", "read lib.g"},
			},
		},
		{
			name: "mutual recursion asked from the other side",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				return map[CalleeName]*SummaryCode{name("f"): through(t, "f", "g"), name("g"): either(t, "g", "f")}, nil
			},
			order: []string{"g", "f"},
			want: map[string][]string{
				"f": {"complete", "flow 0->0 Copy", "read lib.f", "read lib.g"},
				"g": {"complete", "flow 0->0 Copy", "read lib.f", "read lib.g"},
			},
		},
		{
			// visit(n, fn) { fn(n); each(n, function (c) { visit(c, fn) }) } with the rule of each: it invokes its
			// last function-valued argument with a part of argument 0. Input 1 is invoked with input 0 itself and,
			// through the recursion inside the closure, with parts of it.
			name: "recursion through a callback",
			build: func(t *testing.T) (map[CalleeName]*SummaryCode, rules) {
				b := newBld(t)
				_, n := b.param(0, "n")
				fn, fnv := b.param(1, "fn")
				b.call(fnv, n)
				b.call(b.sumFn("std", "each"), n, b.Closure(b.h(), b.sym(model.SymFunction, "lib", "visit", "func1"), fn))
				c := newBld(t)
				cfn := c.local("fn", model.LocalCapture)
				c.CaptureIn(c.h(), model.CaptureByReference, cfn, 0)
				_, child := c.param(0, "c")
				c.call(c.sumFn("lib", "visit"), child, c.Use(c.h(), cfn))
				rule := LibraryRule{Callbacks: []RuleCallback{{Function: RulePos{Kind: model.PositionArg, LastFunc: true, Whole: true},
					Params: []*RulePos{{Kind: model.PositionArg, Index: 0}}}}}
				return map[CalleeName]*SummaryCode{name("visit"): {Name: name("visit"), Body: b.ret(), Params: 2,
					Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "visit", Name: "func1"}: c.ret()}}}, rules{{Pkg: "std", Name: "each"}: {rule}}
			},
			order: []string{"visit"},
			want:  map[string][]string{"visit": {"callback 1(0<-0)", "complete", "read lib.visit", "stop std.each"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, rs := tt.build(t)
			if rs == nil {
				rs = rules{}
			}
			z := NewOpSummarizer(source{code: code}, rs)
			for _, n := range tt.order {
				s, err := z.Summarize(LibraryCallable{Pkg: "lib", Name: n}, code[name(n)])
				require.NoError(t, err)
				require.Equal(t, tt.want[n], lines(s), n)
			}
		})
	}
}

// siblings is n recursive callables under one outer recursion: `a(x) { c1(x); …; cn(x) }` and, for each i,
// `ci(x, y) { let r = x; if (…) r = ci(y, x); a(x); c(i-1)(x); return r }`. Each ci rests on a (it is tentative until a
// is finished) and grows over its own rounds; c(i-1), read before ci by a, rests on a but not on ci.
func siblings(t *testing.T, n int) map[CalleeName]*SummaryCode {
	t.Helper()
	code := map[CalleeName]*SummaryCode{}
	b := newBld(t)
	_, x := b.param(0, "x")
	for i := 1; i <= n; i++ {
		b.call(b.sumFn("lib", fmt.Sprintf("c%d", i)), x)
	}
	code[name("a")] = &SummaryCode{Name: name("a"), Body: b.ret(), Params: 1}
	for i := 1; i <= n; i++ {
		self := fmt.Sprintf("c%d", i)
		c := newBld(t)
		_, cx := c.param(0, "x")
		_, cy := c.param(1, "y")
		r := c.local("r", model.LocalVar)
		c.Define(c.stmt(), model.AssignReference, r, cx)
		c.Assign(c.stmt(), model.AssignReference, r, c.call(c.sumFn("lib", self), cy, cx))
		c.call(c.sumFn("lib", "a"), cx)
		if i > 1 {
			c.call(c.sumFn("lib", fmt.Sprintf("c%d", i-1)), cx)
		}
		code[name(self)] = &SummaryCode{Name: name(self), Body: c.ret(c.Use(c.h(), r)), Params: 2, Results: 1}
	}
	return code
}

// A callable whose summary so far changed makes stale only the tentative summaries read under it: a sibling read
// before it, which rests on the outer recursion alone, is not read again. The bodies read grow linearly with the
// number of siblings (counted reads; doubling the siblings at most 2.2× the reads).
func TestSummarize_recursionSiblingsLinear(t *testing.T) {
	t.Parallel()
	reads := func(n int) int64 {
		code := siblings(t, n)
		z := NewOpSummarizer(source{code: code}, rules{})
		_, err := z.Summarize(LibraryCallable{Pkg: "lib", Name: "a"}, code[name("a")])
		require.NoError(t, err)
		for i := 1; i <= n; i++ {
			s, err := z.Summarize(LibraryCallable{Pkg: "lib", Name: fmt.Sprintf("c%d", i)}, code[name(fmt.Sprintf("c%d", i))])
			require.NoError(t, err)
			require.Contains(t, lines(s), "flow 1->0 Copy", "c%d returns its second input through its own recursion", i)
		}
		return z.Reads()
	}
	small, large := reads(16), reads(32)
	require.LessOrEqual(t, float64(large), 2.2*float64(small), "reads at 16 siblings: %d, at 32: %d", small, large)
}
