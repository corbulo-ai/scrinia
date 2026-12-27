package typescript

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// surfaceMethodLines prints a unit's type surface method rows: type, method name, its match key.
func surfaceMethodLines(out []byte) ([]string, error) {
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
	var lines []string
	n, m := &ts.Named, &ts.Methods
	for k := range n.Sym {
		sp := n.Value[k]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			lines = append(lines, fmt.Sprintf("%s %s match %s", ts.Strings.At(ts.Syms.Name[n.Sym[k]]), ts.Strings.At(m.Name[j]),
				ts.Strings.At(m.Match[j])))
		}
	}
	return lines, nil
}

// A class's methods carry their match key on its type surface: a public method its name, a private one its module
// and name (no other module's type can declare a matching private method). A method of an anonymous object type a
// body calls is named with its match key, its name; a method of a named type carries none (it is matched through
// its declaring type).
func TestMatchKeys(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	files := map[string]string{
		"tsconfig.json": `{"compilerOptions": {"target": "es2022", "module": "esnext", "moduleResolution": "bundler"}}`,
		"a.ts": "export class K {\n  run(): number { return 1; }\n  private hide(): void {}\n}\n" +
			"export function f(o: { go(): number }, k: K) { return o.go() + k.run(); }\n",
	}
	tr := langtest.Translate(t, l, files, surfaceMethodLines)
	require.Empty(t, tr.Errs)
	var got []string
	for _, r := range tr.Recs {
		got = append(got, r...)
	}
	require.ElementsMatch(t, []string{"K run match run", "K hide match a.ts.hide"}, got)

	bt := langtest.Translate(t, l, files, decodeCounts)
	b := bt.Bodies["f"]
	require.NotNil(t, b)
	match := map[string]string{}
	for s := range b.Syms.Kind {
		if b.Syms.Kind[s] != model.SymMethod {
			continue
		}
		mk := ""
		if b.Syms.Match[s] != model.NoStr {
			mk = b.Strings.At(b.Syms.Match[s])
		}
		match[b.Strings.At(b.Syms.Name[s])] = mk
	}
	require.Equal(t, map[string]string{"go": "go", "run": ""}, match)
}
