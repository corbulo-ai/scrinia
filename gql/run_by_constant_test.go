package gql_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRunByConstant: a function called where it is written has that call as its caller. One that a constant of a module holds has the call of
// the library it is given to, in its own module or in one that imports it: map, or React for a component.
func TestRunByConstant(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`,
		"tsconfig.json": `{"compilerOptions": {"strict": true, "target": "es2022", "module": "esnext", "moduleResolution": "node", "jsx": "react-jsx"}, "include": ["**/*.ts", "**/*.tsx"]}`,
		"b.tsx": `
export const Away = () => <i />; // by: c.tsx:6
export const twice = (x: number) => x * 2; // by: c.tsx:11
`, "c.tsx": `import { Away, twice } from "./b";
const Inner = ({ title }: { title: string }) => <b>{title}</b>; // by: c.tsx:5
const add = (x: number) => x + 1; // by: c.tsx:10
export function App() {
  return <div><Inner title="x" />
    <Away /></div>;
}
export async function parts(list: number[]) {
  App();
  const a = list.map(add);
  const b = list.map(twice);
  const c = (() => 1)(); // by: c.tsx:12
  const d = await (async () => 2)(); // by: c.tsx:13
  void (async function named() { console.log(a); })(); // by: c.tsx:14
  const e = a ? (function () { return 3; })() : 4; // by: c.tsx:15
  return [a, b, c, d, e];
}
parts([1]);
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Place   string
				Reached *bool
				Callers struct{ Rows []struct{ Place string } }
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { place reached callers { rows(first: 50) { place } } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		_, want, marked := strings.Cut(line, "// by: ")
		if !marked {
			continue
		}
		seen++
		var by []string
		for _, r := range f.Callers.Rows {
			by = append(by, r.Place)
		}
		slices.Sort(by)
		assert.Equal(t, []string{want}, slices.Compact(by), "who runs %s", line)
		if assert.NotNil(t, f.Reached, line) {
			assert.True(t, *f.Reached, "reached: %s", line)
		}
	}
	require.Equal(t, strings.Count(files["b.tsx"]+files["c.tsx"], "// by: "), seen, "every marked function is in the answer")
}
