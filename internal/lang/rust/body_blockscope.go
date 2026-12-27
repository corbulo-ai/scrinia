package rust

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// blockScope is the names one block's items and use declarations bind (Reference, "Block expressions" and "Items":
// an item or use declared in a block is in scope in the whole block, before and after it, and shadows the enclosing
// module's names, as an anonymous module whose parent is the enclosing scope). up is the enclosing block's.
// The items the index declares (bodyItemKinds) resolve to their declarations; a path naming any other item of a
// block (a module, a macro) is Open (UnsupportedConstruct), never the module's item of the same name.
type blockScope struct {
	up    *blockScope
	uses  map[string][]string // a use leaf's bound name (its `as` name, else its last segment) -> its path
	globs [][]string          // the paths of the block's glob uses (`use a::*`)
	anon  [][]string          // the paths of the block's `use a::B as _`: each binds no name and brings its trait into scope
	// traits are the traits its uses and globs bring into scope (blockTrait; nil until asked)
	traits map[string]bool
	items  map[string]ns // an item declared in the block: the namespaces its name takes
	// declared are the block's items the index declares (fileExp.items), by name: their kind and path leaf; scope
	// is the name of the callable whose body holds the block (the items' paths are scope::leaf, bodyItemPath)
	declared map[string]bodyItem
	scope    string
}

// bodyItem is an item of a body the index declares: its entry kind, namespaces and the last segment of its path.
type bodyItem struct {
	kind entryKind
	ns   ns
	leaf string
}

// enclosingBlocks puts in scope, outermost first, the blocks of the bodies around node n (an item declared in a
// body, or a callable whose body is read): an item a block declares is in scope in the items nested in the block
// too (Reference, "Items"), so a method of an impl in a body names the body's struct. tasks name the callables
// whose bodies hold the blocks. The returned func restores the scope as it was.
func (ty *typer) enclosingBlocks(n treesitter.Node, tasks []bodyTask) func() {
	blocks, scope, at := ty.blocks, ty.itemScope, ty.itemsAt
	ty.openAround(span{n.Start(), n.End()}, n.Kind(), tasks)
	return func() { ty.blocks, ty.itemScope, ty.itemsAt = blocks, scope, at }
}

// openAround opens the blocks around the node of kind k at at. A node of an expansion is in the expansion's blocks,
// and an expansion in a body is in the blocks around its invocation (Reference, "Hygiene": items are not hygienic).
func (ty *typer) openAround(at span, k treesitter.Kind, tasks []bodyTask) {
	cur := ty.w.t.Root()
	if s := ty.w.fe.segAt(at.start); s != nil {
		if s.at != (span{}) {
			ty.openAround(s.at, 0, tasks)
		}
		cur = ty.w.segRoots[s]
	}
	for {
		next, found := treesitter.Node{}, false
		for i := range cur.NamedChildCount() {
			if c, ok := cur.NamedChild(i); ok && c.Start() <= at.start && at.end <= c.End() {
				next, found = c, true
				break
			}
		}
		if !found || next.Start() == at.start && next.End() == at.end && (k == 0 || next.Kind() == k) {
			return
		}
		for i, tk := range tasks {
			if tk.kind != taskInit && tk.start == next.Start() && tk.end == next.End() {
				ty.itemScope, ty.itemsAt = taskScope(tasks, i), ty.w.fe.items[i]
			}
		}
		if ty.w.kind(next) == "block" {
			ty.openBlock(next)
		}
		cur = next
	}
}

// useAt is one use declaration of a block a body path is followed through: its bound name, or a glob's path.
type useAt struct {
	block *blockScope
	name  string
}

// useWalk is one body path's resolution through its blocks' uses: the resolutions it made (done), each made once —
// a use's target and the path continuing from it, and each namespace a name is asked in, resolve the same names
// again, so a chain of uses would otherwise be resolved once per path through it — and the uses it met again
// (cycles). A resolution during which a use was met again depends on the uses it was reached through and is not
// kept.
type useWalk struct {
	done   map[useQuery]resolved
	cycles int
}

// useQuery is one resolution of a useWalk: path in namespaces n from block, skip's globs not searched.
type useQuery struct {
	block, skip *blockScope
	mod, path   string
	n           ns
}

// itemNamespaces are the namespaces the name of each item kind a body may declare takes (Reference, "Names",
// "Namespaces"): a struct's name is a value too (a tuple or unit struct's constructor).
var itemNamespaces = map[string]ns{"function_item": nsValue, "const_item": nsValue, "static_item": nsValue,
	"struct_item": nsType | nsValue, "enum_item": nsType, "union_item": nsType, "trait_item": nsType, "mod_item": nsType,
	"type_item": nsType, "macro_definition": nsMacro, "extern_crate_declaration": nsType, "function_signature_item": nsValue}

// openBlock reads the names a block's items and use declarations bind and puts them in scope until closeBlock;
// opened reports a scope was pushed (a block declaring none pushes nothing).
func (ty *typer) openBlock(n treesitter.Node) (opened bool) {
	var s *blockScope
	scope := func() *blockScope {
		if s == nil {
			s = &blockScope{up: ty.blocks, uses: map[string][]string{}, items: map[string]ns{}, declared: map[string]bodyItem{},
				scope: ty.itemScope}
		}
		return s
	}
	item := func(c treesitter.Node, k string) {
		nm, ok := c.Field(ty.w.f.alias) // extern crate a as b binds b
		if !ok || k != "extern_crate_declaration" {
			nm, ok = c.Field(ty.w.f.name)
		}
		if ok {
			scope().items[ty.w.text(nm)] |= itemNamespaces[k]
			if leaf, declared := ty.itemsAt[c.Start()]; declared && bodyItemKinds[k] != 0 {
				scope().declared[ty.w.text(nm)] = bodyItem{kind: bodyItemKinds[k], ns: itemNamespaces[k], leaf: leaf}
			}
		}
	}
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if !ok || c.IsError() || c.IsMissing() {
			continue
		}
		switch k := ty.w.kind(c); {
		case k == "use_declaration":
			arg, ok := c.Field(ty.w.f.argument)
			if !ok {
				continue
			}
			ty.w.useTree(arg, nil, false, func(_ treesitter.Node, path []string, alias string, glob bool) {
				switch {
				case glob:
					scope().globs = append(scope().globs, path)
				case len(path) == 0:
				case alias == "_":
					scope().anon = append(scope().anon, path)
				case alias != "":
					scope().uses[alias] = path
				default:
					scope().uses[path[len(path)-1]] = path
				}
			})
		case k == "foreign_mod_item":
			if body, ok := c.Field(ty.w.f.body); ok {
				for j := range body.NamedChildCount() {
					if d, ok := body.NamedChild(j); ok {
						if dk := ty.w.kind(d); itemNamespaces[dk] != 0 {
							item(d, dk)
						}
					}
				}
			}
		case itemNamespaces[k] != 0:
			item(c, k)
		}
	}
	if s == nil {
		return false
	}
	ty.blocks = s
	return true
}

// closeBlock ends the scope openBlock pushed.
func (ty *typer) closeBlock(opened bool) {
	if opened {
		ty.blocks = ty.blocks.up
	}
}

// resolvePath resolves a path written in a body in the namespaces n (of its last segment): its first name in the
// enclosing blocks' items and uses first, innermost out, then in the module (crateTable.resolve).
func (ty *typer) resolvePath(tc tctx, segs []string, n ns) resolved {
	return ty.resolveFrom(ty.blocks, tc.mod, segs, n, &useWalk{}, nil, nil)
}

// resolveFrom resolves segs from block b outward; the globs of skip are not searched (an import's own path is
// resolved without the block's glob imports: a glob cannot supply the root of an import of its block here). on are
// the use declarations the path is being followed through: a chain of uses is followed as long as the code writes
// it, and a use met again on it is a cycle rustc refuses (E0432), TypeCheckError.
func (ty *typer) resolveFrom(b *blockScope, mod string, segs []string, n ns, w *useWalk, on []useAt, skip *blockScope) resolved {
	if b == nil || len(segs) == 0 || !blockNameable(segs[0]) {
		return ty.t.resolve(mod, segs, n, false)
	}
	q := useQuery{block: b, skip: skip, mod: mod, path: strings.Join(segs, "::"), n: n}
	if r, ok := w.done[q]; ok {
		return r
	}
	cycles := w.cycles
	r := ty.resolveIn(b, mod, segs, n, w, on, skip)
	if w.cycles == cycles {
		if w.done == nil {
			w.done = map[useQuery]resolved{}
		}
		w.done[q] = r
	}
	return r
}

// resolveIn is resolveFrom's resolution of segs, in a block.
func (ty *typer) resolveIn(b *blockScope, mod string, segs []string, n ns, w *useWalk, on []useAt, skip *blockScope) resolved {
	if len(segs) == 1 && n != nsType && n != nsValue && n != nsMacro {
		// one name asked in several namespaces is looked up in each: a block may bind it in one and the module in
		// another (`use a::Point;` of a struct with named fields, beside the module's function Point)
		var out resolved
		for _, one := range []ns{nsType, nsValue, nsMacro} {
			if n&one == 0 {
				continue
			}
			r := ty.resolveFrom(b, mod, segs, one, w, on, skip)
			out.entries = append(out.entries, r.entries...)
			if out.reason == model.ReasonInvalid || out.reason == model.ReasonTypeCheckError && r.reason != model.ReasonInvalid {
				out.reason = r.reason // a namespace that names nothing says least of why
			}
		}
		if len(out.entries) > 0 {
			out.reason = model.ReasonInvalid
		}
		return out
	}
	name := segs[0]
	look := n
	if len(segs) > 1 {
		look = nsType
	}
	for s := b; s != nil; s = s.up {
		if s.items[name]&look != 0 {
			if it, ok := s.declared[name]; ok {
				// an item of the body the index declares: its path is scope::leaf; the rest of the path continues from
				// it as from a module's item (a type's associated items, an enum's variants)
				e := entry{kind: it.kind, ns: it.ns, crate: ty.unitID, path: bodyItemPath(s.scope, it.leaf), vis: visPrivate, from: mod}
				if len(segs) == 1 {
					return resolved{entries: []entry{e}}
				}
				return ty.t.walk(mod, []entry{e}, segs[1:], n)
			}
			return resolved{reason: model.ReasonUnsupportedConstruct}
		}
		if path, ok := s.uses[name]; ok {
			// the use binds the name in the namespaces its target takes; in the others the name is the enclosing
			// scope's (`use a::Foo;` of a struct with named fields leaves a value Foo outside to be found)
			at := useAt{block: s, name: name}
			if slices.Contains(on, at) {
				w.cycles++
				return resolved{reason: model.ReasonTypeCheckError}
			}
			through := append(slices.Clip(on), at)
			target := ty.resolveFrom(s, mod, path, nsAll, w, through, s)
			if len(target.entries) == 0 {
				if target.reason == model.ReasonInvalid {
					target.reason = model.ReasonTypeCheckError
				}
				return resolved{reason: target.reason}
			}
			if takes(target.entries, look) {
				return ty.resolveFrom(s, mod, append(slices.Clone(path), segs[1:]...), n, w, through, s)
			}
		}
		if s == skip {
			continue
		}
		for _, g := range s.globs {
			at := useAt{block: s, name: strings.Join(g, "::") + "::*"}
			if slices.Contains(on, at) {
				w.cycles++
				return resolved{reason: model.ReasonTypeCheckError}
			}
			through := append(slices.Clip(on), at)
			m := ty.resolveFrom(s, mod, g, nsType, w, through, s)
			e, ok := pick(m.entries)
			switch {
			case !ok:
				// the glob's module is not known: the name may be one of its members
				if m.reason == model.ReasonInvalid {
					m.reason = model.ReasonTypeCheckError
				}
				return resolved{reason: m.reason}
			case e.external:
				return resolved{reason: model.ReasonMissingDependency}
			}
			for _, x := range ty.t.members(e, name, look) {
				if x.crate != ty.t.unitID || visibleFrom(x, mod) {
					return ty.resolveFrom(s, mod, append(slices.Clone(g), segs...), n, w, through, s)
				}
			}
			if ty.t.macroContainer(e) {
				return resolved{reason: model.ReasonUnexpandedMacro}
			}
		}
	}
	return ty.t.resolve(mod, segs, n, false)
}

// blockNameable reports a path's first segment is a name a block may bind (not a path root keyword).
func blockNameable(first string) bool {
	switch first {
	case "", "crate", "$crate", "self", "super", "Self":
		return false
	}
	_, isCrateToken := crateOfToken(first)
	return !isCrateToken
}

// takes reports one of the entries takes a namespace of n, or is another crate's item named by path alone (its
// namespaces unknown).
func takes(es []entry, n ns) bool {
	for _, e := range es {
		if e.ns&n != 0 || e.external {
			return true
		}
	}
	return false
}

// blockTrait reports the trait of key is one a block in scope declares or imports: in scope for method calls in the
// block (Reference, "Method call expressions": traits in scope), as a module's own and imported traits are in the
// module mod.
func (ty *typer) blockTrait(mod, key string) bool {
	for s := ty.blocks; s != nil; s = s.up {
		for _, it := range s.declared {
			if it.kind == eTrait && (traitID{ty.unitID, bodyItemPath(s.scope, it.leaf)}).key() == key {
				return true
			}
		}
		if ty.importedTraits(s, mod)[key] {
			return true
		}
	}
	return false
}

// importedTraits are the traits (traitID keys) the use declarations of block s in module mod bring into scope.
func (ty *typer) importedTraits(s *blockScope, mod string) map[string]bool {
	if s.traits != nil {
		return s.traits
	}
	s.traits = map[string]bool{}
	add := func(e entry) {
		if e.kind == eTrait || e.external { // another crate without a surface: its entry's kind is not known
			s.traits[traitID{e.crate, e.path}.key()] = true
		}
	}
	paths := slices.Clone(s.anon)
	for _, p := range s.uses {
		paths = append(paths, p)
	}
	for _, p := range paths {
		for _, e := range ty.resolveFrom(s, mod, p, nsType, &useWalk{}, nil, s).entries {
			add(e)
		}
	}
	for _, g := range s.globs {
		ty.t.globTraits(mod, ty.resolveFrom(s, mod, g, nsType, &useWalk{}, nil, s).entries, add)
	}
	return s.traits
}
