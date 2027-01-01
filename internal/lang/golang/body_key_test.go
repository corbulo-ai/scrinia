package golang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A body is translated again when a declaration its types reach changes, however far away it is and whatever else they
// reach: its key holds each of them. U is reached from f through T, beside types that refer to nothing (Leaf) and to
// each other (T and its method).
func TestBodyKeyHoldsWhatItsTypesReach(t *testing.T) {
	keyOf := func(field string) (f, g [32]byte) {
		tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": `package p

type Leaf struct{ s string }

type U struct{ ` + field + ` int }

type T struct {
	l Leaf
	u *U
}

func g(l Leaf) Leaf { return l }

func (t *T) Next(l Leaf) *T { return t }

func f(l Leaf, t *T) *T { return t.Next(l) }
`})
		require.Empty(t, tr.errs)
		file := tr.files["p.go"]
		keys := map[string][32]byte{}
		for i, d := range file.Callables.Decl {
			keys[file.Strings.At(file.Decls.Name[d])] = file.Callables.CacheKey[i]
		}
		require.Contains(t, keys, "f")
		require.Contains(t, keys, "g")
		return keys["f"], keys["g"]
	}
	f, g := keyOf("n")
	f2, g2 := keyOf("renamed")
	require.NotEqual(t, f, f2, "a field of U was renamed: f's types reach it")
	require.Equal(t, g, g2, "g's types do not")
}
