package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRestPatternWithNoOtherMember: ({ ...props }) excludes no member, so the rest copies every member (CopyAll);
// it failed body validation as an Except copy with nothing excluded (netpulse's shadcn components: 55 callables).
// A rest beside a named member still excludes it. A rest beside a computed key only ({ [k]: x, ...rest }) names no
// member it excludes: every member, open (DynamicName: the member k names at run time is left out); it failed as an
// Except copy with nothing excluded (undici's client.js).
func TestRestPatternWithNoOtherMember(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler"}}`,
		"a.ts": `export function all({ ...props }: { a: number; b: string }) { return props }
export function some({ a, ...rest }: { a: number; b: string }) { return [a, rest] }
export function computed(o: Record<string, number>, k: string) { const { [k]: x, ...rest } = o; return [x, rest] }
`}, decodeCounts)
	require.Empty(t, tr.Errs)
	forms := map[string][]model.CopyForm{}
	why := map[string][]model.Reason{}
	for name, b := range tr.Bodies {
		for i, k := range b.Ops.Kind {
			if k == model.OpCopyMembers {
				forms[name] = append(forms[name], model.CopyForm(b.Ops.Sub[i]))
				why[name] = append(why[name], b.Ops.Prov[i].Why)
			}
		}
	}
	var all, some, computed []model.CopyForm
	var computedWhy []model.Reason
	for name, fs := range forms {
		switch {
		case len(name) >= 3 && name[len(name)-3:] == "all":
			all = fs
		case len(name) >= 4 && name[len(name)-4:] == "some":
			some = fs
		case len(name) >= 8 && name[len(name)-8:] == "computed":
			computed, computedWhy = fs, why[name]
		}
	}
	require.Equal(t, []model.CopyForm{model.CopyAll}, all)
	require.Equal(t, []model.CopyForm{model.CopyExcept}, some)
	require.Equal(t, []model.CopyForm{model.CopyAll}, computed)
	require.Equal(t, []model.Reason{model.ReasonDynamicName}, computedWhy)
}
