package rust

import (
	"errors"
	"regexp"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// threadLocalStatic recognises the statics a thread_local! token tree declares, for the header's name table
// (the token tree is not parsed there): `[pub[(…)]] static NAME:`.
var threadLocalStatic = regexp.MustCompile(`(?:^|[;}\s])((?:pub(?:\s*\([^)]*\))?\s+)?)static\s+([A-Za-z_][A-Za-z0-9_]*)\s*:`)

// threadLocalNames are the statics a thread_local! invocation's token text declares, with their visibility.
func threadLocalNames(tokens string) [][2]string {
	var out [][2]string
	for _, m := range threadLocalStatic.FindAllStringSubmatch(tokens, -1) {
		out = append(out, [2]string{m[2], m[1]})
	}
	return out
}

// threadLocal writes the statics of a thread_local! invocation (R10 row 381): each a static of std's
// thread::LocalKey<T>, read-only (its value is reached through the key's with/set/get). Its initialiser runs
// lazily, on a thread's first access: it is not an initialiser of the file (not built in this stage).
func (fw *fragWriter) threadLocal(n treesitter.Node, ic itemCtx) {
	var tt treesitter.Node
	found := false
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == "token_tree" {
			tt, found = c, true
		}
	}
	if !found {
		return
	}
	s, e := int(tt.Start())+1, int(tt.End())-1
	tr, err := reparseItems(fw.ctx, fw.p.lang.grammar, fw.fe.scratch(), fw.src, s, e)
	if err != nil {
		fw.err = errors.Join(fw.err, err)
		return
	}
	defer func() { fw.err = errors.Join(fw.err, tr.Close()) }()
	tc := tctx{mod: ic.mod}
	root := tr.Root()
	for i := range root.NamedChildCount() {
		c, ok := root.NamedChild(i)
		if !ok || fw.w.kind(c) != "static_item" {
			continue
		}
		q := fw.mod(ic, c)
		t := fw.typer.fieldType(c, "type", tc)
		key := translate.SymSpec{Kind: model.SymType, Pkg: "std", Name: "thread::LocalKey"}
		if e, ok := pick(fw.t.resolve(ic.mod, []string{"std", "thread", "LocalKey"}, nsType, false).entries); ok {
			key.Pkg, key.Name = e.crate, e.path // its declaration, through std's shapes
		}
		kt := &rt{kind: model.TypeInstance, sym: &key, mems: []rmem{{kind: model.MemberTypeArg, t: t}}}
		fw.env.vars[q] = varSig{t: kt, kind: model.SymGlobal}
		ds := fw.spec(model.DeclVariable, uint8(model.VariableGlobal), q, "", "", fw.itemCond(ic), 0, fw.site(c))
		ds.Type, ds.Flags = intern(kt, fw.fb), pubFlags(fw.w.visibility(c), fw.vis.items[q])|model.DeclReadOnly
		d := fw.fb.AddDecl(ds)
		fw.notes(d, ic.notes)
	}
}
