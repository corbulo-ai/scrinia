package typescript

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

func countExit(b *model.Body, e model.ExitKind) int {
	n := 0
	for _, x := range b.Blocks.Exit {
		if x == e {
			n++
		}
	}
	return n
}

// The MaxOpsPerCallable fuse is a defect of the index: a group whose translation passes it fails alone
// (internal, Budget, reported as a fuse defect), also when the fuse trips inside a loop and a protected region, and
// the unit stores Absent bodies for the callable and its closures: one not-modelled record over the whole body and
// no partial op. The other function is translated; the counters report the truncated callable.
func TestBudgetFusesTheGroup(t *testing.T) {
	saved := maxOps
	maxOps = 40
	defer func() { maxOps = saved }()
	l, err := New()
	require.NoError(t, err)
	tests := []struct {
		name string
		src  string
	}{
		{name: "straight line", src: "export function f(x: number) {\n  const g = () => x;\n" + strings.Repeat("  x = x + 1;\n", 60) +
			"  return x + g();\n}\nexport function h(x: number) { return x; }\n"},
		{name: "inside a loop and a try", src: "export function f(x: number) {\n  const g = () => x;\n  try {\n    while (x) {\n" +
			strings.Repeat("      x = x - 1;\n", 60) + "    }\n  } finally {\n    x = 0;\n  }\n  return x + g();\n}\n" +
			"export function h(x: number) { return x; }\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := langtest.Translate(t, l, map[string]string{"a.ts": tt.src}, decodeCounts)
			for _, name := range []string{"f", "f.g"} {
				b := tr.Bodies[name]
				require.NotNil(t, b, name)
				require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, b.Ops.Kind, "%s: no partial ops", name)
				require.Equal(t, 1, countExit(b, model.ExitNoReturn), name)
				require.Zero(t, countExit(b, model.ExitReturn), name)
				require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, b.Opaques.Kind, name)
				require.Equal(t, []model.Reason{model.ReasonBudget}, b.Opaques.Reason, name)
				require.Equal(t, model.LayerControl|model.LayerValue|model.LayerCall, b.Opaques.Open[0], name)
			}
			require.Equal(t, 1, countExit(tr.Bodies["h"], model.ExitReturn))
			require.Len(t, tr.Errs, 1)
			require.Contains(t, tr.Errs[0], "a.ts:f [")
			require.Contains(t, tr.Errs[0], "MaxOpsPerCallable fuse")
			require.Contains(t, tr.Hits, langtest.LimitHit{Limit: capacity.MaxOpsPerCallable, Outcome: run.OutcomeFuseDefect})
			require.Equal(t, int64(1), tr.Recs[0]["body bodies truncated at MaxOpsPerCallable (40)"])
		})
	}
}

// A translator defect (a panicking row) fails only the group it fires in (T2): its sub-unit is a failure, every
// other callable of the file and the file's declarations are translated, and the failure is counted.
func TestPanicInARowFailsOnlyItsGroup(t *testing.T) {
	rowProbe = func(no uint16) {
		if no == rLogical {
			panic("injected translator defect")
		}
	}
	defer func() { rowProbe = nil }()
	l, err := New()
	require.NoError(t, err)
	src := "export function f(a, b) { return a && b; }\nexport function g(x: number) { return x + 1; }\n"
	tr := langtest.Translate(t, l, map[string]string{"a.ts": src}, decodeCounts)
	require.Len(t, tr.Errs, 1)
	require.Contains(t, tr.Errs[0], "a.ts:f [")
	require.Contains(t, tr.Errs[0], "injected translator defect")
	require.NotNil(t, tr.Bodies["g"])
	require.Nil(t, tr.Bodies["f"])
	require.NotNil(t, tr.Files["a.ts"])
}
