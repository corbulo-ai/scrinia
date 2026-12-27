package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestGuardSubjectRows: a branch is decided by the values its typed predicate tests — never a comparison's constant;
// a row naming no tested value (untyped, or a kind this reader does not know) by the condition value itself; a range
// loop's own test's rows carry guardIterTest for the description rule.
func TestGuardSubjectRows(t *testing.T) {
	t.Parallel()
	const nops = 5 // ops 0..4; op 4 is the condition value the branch exit uses
	none := model.NoIndex
	tests := []struct {
		name    string
		kind    []model.PredKind
		subject []uint32
		other   []uint32
		child   []uint32
		kids    model.Span // root's children
		want    []uint32   // the ops the branch block's rows reach
		iter    bool       // the rows carry guardIterTest
	}{
		{name: "compare against a constant: the subject only", kind: []model.PredKind{model.PredCompare},
			subject: []uint32{1}, other: []uint32{none}, want: []uint32{1}},
		{name: "compare two values: both", kind: []model.PredKind{model.PredCompare},
			subject: []uint32{1}, other: []uint32{2}, want: []uint32{1, 2}},
		{name: "and: each child's subject", kind: []model.PredKind{model.PredAnd, model.PredIsNil, model.PredTruth},
			subject: []uint32{none, 1, 3}, other: []uint32{none, none, none}, child: []uint32{1, 2}, kids: model.Span{Off: 0, N: 2},
			want: []uint32{1, 3}},
		{name: "untyped: the condition value", kind: []model.PredKind{model.PredUntyped},
			subject: []uint32{none}, other: []uint32{none}, want: []uint32{4}},
		{name: "an unknown kind naming nothing: the condition value", kind: []model.PredKind{model.PredKind(250)},
			subject: []uint32{none}, other: []uint32{none}, want: []uint32{4}},
		{name: "a range loop's own test: its subject, marked", kind: []model.PredKind{model.PredIterMore},
			subject: []uint32{1}, other: []uint32{none}, want: []uint32{1}, iter: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := len(tt.kind)
			children := make([]model.Span, n)
			children[0] = tt.kids
			f := &fnInfo{
				b: &model.Body{Blocks: model.Blocks{Exit: []model.ExitKind{model.ExitBranch}, Args: []model.Span{{Off: 0, N: 1}}},
					Operands: []model.Operand{4}},
				d: &model.Derived{Preds: model.PredTable{Root: []uint32{0}, Kind: tt.kind, Subject: tt.subject, Other: tt.other,
					Children: children, Child: tt.child}},
			}
			f.off[0], f.off[1] = 0, 100
			var got []uint32
			for _, r := range guardSubjectRows(nil, f, nops) {
				require.Equal(t, uint32(100), r.from, "rows leave the branch block")
				require.Equal(t, FamGuardSubject, r.fam)
				require.Equal(t, tt.iter, r.aux == guardIterTest)
				got = append(got, r.to)
			}
			require.Equal(t, tt.want, got)
		})
	}
}
