package golang

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// The MaxOpsPerCallable fuse is a defect of the index: a function whose translation passes it fails
// alone (internal, Budget, reported as a fuse defect), and the fragment holds Absent bodies for it and its closures:
// one not-modeled record over the whole body and no partial op. The other function is translated.
func TestTranslateFuseIsDefect(t *testing.T) {
	saved := maxOps
	maxOps = 40
	defer func() { maxOps = saved }()
	src := "package p\n\nfunc f(x int) int {\n\tg := func() int { return x }\n" + strings.Repeat("\tx = x + 1\n", 100) +
		"\treturn x + g()\n}\n\nfunc h(x int) int { return x }\n"
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src})
	for _, name := range []string{"f", "f.func1"} {
		b := tr.bodies[name]
		require.NotNil(t, b, name)
		require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, b.Ops.Kind, "%s: no partial ops", name)
		require.Equal(t, 1, countExits(b, model.ExitNoReturn), name)
		require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, b.Opaques.Kind, name)
		require.Equal(t, []model.Reason{model.ReasonBudget}, b.Opaques.Reason, name)
		require.Equal(t, model.LayerControl|model.LayerValue|model.LayerCall, b.Opaques.Open[0], name)
	}
	require.Equal(t, 1, countExits(tr.bodies["h"], model.ExitReturn))
	require.Len(t, tr.errs, 1)
	require.Contains(t, tr.errs[0], "p.f [")
	require.Contains(t, tr.errs[0], "MaxOpsPerCallable fuse")
	require.Contains(t, tr.hits, langtest.LimitHit{Limit: capacity.MaxOpsPerCallable, Outcome: run.OutcomeFuseDefect})
	require.Equal(t, int64(1), tr.recs[0].Translate.Truncated)
	require.Equal(t, int64(1), tr.recs[0].Translate.Calls["translate failures"])
}

// A translator defect (a panicking row) fails only the callable it fires in (T2): the sub-unit is a failure,
// the unit and every other callable of the file are translated.
func TestPanicInARowFailsOnlyItsCallable(t *testing.T) {
	rowProbe = func(no uint16) {
		if no == rE26 {
			panic("injected translator defect")
		}
	}
	defer func() { rowProbe = nil }()
	src := "package p\n\nfunc f(a, b bool) bool { return a && b }\n\nfunc g(x int) int { return x + 1 }\n"
	tr := translateAll(t, map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src})
	require.Len(t, tr.errs, 1)
	require.Contains(t, tr.errs[0], "p.f [")
	require.Contains(t, tr.errs[0], "injected translator defect")
	require.NotNil(t, tr.bodies["g"])
	require.Nil(t, tr.bodies["f"])
	require.NotNil(t, tr.files["p.go"])
	require.Equal(t, int64(1), tr.recs[0].Translate.Calls["translate failures"])
}
