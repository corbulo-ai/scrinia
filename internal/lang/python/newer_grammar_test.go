package python

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

// A file in a form that only a later Python has is said to be that: not each that the parser rejects, and not one that no Python takes.
func TestEmitNewerGrammar(t *testing.T) {
	dir, rejected, read := t.TempDir(), 0, 0
	const written = "the file is written for Python 3.14 or newer (except A, B: without parentheses), and was read with Python "
	for name, c := range map[string]struct {
		source string
		newer  bool
	}{
		"two.py":   {"try:\n    pass\nexcept ValueError, KeyError:\n    pass\n", true},
		"group.py": {"try:\n    pass\nexcept* ValueError, KeyError:\n    pass\n", true},
		"named.py": {"try:\n    pass\nexcept ValueError, KeyError as e:\n    pass\n", false},
		"other.py": {"def f(:\n    pass\n", false},
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(c.source), 0o600))
		for _, v := range pyemit.Versions {
			l := pythonOf(t, v)
			if l == nil {
				continue
			}
			_, err := l.Emit(context.Background(), dir, name)
			t.Logf("%s asked of Python %s, rejected: %t", name, v, err != nil)
			if c.newer && !versionAfter("3.14", v) {
				require.NoError(t, err, "%s with %s", name, v)
				read++
				continue
			}
			rejected++
			require.ErrorContains(t, err, "SyntaxError", "%s with %s", name, v)
			require.ErrorContains(t, err, name, v)
			if name == "group.py" && v == "3.10" {
				continue // it has no except*, so its error is of another kind
			}
			if c.newer {
				require.ErrorContains(t, err, written+v+": name a newer one with -python", name)
			} else {
				require.NotContains(t, err.Error(), "Python 3.14", "%s with %s", name, v)
			}
		}
	}
	require.Equal(t, 2, read, "python3.14 is not on PATH")
	require.GreaterOrEqual(t, rejected, 6, "no python3.10 to python3.13 on PATH") // two files by 3.14, all four by each before it
}
