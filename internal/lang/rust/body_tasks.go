package rust

import (
	"crypto/sha256"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// taskKind is what a callable with a body is.
type taskKind uint8

const (
	taskFn      taskKind = iota + 1 // a function or method
	taskClosure                     // a closure or async block
	taskInit                        // the file's initialisers: consts', statics' and discriminants' expressions
)

// bodyTask is one callable with a body, as the declaration walk declared it: its Callables row, its name in the
// unit, the span of its syntax, and what its body is read in.
type bodyTask struct {
	row        uint32
	name       string
	line       uint32
	kind       taskKind
	start, end uint32
	tc         tctx
	result     *rt // a function's declared result (nil: ())
	parent     int // a closure's enclosing task (index in the file's tasks); -1 otherwise
	sym        translate.SymSpec
	inits      []initSrc // taskInit: the expressions, in source order
}

// initSrc is one initialiser of the file: a const's or static's value (its symbol), or a discriminant (no symbol).
type initSrc struct {
	start, end uint32
	node       treesitter.Node // the expression (its closures are the initialiser callable's)
	sym        *translate.SymSpec
	t          *rt
	tc         tctx
	blocks     *blockScope // the blocks around an item of a body, whose names its initialiser reads (nil: a module's)
}

// noteBody registers a callable's Callables row (its source hash as both its source and body key: the body reads
// the crate's declarations, whose digest keys its sub-unit) and its task, then declares the closures in its body.
func (fw *fragWriter) noteBody(d model.DeclIx, n, body treesitter.Node, name string, role model.CallableRole, kind taskKind,
	tc tctx, result *rt, parent int, key string, sym translate.SymSpec, c *cond) {
	h := sha256.Sum256([]byte(fw.w.text(n)))
	row := uint32(len(fw.fb.Fragment().Callables.Decl))
	fw.fb.AddCallable(d, fw.site(n).Start, h, h, role, fw.nesting(body))
	fw.tasks = append(fw.tasks, bodyTask{row: row, name: name, line: fw.w.line(n.Start()), kind: kind, start: n.Start(), end: n.End(),
		tc: tc, result: result, parent: parent, sym: sym})
	fw.noteItems(len(fw.tasks)-1, n)
	ord := new(uint32)
	if body.Start() == n.Start() && body.End() == n.End() { // an async block is its own body: only its contents
		fw.closures(body, d, len(fw.tasks)-1, name, key, tc, ord, c)
		return
	}
	// the body node itself may be a closure, async block or macro invocation (`|item| async move { … }`)
	fw.closuresAt(body, d, len(fw.tasks)-1, name, key, tc, ord, c)
}

// noteItems records the items under n, of task's body, that the index declares: the body's own first, then each
// expansion's as the walk expands it, a name's later ones told apart by their order.
func (fw *fragWriter) noteItems(task int, n treesitter.Node) {
	if fw.fe.items == nil {
		fw.fe.items, fw.itemNames = map[int]map[uint32]string{}, map[int]map[string]int{}
	}
	if fw.fe.items[task] == nil {
		fw.fe.items[task], fw.itemNames[task] = map[uint32]string{}, map[string]int{}
	}
	fw.w.addBodyItems(n, fw.fe.items[task], fw.itemNames[task])
}

// itemKindsInBody are the item nodes a body's closures are not looked for in (their own items, not declared here).
var itemKindsInBody = map[string]bool{"function_item": true, "impl_item": true, "trait_item": true, "mod_item": true,
	"struct_item": true, "enum_item": true, "union_item": true, "const_item": true, "static_item": true,
	"macro_definition": true, "foreign_mod_item": true, "type_item": true}

// closures declares the closures and async blocks of a body in source order: each a closure callable whose parent
// is the innermost enclosing callable, its ordinal among that parent's (from 1), named <parent>.closure<k>.
func (fw *fragWriter) closures(n treesitter.Node, parent model.DeclIx, task int, parentName, parentKey string, tc tctx, ord *uint32, c0 *cond) {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok {
			fw.closuresAt(c, parent, task, parentName, parentKey, tc, ord, c0)
		}
	}
}

// taskScope is the scope of the items of task k's body (bodyItemPath): its callable's name, told apart as the
// declarations' keys are when callables of one file share it (two impls a macro writes, each with the method
// <__StaticPath as AsRef<str>>.as_ref): the n-th task of the name in the file's order, from the second, is name#n.
// The declaration walk and the bodies read the same task list, so both name a scope alike.
func taskScope(tasks []bodyTask, k int) string {
	n := 0
	for i := 0; i <= k; i++ {
		if tasks[i].name == tasks[k].name {
			n++
		}
	}
	if n > 1 {
		return tasks[k].name + "#" + strconv.Itoa(n)
	}
	return tasks[k].name
}

// closuresAt declares the closures of one node of a body: the node itself when it is a closure or async block,
// else those its macro expansion or its children hold.
func (fw *fragWriter) closuresAt(c treesitter.Node, parent model.DeclIx, task int, parentName, parentKey string, tc tctx, ord *uint32, c0 *cond) {
	k := fw.w.kind(c)
	if itemKindsInBody[k] {
		leaf, named := fw.fe.items[task][c.Start()]
		if named || k == "impl_item" {
			// an item of the body: declared at the path <scope>::leaf (an impl: its items, under its type), its
			// names resolved from the module and the blocks around it (its bodies and initialisers are its own tasks)
			defer fw.enclosingBlocks(c, fw.tasks)()
			scope := taskScope(fw.tasks, task)
			declare := func() { fw.item(c, itemCtx{mod: tc.mod, cond: c0, scope: scope, leaf: leaf}) }
			if fw.fe.segAt(c.Start()) != nil {
				fw.expanded(declare)
			} else {
				declare()
			}
			if k == "enum_item" {
				// the enum's variants are paths under it (E::V) as a module's enum's are (crateTable.addFile)
				q := bodyItemPath(scope, leaf)
				for _, v := range fw.env.variants[q] {
					fw.t.add(q, v, entry{kind: eVariant, ns: nsType | nsValue, crate: fw.t.unitID, path: q + "::" + v, vis: visPub})
				}
			}
		}
		return
	}
	if k == "macro_invocation" {
		// a body's macro expands here, once: its closures are declared, and the body reads the same expansion
		if root, ok := fw.expandBody(c, tc.mod); ok {
			fw.noteItems(task, root)
			fw.closures(root, parent, task, parentName, parentKey, tc, ord, c0)
			return
		}
	}
	if k != "closure_expression" && k != "async_block" {
		fw.closures(c, parent, task, parentName, parentKey, tc, ord, c0)
		return
	}
	*ord++
	name := parentName + ".closure" + strconv.Itoa(int(*ord))
	ds := fw.spec(model.DeclCallable, uint8(model.CallableClosure), "", "", parentKey, c0, *ord, fw.site(c))
	ds.Parent, ds.Flags = parent, model.DeclHasBody
	if k == "async_block" || fw.hasToken(c, "async") {
		ds.Flags |= model.DeclAsync | model.DeclGenerator // a coroutine, as an async fn is (decl_fn.go)
	}
	d := fw.fb.AddDecl(ds)
	body := c
	if b, ok := fw.child(c, "body"); ok {
		body = b
	}
	fw.noteBody(d, c, body, name, model.RoleNone, taskClosure, tc, nil, task, parentKey+"#"+strconv.Itoa(int(*ord)),
		translate.SymSpec{Kind: model.SymFunction, Pkg: fw.u.id, Recv: parentKey, Ord: *ord}, c0)
}

// hasToken reports an anonymous child token with the text.
func (ty *typer) hasToken(n treesitter.Node, text string) bool {
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok && !c.IsNamed() && ty.w.text(c) == text {
			return true
		}
	}
	return false
}

// initCallable declares the file's initialiser callable (role Init) when the file has consts, statics or
// discriminant expressions: its body evaluates each in source order.
func (fw *fragWriter) initCallable(path string) {
	if len(fw.inits) == 0 {
		return
	}
	ds := fw.spec(model.DeclCallable, uint8(model.CallablePackageInit), "", "", "<init>"+path, nil, 0, model.Site{})
	ds.Flags = model.DeclHasBody
	d := fw.fb.AddDecl(ds)
	row := uint32(len(fw.fb.Fragment().Callables.Decl))
	var h [32]byte
	for _, in := range fw.inits {
		x := sha256.Sum256(append(h[:], fw.src[in.start:in.end]...))
		h = x
	}
	fw.fb.AddCallable(d, 0, h, h, model.RoleInit, 0)
	fw.tasks = append(fw.tasks, bodyTask{row: row, name: "init:" + path, line: 1, kind: taskInit, parent: -1, inits: fw.inits})
	// the closures of the initialisers (static T: Lazy<…> = Lazy::new(|| …)) are the initialiser's, in source order
	ord, task := new(uint32), len(fw.tasks)-1
	for _, in := range fw.inits {
		fw.closuresAt(in.node, d, task, "init:"+path, "<init>"+path, in.tc, ord, nil)
	}
}
