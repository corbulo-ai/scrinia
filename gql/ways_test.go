package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestWays: a call in a finally block runs after each way out of the try, and has a row for each. The list says at how many places
// in the source its rows stand, and each such row which way it is. Two calls on one line are two places.
func TestWays(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		language     string
		files        map[string]string
		once, inside string // the place of a line with two calls, and of the call in the finally
	}{
		"typescript": {"typescript", map[string]string{"tsconfig.json": objectFunctionsConfig, "package.json": `{"name": "m", "version": "1.0.0"}`,
			"a.ts": `export function drop(id: string): void { console.log(id); }
export function twice(id: string) { drop(id); drop(id); }
export function early(id: string): number {
  try {
    if (!id) { return 0; }
    return id.length;
  } finally {
    drop(id);
  }
}
export const later = async (id: string) => plain(id);
function plain(id: string): number { return id.length; }
export function which(x: boolean): number {
  let done = () => 1;
  try {
    if (x) { done = () => 2; return 1; }
    return 2;
  } finally {
    done();
  }
}
`}, "a.ts:2", "a.ts:8"},
		"python": {"python", map[string]string{"m.py": `def drop(id: str) -> None:
    print(id)


def twice(id: str) -> None:
    drop(id); drop(id)


def early(id: str) -> int:
    try:
        if not id:
            return 0
        return len(id)
    finally:
        drop(id)
`}, "m.py:6", "m.py:15"},
		"java": {"java", map[string]string{"m/A.java": `package m;

public class A {
  static void drop(String id) { System.out.println(id); }
  static void twice(String id) { drop(id); drop(id); }
  public static int early(String id) {
    try {
      if (id == null) { return 0; }
      return id.length();
    } finally {
      drop(id);
    }
  }
}
`}, "m/A.java:5", "m/A.java:11"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, tt.language, tt.files)
			type list struct {
				Total, Places int
				Rows          []struct {
					Place string
					Way   *struct{ Number, Of int }
				}
			}
			var res struct {
				Functions struct {
					Rows []struct{ Callers list }
				}
				Ops list
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ functions(named: "drop") { rows { callers { total places rows { place way { number of } } } } }
				ops(op: [Call], callee: ["drop"]) { total places rows { place way { number of } } } }`, &res)
			require.Len(t, res.Functions.Rows, 1)
			for what, l := range map[string]list{"callers": res.Functions.Rows[0].Callers, "ops": res.Ops} {
				require.Equal(t, 3, l.Places, what)
				require.Equal(t, 5, l.Total, "%s: two on one line, and one for each return and for a failure", what)
				require.Len(t, l.Rows, l.Total, what)
				ways := []int{}
				for i, r := range l.Rows {
					if r.Place == tt.once {
						require.Nil(t, r.Way, what)
						continue
					}
					require.Equal(t, tt.inside, r.Place, what)
					require.NotNil(t, r.Way, what)
					require.Equal(t, 3, r.Way.Of, what)
					if len(ways) > 0 {
						require.Equal(t, tt.inside, l.Rows[i-1].Place, "%s: one after another", what)
					}
					ways = append(ways, r.Way.Number)
				}
				require.Equal(t, []int{1, 2, 3}, ways, what)
			}
			// the promise of an async function's value is made at the value's place, and is no second way to it
			var all struct {
				Ops struct{ Total, Places int }
			}
			askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], callee: ["plain", "resolve"]) { total places } }`, &all)
			require.Equal(t, all.Ops.Total, all.Ops.Places)
			if tt.language == "typescript" {
				// the ways may run different functions, and are one place all the same
				var which struct{ Ops list }
				askGQL(context.Background(), t, rd, newSession(t), `{ ops(op: [Call], owner: "which") { total places rows { place way { number of } } } }`, &which)
				require.Equal(t, 1, which.Ops.Places)
				require.Equal(t, 3, which.Ops.Total)
			}
			text, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)}, `{ ops(op: [Call], callee: ["drop"]) { rows { place } } }`, gql.Text)
			require.NoError(t, err)
			require.Contains(t, text, "3 places")
			require.Contains(t, text, tt.inside+"  Call (way 2 of 3)")
			text, err = gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)}, `{ ops(op: [Call], callee: ["drop"]) { rows { place owner { name } heldLocks { read } } } }`, gql.Text)
			require.NoError(t, err)
			require.Contains(t, text, tt.inside+" (way 2 of 3)", "a list of uses, one line each")
			text, err = gql.Run(context.Background(), gql.Config{Reader: rd, Session: newSession(t)}, `{ ops(op: [Call], owner: "twice") { rows { place } } }`, gql.Text)
			require.NoError(t, err)
			require.NotContains(t, text, "places")
		})
	}
}
