package rust

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// candidateHead names a candidate's type for a case's expectation: "?" unresolved, "&" a pointer, else its symbol's name.
func candidateHead(t *rt) string {
	if t.kind == model.TypeUnresolved {
		return "?"
	}
	if t.kind == model.TypePointer {
		return "&"
	}
	return t.sym.Name
}

// The auto-deref chain of a probe is bounded by the types it reaches, not by the step values: a Deref impl whose
// Target is the type itself (pyo3's Bound<PyAny>, its where clause on T not checked) gives a new but identical type
// at every step, and the chain once grew a candidate per step until the process was killed. Each case counts the
// steps taken (next stops answering past maxSteps, so a chain that does not end fails the count, not the clock).
func TestDerefChainIsBounded(t *testing.T) {
	t.Parallel()
	named := func(name string, args ...*rt) *rt {
		r := &rt{kind: model.TypeNamed, sym: &translate.SymSpec{Kind: model.SymType, Pkg: "py", Name: name}}
		if len(args) > 0 {
			r.kind = model.TypeInstance
			for _, a := range args {
				r.mems = append(r.mems, rmem{kind: model.MemberTypeArg, t: a})
			}
		}
		return r
	}
	anyT := func() *rt { return named("PyAny") }
	bound := func(arg *rt) *rt { return named("Bound", arg) }
	const maxSteps = 4 * referenceRecursionLimit
	tests := []struct {
		name string
		from *rt
		// next is the Deref impls' step from a type, building a new value every time as the binding's subst does
		next      func(*rt) (*rt, bool)
		wantTypes []string // the candidates' heads, in order ("?" an unknown)
		wantSteps int      // next's calls
	}{
		{
			name: "a type that derefs to itself is probed once",
			from: bound(anyT()),
			next: func(t *rt) (*rt, bool) {
				return bound(anyT()), t.sym.Name == "Bound"
			},
			wantTypes: []string{"Bound"},
			wantSteps: 1,
		},
		{
			name: "a step to the self-dereffing type keeps it once",
			from: bound(named("PyBytes")),
			next: func(t *rt) (*rt, bool) {
				return bound(anyT()), t.sym.Name == "Bound"
			},
			wantTypes: []string{"Bound", "Bound"},
			wantSteps: 2,
		},
		{
			name: "a cycle of two types ends at the repeat",
			from: named("A"),
			next: func(t *rt) (*rt, bool) {
				if t.sym.Name == "A" {
					return named("B"), true
				}
				return named("A"), true
			},
			wantTypes: []string{"A", "B"},
			wantSteps: 2,
		},
		{
			name: "a chain to ever larger types ends unknown at the language's limit",
			from: named("W", anyT()),
			next: func(t *rt) (*rt, bool) {
				return named("W", t), true
			},
			wantTypes: append(repeatHead("W", referenceRecursionLimit+1), "?"),
			wantSteps: referenceRecursionLimit + 1,
		},
		{
			name: "a chain that ends is kept whole",
			from: ptrT(named("Guard")),
			next: func(t *rt) (*rt, bool) {
				switch {
				case t.kind == model.TypePointer:
					return t.elem, true
				case t.sym.Name == "Guard":
					return named("Inner"), true
				}
				return nil, false
			},
			wantTypes: []string{"&", "Guard", "Inner"},
			wantSteps: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			steps := 0
			out := derefChain(tt.from, referenceRecursionLimit, func(t *rt) (step, bool) {
				steps++
				if steps > maxSteps {
					return step{}, false
				}
				to, ok := tt.next(t)
				return step{kind: stepDeref, to: to}, ok
			})
			require.Equal(t, tt.wantSteps, steps, "deref steps taken")
			var heads []string
			for _, c := range out {
				heads = append(heads, candidateHead(c.t))
			}
			require.Equal(t, tt.wantTypes, heads)
			for i, c := range out {
				require.Len(t, c.steps, min(i, referenceRecursionLimit), "candidate %d's steps", i)
			}
		})
	}
}

func repeatHead(h string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = h
	}
	return out
}
