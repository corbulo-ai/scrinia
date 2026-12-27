package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// resolved is what a path names: entries (alternatives under conditions), or the crate and path a path leaves
// into when that crate has no surface (outside: Open, reason MissingDependency), or nothing with a reason. assoc
// are the segments after a type (its associated items: Type::Item).
type resolved struct {
	entries []entry
	assoc   []string
	reason  model.Reason
}

// preludeModule is the std (or, for a no_std crate, core) module holding the standard prelude of an edition
// (Reference, "Preludes": std::prelude::rust_2015 … rust_2024).
func (t *crateTable) preludeModule() (crate, path string) {
	crate = "std"
	if t.noStd {
		crate = "core"
	}
	ed := t.edition
	if ed == "" {
		ed = "2015"
	}
	return crate, "prelude::rust_" + ed
}

// fromPrelude is the declaration a standard-prelude name denotes: looked up in the edition's prelude module, of
// this crate when it is that crate (std and core are generated from their own source), else through the crate's
// surface (the std shapes).
func (t *crateTable) fromPrelude(name string) (entry, bool) {
	crate, path := t.preludeModule()
	var es []entry
	if crate == t.unitID {
		es = t.lookup(path, name, nsAll)
	} else if s := t.surfaces[crate]; s != nil {
		es = s.containers[path][name]
	}
	return pick(es)
}

// resolveUse resolves a use leaf's path from its module (resolveOnce).
func (t *crateTable) resolveUse(u *scopedUse) []entry {
	return resolveOnce(&t.resolving, t.useMemo, t.useBusy, t.useProvisional, u, func() []entry {
		return t.resolve(u.scope, u.f.Path, nsAll, true).entries
	})
}

// resolve resolves a path from a module of this crate in the namespaces n (of its last segment). A use path in
// edition 2015 is relative to the crate root; any other path, and every path in 2018 and later, starts from the
// module's names, then the extern prelude, then (one segment) the std prelude.
func (t *crateTable) resolve(scope string, segs []string, n ns, inUse bool) resolved {
	if len(segs) == 0 {
		return resolved{reason: model.ReasonTypeCheckError}
	}
	first, rest := segs[0], segs[1:]
	var start []entry
	switch first {
	case "crate", "$crate":
		start = []entry{t.crateEntry(t.unitID)}
	case "self":
		start = []entry{{kind: eMod, ns: nsType, crate: t.unitID, path: scope}}
	case "super":
		s := scope
		for len(segs) > 0 && segs[0] == "super" {
			if i := strings.LastIndex(s, "::"); i >= 0 {
				s = s[:i]
			} else {
				s = ""
			}
			segs = segs[1:]
		}
		start, rest = []entry{{kind: eMod, ns: nsType, crate: t.unitID, path: s}}, segs
	case "":
		if t.edition == "2015" {
			start = []entry{t.crateEntry(t.unitID)}
			break
		}
		if len(rest) == 0 {
			return resolved{reason: model.ReasonTypeCheckError}
		}
		start, rest = []entry{t.crateEntry(t.crateOf(rest[0]))}, rest[1:]
	default:
		if id, ok := crateOfToken(first); ok { // $crate of another crate's macro (R14)
			start = []entry{t.crateEntry(id)}
			break
		}
		start = t.first(scope, first, n, len(rest) == 0, inUse)
	}
	if len(start) == 0 {
		return resolved{reason: t.missing(scope)}
	}
	return t.walk(scope, start, rest, n)
}

// first resolves a path's first name: in the scope (in 2015 use paths, the crate root), then the extern prelude,
// then the std prelude (not in a 2015 use path of several segments, which starts at the crate root).
func (t *crateTable) first(scope, name string, n ns, only, inUse bool) []entry {
	look := n
	if !only {
		look = nsType
	}
	if t.edition == "2015" && inUse {
		scope = ""
	}
	if out := t.lookup(scope, name, look); len(out) > 0 {
		return out
	}
	if only && inUse && look&nsMacro != 0 {
		// `use m;` of a macro_rules! by its textual scope (core's bstr/traits.rs: `pub use impl_partial_eq;` beside
		// its #[macro_export] definition): such a macro of this crate is the one at its root
		var out []entry
		for _, e := range t.lookup("", name, nsMacro) {
			if e.kind == eMacro && e.crate == t.unitID {
				out = append(out, e)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if t.edition == "2015" && scope != "" {
		if out := t.lookup("", name, nsType); len(out) > 0 && out[0].kind == eCrate {
			return nil // a 2015 crate's extern crates are names of its root only
		}
	}
	if c, ok := t.prelude[name]; ok && (t.edition != "2015" || !inUse) {
		return []entry{t.crateEntry(c)}
	}
	if e, ok := t.fromPrelude(name); ok && (only || t.edition != "2015" || !inUse) {
		return []entry{e} // the std prelude names a path's first segment too (Vec::new, and `use Option::Some` from 2018)
	}
	return nil
}

// walk follows the remaining segments through containers: a module, an enum or a crate continues; a type ends the
// path (the rest are its associated items); a crate without a surface ends it Open (MissingDependency).
func (t *crateTable) walk(scope string, cur []entry, rest []string, n ns) resolved {
	for i, seg := range rest {
		look := nsType
		if i == len(rest)-1 {
			look = n
		}
		var next []entry
		for _, e := range cur {
			switch {
			case e.kind == eStruct || e.kind == eUnion || e.kind == eTrait || e.kind == eAlias || e.kind == eForeignType:
				r := resolved{entries: []entry{e}, assoc: rest[i:]} // another crate's type too: String::from
				if e.external {
					r.reason = model.ReasonMissingDependency
				}
				return r
			case e.external:
				return resolved{entries: []entry{{kind: e.kind, ns: n, crate: e.crate, path: joinPath(e.path, rest[i:]...),
					vis: visPub, external: true}}, reason: model.ReasonMissingDependency}
			}
			ms := t.members(e, seg, look)
			if e.kind == eEnum && len(ms) == 0 {
				// an enum's variants come first; any other name is an associated item of its impls (the Reference,
				// "Paths": fd's FormatTemplate::parse), as a struct's is
				return resolved{entries: []entry{e}, assoc: rest[i:]}
			}
			for _, m := range ms {
				// a private item of a module is visible in it and below (Reference "Visibility and privacy"):
				// tokio's `pub use task::spawn` names the function, not task's private module spawn
				if m.crate != t.unitID || visibleFrom(m, scope) {
					next = append(next, m)
				}
			}
		}
		if len(next) == 0 {
			reason := model.ReasonTypeCheckError
			for _, e := range cur {
				switch {
				case e.crate == t.unitID:
					reason = t.missing(e.path)
				case t.macroContainer(e):
					// another crate's container whose macro invocations this index does not expand (serde's
					// crate_root!(), tokio's cfg_rt! { … }): the name may be one they declare
					reason = model.ReasonUnexpandedMacro
				}
			}
			return resolved{reason: reason}
		}
		if i == len(rest)-1 && t.partial(cur, next, look) {
			// the name is found in some of the namespaces asked for, in a container whose unexpanded macros may
			// declare it in the others (serde's root: the derive macro Serialize is read, the trait is not)
			return resolved{entries: next, reason: model.ReasonUnexpandedMacro}
		}
		cur = next
	}
	r := resolved{entries: cur}
	for _, e := range cur {
		if e.external {
			r.reason = model.ReasonMissingDependency
		}
	}
	return r
}

// macroContainer reports another crate's container holding an item-position macro invocation (its surface says).
func (t *crateTable) macroContainer(e entry) bool {
	s := t.surfaces[e.crate]
	return e.crate != t.unitID && s != nil && s.macros[e.path]
}

// partial reports a name found only as a macro where a type or value was asked for too, in another crate's
// container with unexpanded macros: a derive macro shares its name with the trait it implements (Reference
// "Derive macro helper attributes"; serde's Serialize), and the macro hides that trait. A name found as a type or
// value is taken as found: a container's macros are not assumed to shadow every name.
func (t *crateTable) partial(cur, found []entry, asked ns) bool {
	var have ns
	for _, e := range found {
		have |= e.ns
	}
	if have != nsMacro || asked&(nsType|nsValue) == 0 {
		return false
	}
	for _, e := range cur {
		if t.macroContainer(e) {
			return true
		}
	}
	return false
}

// missing is why a name of a module of this crate is not found: a macro invocation of the module may declare it
// (UnexpandedMacro); otherwise rustc refuses the path (TypeCheckError).
func (t *crateTable) missing(scope string) model.Reason {
	if c, ok := t.containers[scope]; ok && c.macros {
		return model.ReasonUnexpandedMacro
	}
	return model.ReasonTypeCheckError
}

// joinPath joins path segments with ::.
func joinPath(base string, segs ...string) string {
	if base == "" {
		return strings.Join(segs, "::")
	}
	return strings.Join(append([]string{base}, segs...), "::")
}
