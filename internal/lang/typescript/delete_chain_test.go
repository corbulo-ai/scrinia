package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestDeleteInAnOptionalChain: delete of a member of an optional chain (delete o?.[a]?.[b], from omni's frontend
// tests, where it panicked: the chain was never opened) translates inside its chain: each optional link tests its
// object and the member is removed on the not-nullish path. A plain delete removes its member as before.
func TestDeleteInAnOptionalChain(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler"}}`,
		"a.ts": `export function drop(o: Record<string, Record<string, number>> | undefined, a: string, b: string) {
  delete o?.[a]?.[b]
}
export function plain(o: Record<string, number>, a: string) {
  delete o[a]
}
`}, decodeCounts)
	require.Empty(t, tr.Errs)
	for name, want := range map[string]int{"drop": 1, "plain": 1} {
		var body *model.Body
		for n, b := range tr.Bodies {
			if n == name || len(n) > len(name) && n[len(n)-len(name)-1:] == "."+name {
				body = b
			}
		}
		require.NotNil(t, body, name)
		got := 0
		for _, k := range body.Ops.Kind {
			if k == model.OpInvalidate {
				got++
			}
		}
		require.Equal(t, want, got, name)
	}
}
