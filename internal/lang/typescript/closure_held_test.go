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

// opsOf are the op kinds of body b, each that names a local with its name.
func opsOf(b *model.Body) []string {
	var out []string
	for i, k := range b.Ops.Kind {
		s := k.String()
		if k == model.OpDefine || k == model.OpAssign || k == model.OpUse { // their operand A is a local
			s += " " + b.Strings.At(b.Locals.Name[b.Ops.A[i]])
		}
		out = append(out, s)
	}
	return out
}

// TestSyntaxGap_closures (vercel/eve, execution/core/core-step.ts): a statement with a syntax error in it declares its names all
// the same, so no closure holds a local that nothing declares; and an error in the code of a function made in the statement is
// that function's gap, not the statement's. Before, runCoreStep's const execute = async () => { … }, 580 lines with one form in
// them the grammar did not know, was one unread statement, the closure that is handed execute held a local without a
// declaration, and derive refused the whole file's calls.
func TestSyntaxGap_closures(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	bodies := func(src string) map[string]*model.Body {
		tr := langtest.Translate(t, l, map[string]string{"package.json": `{"name": "a"}`, "a.ts": src}, decodeCounts)
		require.Empty(t, tr.Errs, src)
		for name, b := range tr.Bodies {
			require.Empty(t, heldUndeclared(b), "%s in %s", name, src)
		}
		return tr.Bodies
	}
	bs := bodies(`export function f(h) { const run = () => { const y = h ? ? 1; return () => y; }; run(); return g(() => keep(run)); }`)
	require.Equal(t, []string{"Param", "Closure", "Define run", "Use run", "Call", "FuncRef", "Closure", "Call"}, opsOf(bs["f"])[:8])
	require.Empty(t, bs["f"].Opaques.Kind, "the gap is run's")
	require.Equal(t, []string{"OpaqueStmt", "OpaqueValue", "Define y", "Closure"}, opsOf(bs["f.run"])[1:5])

	bs = bodies(`export function f(h) { var v = ) 2; const { a, b: [c] } = ] h; enum E { ) }; for (const q of h) { let z = ) q; g(() => z); } return () => [a, c, v, E]; }`)
	require.NotEmpty(t, bs["f"].Opaques.Kind)
	for _, name := range []string{"Assign v", "Define z"} {
		require.Contains(t, opsOf(bs["f"]), name)
	}
	bs = bodies(`export let x = ) h; export function f() { return () => x; }`)
	require.Contains(t, opsOf(bs["init:a.ts"]), "GlobalWrite", "a module's variable is written a value nobody knows, never none")
}

// TestSyntaxGap_skippedText: text that the parser skipped between or in the statements of a body is a gap of the body where it
// lies, when it names something: a() b() calls b too.
func TestSyntaxGap_skippedText(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	for src, want := range map[string]string{
		"export function f() { a() b() }":                                       "b()",
		"export const o = { f() { a() b(); c() } }":                             "b()",
		"export function f(x) { if (x y) { a() } }":                             "y",
		"export function f() { a(); } ) foo bar();":                             "", // the module's own
		"export function f() { a(); ) c(); }":                                   "", // a stray ) names nothing
		"export function f() { const g = () => { a() b() }; return g; }":        "", // g's own
		"export class K { f() { a(); } }":                                       "",
		"export function f(x) { try { a() } catch (e x) { b() } }":              "x",
		"export function f(x) { switch (x) { case 1: { a() b() } } return 1; }": "b()",
	} {
		tr := langtest.Translate(t, l, map[string]string{"package.json": `{"name": "a"}`, "a.ts": src}, decodeCounts)
		require.Empty(t, tr.Errs, src)
		var b *model.Body
		for _, name := range []string{"f", "o.f", "K.f"} {
			if tr.Bodies[name] != nil {
				b = tr.Bodies[name]
			}
		}
		require.NotNil(t, b, src)
		if want == "" {
			require.Empty(t, b.Opaques.Kind, src)
			continue
		}
		require.Equal(t, []model.Reason{model.ReasonParseRecovery}, b.Opaques.Reason, src)
		require.Contains(t, opsOf(b), "OpaqueStmt", src)
	}
}

// TestImportTypeForms: an import type is the element of an array and the operand of keyof, as any other type is.
func TestImportTypeForms(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	for _, ty := range []string{`import("ai").M[]`, `readonly import("ai").M[]`, `readonly import("ai").M[][]`, `keyof import("ai").M`,
		`Promise<import("ai").M[]>`, `import("ai").M["k"][]`, `import("ai").M | import("b").N[]`} {
		tr := langtest.Translate(t, l, map[string]string{"package.json": `{"name": "a"}`, "a.ts": "export let x: " + ty + " = h;\nexport const f = (m?: " + ty + ") => m;\n"}, decodeCounts)
		require.Empty(t, tr.Errs, ty)
		for _, f := range tr.Files {
			require.Empty(t, f.Opaques.Kind, ty)
		}
		require.Contains(t, opsOf(tr.Bodies["init:a.ts"]), "GlobalWrite", ty)
	}
}

// TestTypeofKeywordNamed: a variable whose name is a keyword elsewhere is read under typeof in parentheses, and the function
// around it keeps its body. Next.js' router (router-utils/filesystem.ts) lost 800 lines to (typeof type)[].
func TestTypeofKeywordNamed(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	for _, v := range []string{"kind", "type", "module", "object", "string", "number", "get", "set", "async", "static", "declare", "public", "namespace", "using"} {
		for _, dialect := range []string{"a.ts", "a.tsx"} {
			src := "export function f(" + v + ": string) {\n  const s = (\n    ['a', 'b'] as (typeof " + v + ")[]\n  ).includes(" + v + ")\n  return s\n}\n"
			tr := langtest.Translate(t, l, map[string]string{"package.json": `{"name": "a"}`, dialect: src}, decodeCounts)
			require.Empty(t, tr.Errs, v)
			require.Contains(t, opsOf(tr.Bodies["f"]), "Call", v)
			for _, f := range tr.Files {
				require.Empty(t, f.Opaques.Kind, v)
			}
		}
	}
}
