package rust

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The MaxOpsPerCallable fuse (translate.Body.Finish) holds for Rust: a function whose translation passes it fails its
// group's sub-unit alone (internal, Budget, reported as a fuse defect), and the unit stores Absent bodies for the
// function and its closure: one not-modelled record over the whole body and no partial op. The other function
// keeps its body. Before, Rust stored the body whatever its size.
func TestBudgetFusesTheGroup(t *testing.T) {
	saved := translate.MaxOps
	translate.MaxOps = 40
	defer func() { translate.MaxOps = saved }()
	files := map[string]string{
		"Cargo.toml": "[package]\nname = \"fuse\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub fn f(mut x: u32) -> u32 {\n    let g = |y: u32| y + 1;\n" + strings.Repeat("    x = x + 1;\n", 60) +
			"    g(x)\n}\n\npub fn h(x: u32) -> u32 {\n    x\n}\n",
	}
	tr := langtest.Translate(t, sharedLanguage(t), files, viewRecord)
	var fused []string
	for name, b := range tr.Bodies {
		if name != "f" && !strings.HasPrefix(name, "f::") && !strings.HasPrefix(name, "f.") {
			continue
		}
		fused = append(fused, name)
		require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, b.Ops.Kind, "%s: no partial ops", name)
		require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, b.Opaques.Kind, name)
		require.Equal(t, []model.Reason{model.ReasonBudget}, b.Opaques.Reason, name)
	}
	require.Len(t, fused, 2, "f and its closure are Absent: %v", fused)
	require.Contains(t, tr.Bodies, "h")
	require.Greater(t, len(tr.Bodies["h"].Ops.Kind), 1, "h keeps its body")
	require.Len(t, tr.Errs, 1)
	require.True(t, strings.HasPrefix(tr.Errs[0], "src/lib.rs:f "), tr.Errs[0])
	require.Contains(t, tr.Errs[0], "MaxOpsPerCallable fuse")
	require.Contains(t, tr.Hits, langtest.LimitHit{Limit: capacity.MaxOpsPerCallable, Outcome: run.OutcomeFuseDefect})
}
