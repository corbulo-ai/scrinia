package typescript

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestReadPackageJSON_errorIsDeterministic: a package.json with two mistyped fields ("name": 1, "main": 2) keeps
// one error, and its text feeds the misconfigured outcome's detail, the unit keys and the run-cache record, so it
// must be the same on every read of the same bytes.
func TestReadPackageJSON_errorIsDeterministic(t *testing.T) {
	b := []byte(`{"name": 1, "type": true, "main": 2, "tsconfig": 3}`)
	first := readPackageJSON("package.json", b).err
	require.NotEmpty(t, first)
	for range 200 {
		require.Equal(t, first, readPackageJSON("package.json", b).err)
	}
}

// TestVerifyBodyFixtures runs the verify-* body fixtures one callable per subtest, so every callable's answer is
// reported (TestBodyFixtures stops a fixture at its first failing callable).
func TestVerifyBodyFixtures(t *testing.T) {
	for _, f := range loadBodyFixtures(t) {
		if !strings.HasPrefix(f.name, "verify-") {
			continue
		}
		for name, want := range f.want {
			t.Run(f.name+"/"+name, func(t *testing.T) {
				b, ok := f.tr.Bodies[name]
				require.True(t, ok, "no body %s", name)
				o := f.tr.Origin[name]
				facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(f.files[o.Path])), o.Start, b)
				require.NoError(t, err)
				require.Empty(t, fx.Check(strings.Split(want, "\n"), nil, facts, anchors))
			})
		}
	}
}

// TestVerifyDeclFixtures runs the verify-* declaration fixtures one want section per subtest.
func TestVerifyDeclFixtures(t *testing.T) {
	for _, d := range loadDeclFixtures(t) {
		if !strings.HasPrefix(d.name, "verify-") {
			continue
		}
		for what, want := range d.want {
			t.Run(d.name+"/"+what, func(t *testing.T) {
				require.Empty(t, d.tr.Errs)
				require.Equal(t, want, renderDecl(t, d, what))
			})
		}
	}
}

// TestVerifyConstructorReturnValue: in verify-constructor-return.txtar, C's constructor ends `return inst;`. The
// value of new C() is then inst (ECMA-262 [[Construct]]), so that return exit must carry inst as its value.
func TestVerifyConstructorReturnValue(t *testing.T) {
	for _, f := range loadBodyFixtures(t) {
		if f.name != "verify-constructor-return.txtar" {
			continue
		}
		b, ok := f.tr.Bodies["C.constructor"]
		require.True(t, ok)
		o := f.tr.Origin["C.constructor"]
		src := f.files[o.Path]
		found := false
		for i, k := range b.Blocks.Exit {
			s := b.Blocks.Site[i]
			if k != model.ExitReturn || src[o.Start+s.Start:o.Start+s.End] != "return inst;" {
				continue
			}
			found = true
			require.Equal(t, uint32(1), b.Blocks.Args[i].N, "return inst; carries no value")
		}
		require.True(t, found, "no return exit at `return inst;`")
		return
	}
	t.Fatal("fixture verify-constructor-return.txtar not loaded")
}
