package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLanguageCalls: a method that JavaScript calls itself is never one that nobody calls: what JSON.stringify, String, Number, a template, +, <
// and Node's console run of an object. So is the getter of an object literal, which JSON.stringify, Object.entries, values, assign and {...x} run; a getter of a
// class is its prototype's, and none of them runs it. The object's other methods keep the certain answer.
func TestLanguageCalls(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"a.ts": `import { inspect } from "node:util";
import * as util from "node:util";
class Shown {
  toJSON() { return 1; } // callers: open
  toString() { return "s"; } // callers: open
  valueOf() { return 1; } // callers: open
  [Symbol.toPrimitive]() { return 1; } // callers: open
  [inspect.custom]() { return "k"; } // callers: open
  get size() { return 1; } // callers: whole
  other() { return 2; } // callers: whole
}
class Other {
  [util.inspect.custom]() { return "k"; } // callers: open
}
const key = Symbol.for("nodejs.util.inspect.custom");
class Third {
  [key]() { return "k"; } // callers: open
  ["plain"]() { return "p"; } // callers: whole
}
function literal() {
  return {
    get now() { return 1; }, // callers: open
  };
}
class Added {
  valueOf() { return 1; } // callers: open
}
class Counted {
  valueOf() { return 1; } // callers: open
}
class Compared {
  valueOf() { return 1; } // callers: open
}
class Written {
  toString() { return "w"; } // callers: open
}
const entries = { get a() { return 1; } }; // callers: open
const values = { get a() { return 1; } }; // callers: open
const spread = { get a() { return 1; } }; // callers: open
const assigned = { get a() { return 1; } }; // callers: open
console.log(Object.entries(entries), Object.values(values), { ...spread }, Object.assign({}, assigned));
console.log((new Added() as any) + 1, Number(new Counted()), (new Compared() as any) < 2, ` + "`${new Written()}`" + `);
const s = new Shown();
console.log(s, new Other(), new Third());
console.log(JSON.stringify({ a: [s] }), String(s), +(s as any), JSON.stringify(literal()));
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
					Total    int
					Complete bool
					Gaps     []struct{ Reason string }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { name place reached callers { total complete gaps { reason } } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		_, says, marked := strings.Cut(line, "// callers: ")
		if !marked {
			continue
		}
		seen++
		assert.Equal(t, says == "whole", f.Callers.Complete, "%s: %s", f.Name, line)
		if says == "open" && f.Reached != nil {
			assert.True(t, *f.Reached, "not unreached: %s", line)
		}
	}
	require.Equal(t, strings.Count(files["a.ts"], "// callers: "), seen, "every marked method is in the answer")
}
