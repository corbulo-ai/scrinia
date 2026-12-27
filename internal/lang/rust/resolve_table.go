package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ns is the set of namespaces a name lives in (Reference, "Namespaces").
type ns uint8

const (
	nsType  ns = 1 << iota // modules, types, traits, crates
	nsValue                // functions, consts, statics, variants as values
	nsMacro                // macro_rules! macros
	nsAll   = nsType | nsValue | nsMacro
)

// entryKind is what a name denotes.
type entryKind uint8

const (
	eMod entryKind = iota + 1
	eCrate
	eStruct
	eEnum
	eUnion
	eTrait
	eAlias
	eFn
	eConst
	eStatic
	eMacro
	eVariant
	eForeignType // an extern block's `type X;`: a nominal type with no fields, layout or constructor the index knows
)

// entry is one declaration a name denotes in a scope: the crate declaring it and its path there.
type entry struct {
	kind     entryKind
	ns       ns
	crate    string // the declaring crate's identity (a unit's id, or an external crate's name)
	path     string // its declaring path in that crate ("" for a crate root)
	vis      vis    // the visibility of the binding in this scope (its declaration's, or its import's)
	from     string // the module of this crate holding the binding (a private binding is visible below it)
	external bool   // in a crate the index has no surface of (outside the workspace, or a sysroot crate)
	cond     *cond  // the binding's own condition (an item's cfg)
}

// entryOf is the entry of an item kind.
var entryOf = map[itemKind]struct {
	k entryKind
	n ns
}{itemStruct: {eStruct, nsType | nsValue}, itemEnum: {eEnum, nsType}, itemUnion: {eUnion, nsType}, itemTrait: {eTrait, nsType},
	itemAlias: {eAlias, nsType}, itemFn: {eFn, nsValue}, itemConst: {eConst, nsValue}, itemStatic: {eStatic, nsValue},
	itemMacro: {eMacro, nsMacro}, itemForeignFn: {eFn, nsValue}, itemForeignStatic: {eStatic, nsValue},
	itemForeignType: {eForeignType, nsType}}

// container is a module or an enum of this crate: the names declared in it, and its use items.
type container struct {
	entries map[string][]entry
	uses    []*scopedUse // explicit imports binding a name
	globs   []*scopedUse // glob imports
	macros  bool         // holds an item-position macro invocation: a missing name may be one it declares
}

// scopedUse is one use leaf in its module.
type scopedUse struct {
	f     useFact
	scope string
	name  string // the name it binds ("" for a glob, "_" for none)
}

// crateTable is one unit's crate as name resolution sees it: every module and enum of every member file, the
// dependency surfaces and the extern prelude.
type crateTable struct {
	unitID, edition string
	containers      map[string]*container
	prelude         map[string]string   // extern prelude: name → crate identity
	surfaces        map[string]*surface // workspace crates by identity
	// assumed are the stub crates the unit reads at a version other than its Cargo.lock's (Open StubVersion)
	assumed map[string]string
	noStd   bool
	memo    map[lookupKey][]entry
	busy    map[lookupKey]int // a lookup being resolved: its depth (resolving)
	useMemo map[*scopedUse][]entry
	useBusy map[*scopedUse]int // a use leaf being resolved: its depth (resolving)
	// provisional and useProvisional are the answers cut by a cycle, each kept while the one it returned to is
	// being resolved (resolving)
	provisional    map[lookupKey]provisional
	useProvisional map[*scopedUse]provisional
	resolving
	// target, when set, evaluates presence conditions for one target (the shape generator's): a binding whose
	// condition does not hold is not in the table. Unset (indexing), every variant's bindings are, with their
	// conditions.
	target *cfgTarget
}

type lookupKey struct {
	scope, name string
	n           ns
}

func (t *crateTable) container(path string) *container {
	c, ok := t.containers[path]
	if !ok {
		c = &container{entries: map[string][]entry{}}
		t.containers[path] = c
	}
	return c
}

// add records an item of a scope.
func (t *crateTable) add(scope, name string, e entry) {
	e.from = scope
	c := t.container(scope)
	c.entries[name] = append(c.entries[name], e)
}

// addFile adds a member file's modules, items, extern crates and use leaves to the table, under its module path.
func (t *crateTable) addFile(h *header, modPath string) {
	scopeOf := func(parent int32) string {
		var chain []int32
		for x := parent; x >= 0; x = h.Mods[x].Parent {
			chain = append([]int32{x}, chain...)
		}
		return modJoin(modPath, inlineNames(h, chain)...)
	}
	t.container(modPath)
	modCond := func(parent int32) *cond {
		var c *cond
		for x := parent; x >= 0; x = h.Mods[x].Parent {
			c = and(c, h.Mods[x].Cfg)
		}
		return c
	}
	off := func(parent int32, own *cond) bool { return !t.target.holds(and(modCond(parent), own)) }
	for _, s := range h.MacroScopes {
		t.container(scopeOf(s)).macros = true
	}
	for _, m := range h.Mods {
		if off(m.Parent, m.Cfg) {
			continue
		}
		s := scopeOf(m.Parent)
		child := modJoin(s, m.Name)
		t.container(child)
		t.add(s, m.Name, entry{kind: eMod, ns: nsType, crate: t.unitID, path: child, vis: m.Vis, cond: m.Cfg})
	}
	for _, it := range h.Items {
		if off(it.Parent, it.Cfg) {
			continue
		}
		s := scopeOf(it.Parent)
		k := entryOf[it.Kind]
		path, v := modJoin(s, it.Name), it.Vis
		if it.Kind == itemMacro {
			if !it.Export {
				continue // a macro_rules! macro is named by textual scope, not by path, unless exported
			}
			// #[macro_export] puts the macro at the crate root, public (Reference "Path-based scope")
			s, path, v = "", it.Name, visPub
		}
		t.add(s, it.Name, entry{kind: k.k, ns: k.n, crate: t.unitID, path: path, vis: v, cond: it.Cfg})
		if it.Kind == itemEnum {
			for _, v := range it.Variants {
				t.add(path, v, entry{kind: eVariant, ns: nsType | nsValue, crate: t.unitID, path: path + "::" + v, vis: visPub})
			}
		}
	}
	for _, e := range h.Externs {
		if off(e.Parent, e.Cfg) {
			continue
		}
		name := e.Name
		if e.Alias != "" {
			name = e.Alias
		}
		x := entry{kind: eCrate, ns: nsType, crate: t.crateOf(e.Name), vis: e.Vis, cond: e.Cfg}
		if e.Name == "self" {
			x.crate = t.unitID
		}
		x.external = t.surfaces[x.crate] == nil && x.crate != t.unitID
		t.add(scopeOf(e.Parent), name, x)
		if modPath == "" && e.Parent < 0 && t.edition != "2015" {
			t.prelude[name] = x.crate // an extern crate of the crate root joins the extern prelude (Reference, "Extern prelude")
		}
	}
	for _, u := range h.Uses {
		if off(u.Parent, u.Cfg) {
			continue
		}
		su := &scopedUse{f: u, scope: scopeOf(u.Parent)}
		c := t.container(su.scope)
		if u.Glob {
			c.globs = append(c.globs, su)
			continue
		}
		su.name = u.Alias
		if su.name == "" && len(u.Path) > 0 {
			su.name = u.Path[len(u.Path)-1]
		}
		if su.name == "self" && len(u.Path) > 1 {
			su.name = u.Path[len(u.Path)-2]
		}
		c.uses = append(c.uses, su)
	}
}

// crateOf is the identity of an extern crate name: the prelude's, else the name itself (no surface).
func (t *crateTable) crateOf(name string) string {
	if c, ok := t.prelude[name]; ok {
		return c
	}
	return name
}

// crateEntry is the entry of a crate named in the extern prelude.
func (t *crateTable) crateEntry(id string) entry {
	return entry{kind: eCrate, ns: nsType, crate: id, vis: visPub, external: t.surfaces[id] == nil && id != t.unitID}
}

// visibleFrom reports whether a binding of a scope is visible from module m: anything but private is (inside one
// crate, pub(crate), pub(super) and pub(in …) are taken as the crate: rustc refuses the code otherwise), and a
// private binding is visible in its module and below it.
func visibleFrom(e entry, m string) bool {
	return e.vis != visPrivate || e.from == m || e.from == "" || strings.HasPrefix(m, e.from+"::")
}

// lookup is the entries name denotes in a container of this crate in the namespaces n: its items and explicit
// imports, else what its glob imports bring (explicit names shadow glob ones). A name met again while it is being
// resolved (an import cycle) denotes nothing on that path.
func (t *crateTable) lookup(scope, name string, n ns) []entry {
	return resolveOnce(&t.resolving, t.memo, t.busy, t.provisional, lookupKey{scope, name, n}, func() []entry {
		return t.lookupIn(scope, name, n)
	})
}

// lookupIn is lookup's answer, computed.
func (t *crateTable) lookupIn(scope, name string, n ns) []entry {
	c, ok := t.containers[scope]
	if !ok {
		return nil
	}
	var out []entry
	var declaredNS ns // the namespaces the module declares name in
	for _, e := range c.entries[name] {
		declaredNS |= e.ns
		if e.ns&n != 0 {
			out = append(out, e)
		}
	}
	for _, u := range c.uses {
		if u.name != name {
			continue
		}
		for _, e := range t.resolveUse(u) {
			if e.external {
				// an import from a crate without a surface may be in any namespace, but not one the module declares
				// the name in: rustc refuses two bindings of one name in one namespace (actix-web's root declares
				// `mod route` and re-exports actix_web_codegen's attribute macro route, a macro only)
				e.ns &^= declaredNS
			}
			if e.ns&n != 0 {
				e.vis, e.from = u.f.Vis, u.scope
				out = append(out, e)
			}
		}
	}
	if len(out) == 0 {
		for _, g := range c.globs {
			for _, target := range t.resolveUse(g) {
				for _, e := range t.members(target, name, n) {
					if visibleFrom(e, scope) {
						e.vis, e.from = g.f.Vis, g.scope
						out = append(out, e)
					}
				}
			}
		}
	}
	return out
}

// resolving tracks the lookups and use leaves being resolved, so a name met again while it is being resolved (an
// import cycle) denotes nothing on that path, and an answer that passed through such a cut is not memoised below
// the lookup the cycle returned to: there it is the answer only on that path. valence's java_string: the root's
// `pub use owned::*` looked up JavaStr in owned, whose `use crate::JavaStr` met the root's lookup being resolved;
// owned's empty answer was memoised, and every later JavaStr in owned did not resolve (a Deref Target unknown).
//
// Such a cut answer is provisional: it is reused while the lookup the cycle returned to is still being resolved
// (the reuse is cut there too), and recomputed once that lookup is answered. Recomputing it on every path inside
// the cycle is exponential in the paths: vaultwarden's models modules glob-import each other (`use super::*`
// beside `pub use self::m::*`), and its binary's resolution ran for hours.
type resolving struct {
	depth  int   // the lookups and use leaves being resolved
	cutAt  int   // the least depth a cut of the answer being computed returned to (0: none)
	serial int   // the resolutions entered so far
	frames []int // the serial of the resolution being resolved at each depth (index depth-1)
}

// provisional is an answer cut by a cycle that returned to depth at, while the resolution there is serial.
type provisional struct {
	out        []entry
	at, serial int
}

// resolveOnce is key k's answer: memoised when final, provisional while cut by a cycle, nothing when met again
// while being resolved (a cut).
func resolveOnce[K comparable](r *resolving, memo map[K][]entry, busy map[K]int, prov map[K]provisional, k K,
	compute func() []entry) []entry {
	if out, ok := memo[k]; ok {
		return out
	}
	if d, ok := busy[k]; ok {
		r.cut(d)
		return nil
	}
	if p, ok := prov[k]; ok && r.live(p) {
		r.cut(p.at)
		return p.out
	}
	my, saved := r.enter()
	busy[k] = my
	out := compute()
	delete(busy, k)
	if at := r.leave(my, saved); at == 0 {
		memo[k] = out
	} else {
		prov[k] = provisional{out: out, at: at, serial: r.frames[at-1]}
	}
	return out
}

// enter starts resolving one lookup or use leaf: its depth, and the cut state of its caller to restore.
func (r *resolving) enter() (my, saved int) {
	r.depth++
	r.serial++
	r.frames = append(r.frames[:r.depth-1], r.serial)
	saved, r.cutAt = r.cutAt, 0
	return r.depth, saved
}

// cut records that the answer being computed met the lookup or use leaf at depth d being resolved.
func (r *resolving) cut(d int) {
	if r.cutAt == 0 || d < r.cutAt {
		r.cutAt = d
	}
}

// live reports whether provisional answer p's cycle is still open: the resolution it returned to is being resolved.
func (r *resolving) live(p provisional) bool {
	return p.at <= r.depth && r.frames[p.at-1] == p.serial
}

// leave ends resolving the one entered at depth my: the depth above it its answer was cut at (0: final); such a
// cut is the caller's too.
func (r *resolving) leave(my, saved int) (cutAbove int) {
	r.depth--
	if r.cutAt != 0 && r.cutAt < my {
		cutAbove = r.cutAt
	}
	r.cutAt = saved
	if cutAbove != 0 {
		r.cut(cutAbove)
	}
	return cutAbove
}

// members are the entries name denotes inside the container an entry is (a module, an enum or a crate root), in
// this crate or in a workspace crate's surface.
func (t *crateTable) members(c entry, name string, n ns) []entry {
	switch {
	case c.kind != eMod && c.kind != eEnum && c.kind != eCrate:
		return nil
	case c.crate == t.unitID:
		return t.lookup(c.path, name, n)
	case c.external:
		return nil
	}
	s := t.surfaces[c.crate]
	if s == nil {
		return nil
	}
	var out []entry
	for _, e := range s.containers[c.path][name] {
		if e.ns&n != 0 {
			e.external = e.external || (t.surfaces[e.crate] == nil && e.crate != t.unitID)
			out = append(out, e)
		}
	}
	return out
}

// symKind is the symbol kind an entry is named by: a type, a function, a global or a constant; a module, an enum
// variant and a crate have no symbol kind of their own (SymUnknown; a crate root is its package).
func (e entry) symKind() model.SymKind {
	switch e.kind {
	case eStruct, eEnum, eUnion, eTrait, eAlias, eForeignType:
		return model.SymType
	case eFn:
		return model.SymFunction
	case eStatic:
		return model.SymGlobal
	case eConst:
		return model.SymConstant
	case eCrate:
		if e.path == "" {
			return model.SymPackage
		}
	case eMod, eMacro, eVariant:
	}
	return model.SymUnknown
}

// declared is the declaration an entry names as declared (its own visibility, not an import's), when it is of this
// crate; else the entry itself.
func (t *crateTable) declared(e entry) entry {
	if e.crate != t.unitID {
		return e
	}
	scope, name := "", e.path
	if i := strings.LastIndex(e.path, "::"); i >= 0 {
		scope, name = e.path[:i], e.path[i+2:]
	}
	if c, ok := t.containers[scope]; ok {
		for _, d := range c.entries[name] {
			if d.path == e.path && d.kind == e.kind {
				return d
			}
		}
	}
	return e
}
