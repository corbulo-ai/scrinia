package typescript

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// heldUndeclared lists every local a closure of b holds that no op of b declares or names: derive across refuses
// such a body (derive/across/invariants.go heldLocals), its storage has no object.
func heldUndeclared(b *model.Body) []string {
	// the ops that declare (Param, CaptureIn, Define) or name (Assign, Use, AddrLocal) the local of operand A
	naming := map[model.OpKind]bool{model.OpParam: true, model.OpCaptureIn: true, model.OpDefine: true,
		model.OpAssign: true, model.OpUse: true, model.OpAddrLocal: true}
	named := map[model.LocalIx]bool{}
	for i, k := range b.Ops.Kind {
		if naming[k] {
			named[model.LocalIx(b.Ops.A[i])] = true
		}
	}
	var out []string
	for i := range b.Ops.Kind {
		c, ok := b.AsClosure(model.OpIx(i))
		if !ok {
			continue
		}
		for _, l := range c.Captures() {
			if !named[l] {
				out = append(out, fmt.Sprintf("op %d holds %s", i, b.Strings.At(b.Locals.Name[l])))
			}
		}
	}
	return out
}

// TestUMDFactoryExportDeclaredOnce (d3-tip 0.8.0-alpha.1): the function a UMD wrapper's factory returns is
// the module's value (module.exports = factory(…)). It is one function of the source, declared once, where the
// factory states it, under the export's name. Before, the export was declared a second time at the assignment
// inside the wrapper: the function, and every function in it, had two callables; the one translated as the export
// was not the owner of its scope, so its function declarations were never created (hoist) and a closure held
// helper, which no op of the body declared ("the closure of op 5 holds local 1, which no op of the body declares
// or names").
func TestUMDFactoryExportDeclaredOnce(t *testing.T) {
	const src = `;(function(root, factory) {
  if (typeof module === 'object' && module.exports) {
    module.exports = factory()
  } else {
    root.tip = factory()
  }
}(this, function() {
  return function() {
    function helper() { return 1 }
    var tip = {}
    tip.show = function() { return helper() }
    return tip
  }
}))
`
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{"package.json": `{"name": "a"}`, "a.js": src}, decodeCounts)
	require.Empty(t, tr.Errs)
	var names []string
	for name, b := range tr.Bodies {
		names = append(names, name)
		require.Empty(t, heldUndeclared(b), name)
	}
	sort.Strings(names)
	require.Equal(t, []string{"init:a.js", "init:a.js.func1", "init:a.js.func2", "init:a.js.func2.export=",
		"init:a.js.func2.export=.func5", "init:a.js.func2.export=.helper"}, names,
		"each function of the source is one callable; the factory's result is the export, inside the factory")
}
