package python

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

// TestEmit_sameEveryTime: a file's document is the same whichever process writes it. Inner hands the names of outer on to leaf
// without using them: symtable lists such names in the order of a set, and two indexes of django differed in nine documents.
func TestEmit_sameEveryTime(t *testing.T) {
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := newLanguage(py)
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.py"), []byte(`def outer(alpha, beta, gamma, delta, epsilon, zeta, eta, theta):
    def inner():
        def leaf():
            return alpha, beta, gamma, delta, epsilon, zeta, eta, theta
        return leaf
    return inner
`), 0o600))
	first, err := l.Emit(t.Context(), dir, "a.py")
	require.NoError(t, err)
	require.Contains(t, string(first), `"alpha":["free"],"beta":["free"],"delta":["free"]`)
	for range 5 {
		next, err := l.Emit(t.Context(), dir, "a.py")
		require.NoError(t, err)
		require.Equal(t, string(first), string(next))
	}
}
