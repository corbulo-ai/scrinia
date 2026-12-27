package rust

import "strings"

// Path-based scope (the Reference, "Macros By Example": "Path-based scope"): what a macro path names, through the
// modules and re-exports it goes through.

// byPath is the macro a path names (the Reference, "Path-based scope"): a decl_macro item by its module path
// (crate::a::m, self::m, super::m) from module mod; this crate's or another crate's macro by a path from its root
// (crate::m, $crate::m, dep::m, std::m), following the modules and re-exports a longer path goes through.
func (e *macEnv) byPath(segs []string, mod string) *macroDef {
	if len(segs) < 2 {
		return nil
	}
	last := segs[len(segs)-1]
	if m, ok := modOfPath(segs[:len(segs)-1], mod); ok {
		if d := e.decl[m][last]; d != nil {
			return d
		}
	}
	first, rest := segs[0], segs[1:]
	if first == "" && len(segs) > 2 {
		first, rest = segs[1], segs[2:]
	}
	if first == "crate" || first == "$crate" {
		return e.inCrate(e.unit, rest, map[string]bool{})
	}
	if id, ok := crateOfToken(first); ok {
		return e.inCrate(id, rest, map[string]bool{})
	}
	if id, ok := e.prelude[first]; ok {
		return e.inCrate(id, rest, map[string]bool{})
	}
	return nil
}

// inCrate is the macro path rest names from crate id's root. A #[macro_export] macro is at the root only: a longer
// path names what its modules hold — this crate's modules by their use leaves and extern crates (a re-export
// continues the path where it points), another crate's by its export surface. A path neither resolves names no
// macro: a same-named macro at the root is another item (a wrapper forwarding to the macro it is named after, as
// rocket's warn! to $crate::log::private::warn!, must not expand by itself). seen breaks a cycle of re-exports.
func (e *macEnv) inCrate(id string, rest []string, seen map[string]bool) *macroDef {
	if len(rest) == 0 {
		return nil
	}
	if id != e.unit {
		return e.inSurface(id, rest)
	}
	return e.inModule("", rest, seen)
}

// inModule is the macro path rest names from module mod of this unit.
func (e *macEnv) inModule(mod string, rest []string, seen map[string]bool) *macroDef {
	name := rest[0]
	if len(rest) == 1 {
		if d := e.decl[mod][name]; d != nil {
			return d
		}
		if d := e.exported[name]; d != nil && mod == "" {
			return d
		}
	}
	u, ok, bound := e.bind(mod, name)
	if bound && !ok {
		return nil // a conditional binding, or two: not one path
	}
	if !ok {
		if len(rest) == 1 {
			return e.viaGlob(mod, name, seen)
		}
		return e.inModule(modJoin(mod, name), rest[1:], seen)
	}
	k := mod + "::" + name
	if seen[k] {
		return nil
	}
	seen[k] = true
	if len(rest) == 1 && len(u.Path) == 1 {
		if _, ext := e.externCrate(u.Path); !ext {
			// `pub(crate) use m;` of a textually scoped macro_rules! (the 2018 idiom), or of an exported one
			if c := e.textual(u.Path[0], mod, e.seq); len(c) == 1 && c[0].cond == nil {
				return c[0].def
			}
			return e.exported[u.Path[0]]
		}
	}
	c, p, ok := e.useTarget(u.Path, mod)
	if !ok {
		return nil
	}
	return e.inCrate(c, append(p, rest[1:]...), seen)
}

// viaGlob is the macro name a glob import of module mod brings (`pub use logger::*;`): the one the module's
// unconditional globs resolve to, none when they name none or two.
func (e *macEnv) viaGlob(mod, name string, seen map[string]bool) *macroDef {
	if e.binds == nil {
		return nil
	}
	var found *macroDef
	for _, u := range e.binds(mod) {
		if !u.Glob || u.Cfg != nil {
			continue
		}
		k := mod + "::*" + strings.Join(u.Path, "::")
		if seen[k] {
			continue
		}
		c, p, ok := e.useTarget(u.Path, mod)
		if !ok {
			continue
		}
		// each glob is followed with its own trail: what one visits never hides another's target
		trail := map[string]bool{k: true}
		for v := range seen {
			trail[v] = true
		}
		if d := e.inCrate(c, append(p, name), trail); d != nil {
			if found != nil && found != d {
				return nil
			}
			found = d
		}
	}
	return found
}

// useTarget is the crate and the path from its root a use path of module mod names: `::c::…` and an extern
// prelude crate's name its crate; crate, self and super this unit's modules; else a path relative to mod.
func (e *macEnv) useTarget(path []string, mod string) (crate string, from []string, ok bool) {
	if len(path) == 0 {
		return "", nil, false
	}
	if path[0] == "" {
		if len(path) < 2 {
			return "", nil, false
		}
		if id, ok := e.prelude[path[1]]; ok {
			return id, append([]string(nil), path[2:]...), true
		}
		return "", nil, false
	}
	if m, ok := modOfPath(path, mod); ok {
		if m == "" {
			return "", nil, false
		}
		return e.unit, strings.Split(m, "::"), true
	}
	if id, ok := e.externCrate(path[:1]); ok {
		return id, append([]string(nil), path[1:]...), true
	}
	return e.unit, strings.Split(modJoin(mod, path...), "::"), true
}

// bind is the one unconditional, non-glob use leaf or extern crate binding name in module mod of this unit; bound
// reports any binding of the name (a conditional one, or several, is not one path).
func (e *macEnv) bind(mod, name string) (u useFact, ok, bound bool) {
	if e.binds == nil {
		return useFact{}, false, false
	}
	var found []useFact
	for _, u := range e.binds(mod) {
		n := u.Alias
		if n == "" && len(u.Path) > 0 {
			n = u.Path[len(u.Path)-1]
		}
		if !u.Glob && n == name {
			found = append(found, u)
		}
	}
	if len(found) != 1 || found[0].Cfg != nil {
		return useFact{}, false, len(found) > 0
	}
	return found[0], true, true
}

// externCrate is the crate a path of one segment names through the extern prelude (`::log` too).
func (e *macEnv) externCrate(path []string) (string, bool) {
	if len(path) == 2 && path[0] == "" {
		path = path[1:]
	}
	if len(path) != 1 {
		return "", false
	}
	switch path[0] {
	case "crate", "self", "super", "$crate":
		return "", false
	}
	id, ok := e.prelude[path[0]]
	return id, ok
}

// inSurface is the macro path rest names from another crate's root, through the modules and re-exports its export
// surface lists.
func (e *macEnv) inSurface(id string, rest []string) *macroDef { return e.inSurfaceAt(id, "", rest) }

// inSurfaceAt is the macro path rest names from module cur of another crate.
func (e *macEnv) inSurfaceAt(id, cur string, rest []string) *macroDef {
	last := rest[len(rest)-1]
	s := e.crates[id]
	if s == nil {
		return nil
	}
	for i, seg := range rest[:len(rest)-1] {
		var next *entry
		for _, en := range s.containers[cur][seg] {
			if en.kind == eMod || en.kind == eCrate {
				if next != nil {
					return nil // two bindings of the name: not one path
				}
				next = &en
			}
		}
		if next == nil {
			return nil
		}
		if next.crate != id {
			return e.inSurfaceAt(next.crate, next.path, rest[i+1:]) // a re-exported crate, or a module of one
		}
		cur = next.path
	}
	if cur == "" {
		return e.foreign(id, last)
	}
	for _, en := range s.containers[cur][last] {
		if en.kind != eMacro || strings.Contains(en.path, "::") {
			continue
		}
		if _, form := stdMacroRows[en.path]; form && (en.crate == "core" || en.crate == "alloc" || en.crate == "std") {
			return nil // a re-export of a std macro (log's __private_api::format_args): its hand translation
		}
		return e.foreign(en.crate, en.path) // a re-export of a crate's root macro
	}
	return nil
}
