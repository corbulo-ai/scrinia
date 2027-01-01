package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestURLPartsComeFromTheText: a part of a URL object, read at once, taken apart or through another function, comes from the text
// the object is made of.
func TestURLPartsComeFromTheText(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"package.json": `{"name": "a"}`, "a.ts": `interface Parts { pathname: string; search: string }
function read(text: string) {
  const u = new URL(text);
  return u.pathname;
}
function apart(text: string): Parts {
  const { pathname, search } = new URL(text);
  return { pathname, search };
}
export const one = read('http://n/one');
export const two = apart('http://n/two').pathname;
`})
	var v struct {
		Ops struct {
			Rows []struct {
				Place   string
				Origins struct {
					Rows []struct{ At struct{ Literal *string } }
				}
			}
		}
	}
	askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(op: [FieldRead]) { rows { place origins { rows { at { literal } } } } } }`, &v)
	got := map[string][]string{}
	for _, r := range v.Ops.Rows {
		for _, o := range r.Origins.Rows {
			if o.At.Literal != nil {
				got[r.Place] = append(got[r.Place], *o.At.Literal)
			}
		}
	}
	require.Equal(t, []string{"http://n/one"}, got["a.ts:4"])
	require.Contains(t, got["a.ts:7"], "http://n/two")
	require.Equal(t, []string{"http://n/two"}, got["a.ts:11"])
}
