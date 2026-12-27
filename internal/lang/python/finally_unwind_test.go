package python

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// finallyLanguage is the Python language over the python3 on the PATH.
func finallyLanguage(t *testing.T) lang.Language {
	t.Helper()
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := New(py, nil)
	require.NoError(t, err)
	return l
}

// A finally whose code protects code of its own (a with, a try) is lowered once per way out of its try. Each return
// of an except runs it in full: the second return's copy is the finally's, never the with's closing left behind by
// the first copy. Before, the first copy's with overwrote the finally on the lowering's stack of cleanups (it was
// pushed onto a slice sharing the stack's array), so the second return ran that closing alone, inside the first
// copy's region: aurora's server/chat/background/task.py (run_background_chat) failed "block 679: enters region 37 at
// block 687, not at its head" and with it every body of the file.
func TestFinallyRunsWholeOnEveryReturn(t *testing.T) {
	l := finallyLanguage(t)
	for _, tc := range []struct {
		name, src string
		// calls are the calls at g()'s site (g, __enter__, and __exit__ in the with's handler and in its closing) in the
		// finally's four copies: one per return, the raise path's and the normal end's
		calls int
	}{
		{"a with inside a try in the finally", "def f():\n    try:\n        pass\n    except E:\n        return 2\n    except F:\n        return 1\n" +
			"    finally:\n        try:\n            with g():\n                pass\n        except G:\n            pass\n", 16},
		{"a with in the finally", "def f():\n    try:\n        pass\n    except E:\n        return 2\n    except F:\n        return 1\n" +
			"    finally:\n        with g():\n            pass\n", 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := langtest.Translate(t, l, map[string]string{"m.py": tc.src}, decodeNothing)
			require.Empty(t, tr.Errs)
			var f *model.Body
			for n, b := range tr.Bodies {
				if n == "f" || strings.HasSuffix(n, ".f") {
					f = b
				}
			}
			require.NotNil(t, f)
			at := uint32(strings.Index(tc.src, "g()"))
			n := 0
			for i, k := range f.Ops.Kind {
				if (k == model.OpCall || k == model.OpOpaqueCall) && f.Ops.Site[i].Start == at {
					n++
				}
			}
			require.Equal(t, tc.calls, n, "every way out runs the whole finally")
		})
	}
}
