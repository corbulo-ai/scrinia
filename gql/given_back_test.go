package gql_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGivenBack: a function that a call gives back, and a method that is a value, are not ones that nobody calls where a library is given
// them: which call runs them is not named, and the list says that it may be missing.
func TestGivenBack(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.json": `{"name": "a"}`, "tsconfig.json": objectFunctionsConfig,
		"d.ts": `const byName = (key: string) =>
  (a: any, b: any) => a[key] - b[key]; // not nobody
const choose = () =>
  (x: number) => x > 1; // not nobody
class Spaces {
  constructor(private readonly list: number[]) {}
  sorted() {
    const keep = choose();
    this.list.sort(byName("a"));
    return [this.list.filter(this.allowed), this.list.filter(keep)];
  }
  private allowed(x: number | null) { return x !== null; } // not nobody
}
new Spaces([1]).sorted();
`}
	h := heldfixture.Hold(t, files)
	require.Empty(t, h.Failed, "every part is read")
	var v struct {
		Functions struct {
			Rows []struct {
				Place   string
				Reached *bool
				Callers struct {
					Total    int
					Complete bool
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { rows(first: 100) { place reached callers { total complete } } } }`, &v)
	seen := 0
	for _, f := range v.Functions.Rows {
		line := lineOf(t, files, f.Place)
		if !strings.Contains(line, "// not nobody") {
			continue
		}
		seen++
		assert.False(t, f.Callers.Total == 0 && f.Callers.Complete, "said to have no callers: %s", line)
		if f.Reached != nil {
			assert.True(t, *f.Reached, "said to be unreached: %s", line)
		}
	}
	require.Equal(t, 3, seen)
}
