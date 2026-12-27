package typescript

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// protocolLines prints a unit's TypeSurface.Protocols rows: type, op (sub), member -> method.
func protocolLines(out []byte) ([]string, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecLink)
	if !ok {
		return nil, fmt.Errorf("no type surface")
	}
	var ts model.TypeSurface
	if err := b.View(i, store.SecLink, &ts); err != nil {
		return nil, err
	}
	sym := func(x model.SymIx) string {
		s := &ts.Syms
		out := ts.Strings.At(s.Pkg[x])
		if r := s.Recv[x]; r != model.NoStr {
			out += "." + ts.Strings.At(r)
		}
		out += "." + ts.Strings.At(s.Name[x])
		if s.Ord[x] > 0 {
			out += fmt.Sprintf("#%d", s.Ord[x])
		}
		return out
	}
	var lines []string
	p := &ts.Protocols
	for k := range p.Type {
		lines = append(lines, fmt.Sprintf("%s %v %d %s -> %s", sym(p.Type[k]), p.Op[k], p.Sub[k], sym(p.Member[k]), sym(p.Method[k])))
	}
	return lines, nil
}

// TestAccessorProtocols: each instance accessor of a class, a get/set pair or an accessor field, has a protocol
// row per half on the class's type surface: a FieldRead of the member runs the getter, a FieldWrite (sub-kind
// Reference, the assignment's) the setter. A static accessor is no member of the instance type: no row.
func TestAccessorProtocols(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"target": "es2022", "module": "esnext", "moduleResolution": "bundler"}}`,
		"a.ts":          "export class K {\n  accessor z = 4;\n  get g(): number { return 1; }\n  set g(x: number) {}\n  static get s() { return 1; }\n}\n",
	}, protocolLines)
	require.Empty(t, tr.Errs)
	var got []string
	for _, r := range tr.Recs {
		got = append(got, r...)
	}
	require.Equal(t, []string{
		"a.ts.K FieldRead 0 a.ts.K.z -> a.ts.K.z#1",
		"a.ts.K FieldWrite 2 a.ts.K.z -> a.ts.K.z#2",
		"a.ts.K FieldRead 0 a.ts.K.g -> a.ts.K.g#1",
		"a.ts.K FieldWrite 2 a.ts.K.g -> a.ts.K.g#2",
	}, got)
}
