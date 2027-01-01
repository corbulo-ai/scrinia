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

// TestImportedVariable: a call of a variable that another module exports runs the function that the variable holds: one chosen by a condition,
// one assigned after the declaration, one that a call made.
func TestImportedVariable(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"lib.ts": `
declare const dev: boolean;
let warn = (_: string) => {}; // by: main.ts:3, main.ts:4
if (dev) {
  warn = (text: string) => { console.log(text); }; // by: main.ts:3, main.ts:4
}
export { warn };
export const type = dev
  ? (name: string) => name // by: main.ts:5
  : (name: string) => name + "!"; // by: main.ts:5
const wrap = (run: (n: number) => number) => (n: number) => run(n); // by: lib.ts:12, main.ts:6
export const made = wrap((n) => n + 1); // by: lib.ts:11
export const plain = () => 1; // by: main.ts:7
`, "main.ts": `import { warn, type, made, plain } from "./lib";
import * as lib from "./lib";
warn("a");
lib.warn("b");
type("c");
made(1);
plain();
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Place   string
				Callers struct{ Rows []struct{ Place string } }
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions(in: "lib.ts") { rows(first: 50) { name place callers { rows(first: 50) { place } } } } }`, &v)
	by, want := map[string][]string{}, map[string][]string{}
	for _, f := range v.Functions.Rows {
		for _, r := range f.Callers.Rows {
			by[f.Place] = append(by[f.Place], r.Place)
		}
		if _, says, marked := strings.Cut(lineOf(t, files, f.Place), "// by: "); marked {
			want[f.Place] = strings.Split(says, ", ")
		}
		slices.Sort(by[f.Place])
		by[f.Place] = slices.Compact(by[f.Place])
	}
	for place, w := range want {
		assert.Equal(t, w, by[place], "who calls %s", lineOf(t, files, place))
	}
	require.Len(t, want, strings.Count(files["lib.ts"], "// by: "), "every marked line has a function")
}
