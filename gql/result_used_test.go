package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestResultUsed: a call that gives several results is used where one of them is, also a call into a library that the graph does not hold.
func TestResultUsed(t *testing.T) {
	t.Parallel()
	for language, c := range map[string]struct {
		files map[string]string
		want  map[string]any
	}{
		"go": {map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire example.com/gone v1.0.0\n", "m.go": `package m

import (
	"os"

	"example.com/gone"
)

func A(s string) error {
	_, err := gone.Parse(s)
	if err != nil {
		return err
	}
	return nil
}

func B(s string) {
	_, _ = gone.Parse(s)
	gone.Parse(s)
}

func C(s string) error {
	_, err := os.Open(s)
	return err
}

func D(s string) any {
	return gone.One(s)
}
`}, map[string]any{"m.go:10": true, "m.go:18": false, "m.go:19": false, "m.go:23": true, "m.go:28": true}},
		"python": {map[string]string{"m.py": `import gone


def a(s):
    x, y = gone.parse(s)
    return y


def b(s):
    gone.parse(s)
`}, map[string]any{"m.py:5": true, "m.py:10": false}},
		"typescript": {map[string]string{"package.json": `{"name": "m"}`, "m.ts": `import { parse } from "gone";
export function a(s: string) {
  const [x, y] = parse(s);
  return y;
}
export function b(s: string) {
  parse(s);
}
`}, map[string]any{"m.ts:3": true, "m.ts:7": false}},
	} {
		t.Run(language, func(t *testing.T) {
			t.Parallel()
			var got struct {
				Ops gqlRows[struct {
					Place      string
					ResultUsed any
				}]
			}
			askGQL(t.Context(), t, languageReader(t, language, c.files), newSession(t), `{ ops(op: [Call, OpaqueCall]) { rows(first: 50) { place resultUsed } } }`, &got)
			used := map[string]any{}
			for _, r := range got.Ops.Rows {
				used[r.Place] = r.ResultUsed
			}
			require.Equal(t, c.want, used)
		})
	}
}
