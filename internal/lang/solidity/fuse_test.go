package solidity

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

// The MaxOpsPerCallable fuse (translate.Body.Finish) holds for Solidity: a function whose translation passes it is
// stored as an Absent body (one not-modelled record over the whole body, no partial op), the trip reported as a fuse
// defect; the file's other function keeps its body (Solidity translates a file's bodies in one sub-unit, so the
// callable is replaced in place). Before, Solidity stored the body whatever its size.
func TestBudgetFusesTheCallable(t *testing.T) {
	saved := translate.MaxOps
	translate.MaxOps = 40
	defer func() { translate.MaxOps = saved }()
	src := "// SPDX-License-Identifier: MIT\npragma solidity ^0.8.0;\n\ncontract C {\n    function f(uint x) public pure returns (uint) {\n" +
		strings.Repeat("        x = x + 1;\n", 60) + "        return x;\n    }\n\n    function h(uint x) public pure returns (uint) {\n        return x;\n    }\n}\n"
	tr := langtest.Translate(t, sharedLanguage(t), map[string]string{"src/C.sol": src}, viewRecord)
	require.Empty(t, tr.Errs)
	b, ok := tr.Bodies["C.f"]
	require.True(t, ok, "f is stored")
	require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, b.Ops.Kind, "no partial ops")
	require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, b.Opaques.Kind)
	require.Equal(t, []model.Reason{model.ReasonBudget}, b.Opaques.Reason)
	require.Greater(t, len(tr.Bodies["C.h"].Ops.Kind), 1, "h keeps its body")
	require.Contains(t, tr.Hits, langtest.LimitHit{Limit: capacity.MaxOpsPerCallable, Outcome: run.OutcomeFuseDefect})
}
