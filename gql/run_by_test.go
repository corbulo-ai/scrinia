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

// TestRunByLibraryCall: a function that a library call runs before it returns has that call as its caller: the callback of map and sort, the
// executor of a Promise, what replace asks for each match. It is not one that nobody calls. One that nobody runs stays so.
func TestRunByLibraryCall(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"a.ts": `export function main(list: number[], text: string, map: Map<string, number>) {
  const a = list.map((x) => x + 1); // by: a.ts:2
  const b = list.filter((x) => x > 1); // by: a.ts:3
  list.forEach((x) => { console.log(x); }); // by: a.ts:4
  list.sort((x, y) => x - y); // by: a.ts:5
  const c = list.reduce((sum, x) => sum + x, 0); // by: a.ts:6
  const d = list.some((x) => x > 2) && list.every(
    (x) => x > 0); // by: a.ts:7
  const e = list.find((x) => x === 3); // by: a.ts:9
  const f = text.replace(/a/g, (m) => m + "b"); // by: a.ts:10
  const g = new Promise<void>((resolve) => { resolve(); }); // by: a.ts:11
  const h = Array.from(list, (x) => x * 2); // by: a.ts:12
  const i = list.flatMap((x) => [x, x]); // by: a.ts:13
  map.forEach((v) => { console.log(v); }); // by: a.ts:14
  const k = list.map(named);
  const unused = () => 1; // by: nobody
  return [a, b, c, d, e, f, g, h, i, k];
}
function named(x: number) { return x; } // by: a.ts:15
main([1], "a", new Map());
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Place   string
				Reached *bool
				Callers struct {
					Complete bool
					Rows     []struct{ Place string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t),
		`{ functions(in: "a.ts") { rows(first: 100) { name place reached callers { complete rows(first: 50) { place } } } } }`, &v)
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
		if by = slices.Compact(by); want == "nobody" {
			assert.Empty(t, by, line)
			continue
		}
		assert.Equal(t, []string{want}, by, "who runs %s", line)
		if assert.NotNil(t, f.Reached, line) {
			assert.True(t, *f.Reached, "reached: %s", line)
		}
	}
	require.Equal(t, strings.Count(files["a.ts"], "// by: "), seen, "every marked function is in the answer")
}
