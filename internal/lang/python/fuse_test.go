package python

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The MaxOpsPerCallable fuse (translate.Body.Finish) holds for the languages on the kit: a Python function whose
// translation passes it is stored as an Absent body (one not-modelled record over the whole body, no partial op),
// the trip reported as a fuse defect; the file's other function keeps its body. Before, the kit stored the body
// whatever its size.
func TestBudgetFusesTheCallable(t *testing.T) {
	saved := translate.MaxOps
	translate.MaxOps = 40
	defer func() { translate.MaxOps = saved }()
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := New(py, nil)
	require.NoError(t, err)
	src := "def f(x):\n" + strings.Repeat("    x = x + 1\n", 60) + "    return x\n\n\ndef h(x):\n    return x\n"
	tr := langtest.Translate(t, l, map[string]string{"m.py": src}, decodeNothing)
	require.Empty(t, tr.Errs)
	var f, h *model.Body
	for n, b := range tr.Bodies {
		switch {
		case strings.HasSuffix(n, ".f") || n == "f":
			f = b
		case strings.HasSuffix(n, ".h") || n == "h":
			h = b
		}
	}
	require.NotNil(t, f, "f is stored")
	require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, f.Ops.Kind, "no partial ops")
	require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, f.Opaques.Kind)
	require.Equal(t, []model.Reason{model.ReasonBudget}, f.Opaques.Reason)
	require.NotNil(t, h)
	require.Greater(t, len(h.Ops.Kind), 1, "h keeps its body")
	require.Contains(t, tr.Hits, langtest.LimitHit{Limit: capacity.MaxOpsPerCallable, Outcome: run.OutcomeFuseDefect})
}
