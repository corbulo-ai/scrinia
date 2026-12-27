package featureset

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// chain is a module with n features, each of which turns the next one on, and default the first.
func chain(n int) *model.FeatureLinks {
	t := &model.FeatureLinks{}
	add := func(feature, on model.StrIx, to uint32) {
		t.Module, t.To, t.Feature, t.On = append(t.Module, 0), append(t.To, to), append(t.Feature, feature), append(t.On, on)
		t.With, t.Unit, t.As = append(t.With, model.NoStr), append(t.Unit, model.NoStr), append(t.As, model.NoStr)
		t.Host, t.Tests, t.Line = append(t.Host, 0), append(t.Tests, 0), append(t.Line, 1)
		t.Compl, t.Reason = append(t.Compl, model.CompletenessExact), append(t.Reason, model.ReasonInvalid)
	}
	for i := range n {
		f := model.StrIx(i)
		add(f, model.NoStr, model.NoIndex)
		if i+1 < n {
			add(f, f+1, 0)
		}
	}
	return t
}

// TestBuildCost: the cost of a build follows the rows of what it turns on, not their number times that of the features.
func TestBuildCost(t *testing.T) {
	name := func(x model.StrIx) string {
		switch x {
		case model.NoStr:
			return ""
		case 0:
			return model.UsualFeature
		}
		return fmt.Sprintf("f%d", x)
	}
	cost := func(n int) int {
		b, ok := Read(chain(n), name).Of(Ask{Modules: []uint32{0}, Current: model.NoIndex}, func(uint32) string { return "a" })
		require.True(t, ok)
		require.Len(t, b.Parts([]uint32{0}, false), n+1, "the module and each of its features")
		return b.looked
	}
	small, large := cost(200), cost(1600)
	require.Greater(t, small, 0)
	require.LessOrEqual(t, large, small*10, "eight times the rows: %d looked at, then %d", small, large)
}

// TestUnder: what a condition comes to where a part of it is not known.
func TestUnder(t *testing.T) {
	has := func(f string) State { return map[string]State{"on": On, "maybe": Maybe}[f] }
	in, out, unknown := model.InBuildIn, model.InBuildOut, model.InBuildUnknown
	for atom, want := range map[string]model.InBuild{`feature="on"`: in, `feature = "on"`: in, `feature="off"`: out, `feature="maybe"`: unknown, "test": out, "unix": unknown, `target_os="linux"`: unknown} {
		require.Equal(t, want, Under(model.CondAtom, atom, nil, has), atom)
	}
	require.Equal(t, out, Under(model.CondAnd, "", []model.InBuild{unknown, out}, has))
	require.Equal(t, unknown, Under(model.CondAnd, "", []model.InBuild{in, unknown}, has))
	require.Equal(t, in, Under(model.CondOr, "", []model.InBuild{unknown, in}, has))
	require.Equal(t, unknown, Under(model.CondOr, "", []model.InBuild{unknown, out}, has))
	require.Equal(t, unknown, Under(model.CondNot, "", []model.InBuild{unknown}, has))
	require.Equal(t, out, Under(model.CondNot, "", []model.InBuild{in}, has))
	require.Equal(t, unknown, Under(model.CondInvalid, "", nil, has))
}
