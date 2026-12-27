package python

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// stringTrees are the string values of body b that no other string op reads, in op order, each written as the
// expression its ops make: a literal as its quoted text, a conversion to string as str(…), a + as (a + b), a read
// of a local by its name.
func stringTrees(b *model.Body) []string {
	used := map[model.ValIx]bool{}
	for i := range b.Ops.Kind {
		if v, ok := b.AsOperator(model.OpIx(i)); ok {
			used[v.X()], used[v.Y()] = true, true
		}
		if v, ok := b.AsConvert(model.OpIx(i)); ok {
			used[v.Value()] = true
		}
	}
	var show func(v model.ValIx) string
	show = func(v model.ValIx) string {
		if l, ok := b.AsLiteral(v); ok {
			return fmt.Sprintf("%q", b.Strings.At(b.Lits.Text[l.Lit()]))
		}
		if o, ok := b.AsOperator(v); ok {
			return fmt.Sprintf("(%s %v %s)", show(o.X()), o.Sub(), show(o.Y()))
		}
		if c, ok := b.AsConvert(v); ok {
			return fmt.Sprintf("%v(%s)", c.Sub(), show(c.Value()))
		}
		if u, ok := b.AsUse(v); ok {
			return b.Strings.At(b.Locals.Name[u.Local()])
		}
		return b.Ops.Kind[v].String()
	}
	var out []string
	for i, k := range b.Ops.Kind {
		if used[model.ValIx(i)] {
			continue
		}
		if k == model.OpOperator || k == model.OpConvert || k == model.OpLiteral && b.Lits.Kind[b.Ops.A[i]] == model.LitString {
			out = append(out, show(model.ValIx(i)))
		}
	}
	return out
}

// TestFormattedString: a formatted string is the string its parts make, as a template literal is: its text parts as
// string literals and each interpolated value converted to a string (Coerce), joined left to right by +, so a value
// flows to the result. Empty text parts are no part; a format spec's own text is no part of the result and the
// values it interpolates are read after the value they format. Truths from the source.
func TestFormattedString(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"text and values", "def f(path, host):\n    return f\"cat {path} on {host}\"\n",
			[]string{`((("cat " Add Coerce(path)) Add " on ") Add Coerce(host))`}},
		{"a value alone", "def f(x):\n    return f\"{x}\"\n", []string{`Coerce(x)`}},
		{"no field", "def f():\n    return f\"plain\"\n", []string{`"plain"`}},
		{"empty", "def f():\n    return f\"\"\n", []string{`""`}},
		{"conversion and spec", "def f(x, w):\n    return f\"<{x!r:>{w}}>\"\n",
			[]string{`((("<" Add Coerce(x)) Add Coerce(w)) Add ">")`}},
		{"adjacent values", "def f(a, b):\n    return f\"{a}{b}\"\n", []string{`(Coerce(a) Add Coerce(b))`}},
		{"concatenated with a literal", "def f(a):\n    return \"x\" f\"{a}\"\n", []string{`("x" Add Coerce(a))`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, stringTrees(bodyOf(t, tt.src, "f")))
		})
	}
}
