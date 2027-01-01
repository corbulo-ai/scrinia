package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestCalledByName: of an object given to addEventListener or new Proxy the library calls the methods its declaration names, and of one given to
// JSON.stringify or String those of the language: none of them is one that nobody calls, whether it is a method or a function held in a field.
func TestCalledByName(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"a.ts": `class Held {
  handleEvent = () => 1; // open
}
class Base { handleEvent() { return 1; } } // open
class Derived extends Base {
  other() { return 2; } // whole
}
class Kept {
  handleEvent() { return 1; } // open
  other() { return 2; } // open
}
const kept = new Kept();
window.addEventListener("a", new Held());
window.addEventListener("b", new Derived());
window.addEventListener("c", kept);
setTimeout(console.log, 1, kept);
window.addEventListener("d", { handleEvent: () => 1 }); // open
window.addEventListener("e", { handleEvent() { return 1; } }); // open
const get = () => 1; // open
new Proxy({}, { get });
new Proxy({}, { has: function () { return true; } }); // open
new Proxy({ run() { return 1; } }, {}); // open
JSON.stringify({ toJSON: () => 1 }); // open
JSON.stringify({ a: { toJSON: () => 1 } }); // open
JSON.stringify([{ toJSON() { return 1; } }]); // open
String({ toString: () => "s" }); // open
const json = () => 1; // open
JSON.stringify({ toJSON: json });
JSON.stringify({ toJSON() { return 1; } }); // open
const text = ` + "`${{ toString: () => \"s\" }}`" + `; // open
console.log({ [Symbol.toPrimitive]: () => 1 }); // open
interface Shaped { toJSON: () => number }
const shaped: Shaped = { toJSON: () => 1 }; // open
JSON.stringify(shaped);
JSON.stringify({ a: 1 }, (k, v) => v); // open
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Place   string
				Callers struct {
					Total    int
					Complete bool
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { name place callers { total complete } } } }`, &v)
	seen := map[string]bool{}
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		_, says, marked := strings.Cut(line, "// ")
		if !marked {
			continue
		}
		seen[line] = true
		if says == "whole" {
			assert.True(t, f.Callers.Complete, "%s: %s", f.Name, line)
		} else {
			assert.False(t, f.Callers.Total == 0 && f.Callers.Complete, "said to have no callers: %s: %s", f.Name, line)
		}
	}
	require.Len(t, seen, strings.Count(files["a.ts"], "// "))
}

// TestGivenBackByList: a function in a list that Python's list, iter or zip is given comes back out of it: it is not one that nobody calls.
func TestGivenBackByList(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"a.py": `def one():
    return 1

def two():
    return 2

list([one])[0]()
next(iter([two]))()
`})
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Name    string
				Callers struct {
					Total    int
					Complete bool
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { name callers { total complete } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		if strings.HasSuffix(f.Name, "one") || strings.HasSuffix(f.Name, "two") {
			seen++
			assert.False(t, f.Callers.Total == 0 && f.Callers.Complete, "said to have no callers: %s", f.Name)
		}
	}
	require.Equal(t, 2, seen)
}
