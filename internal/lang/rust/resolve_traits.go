package rust

// traitsInScope are the identities (traitID keys) of the traits a module's method calls may use (Reference, "Method
// call expressions": traits in scope): the module's own traits, those its imports bind (a `use … as _` too) and its
// glob imports bring (of a module of the crate, its re-exports too; of another crate's, its surface's), and the std
// prelude's. Another
// crate's entry is listed whatever it is (its kind is not known without its surface): only a trait name can match
// an impl's trait.
func (t *crateTable) traitsInScope(scope string) map[string]bool {
	out := map[string]bool{}
	add := func(e entry) {
		if e.kind == eTrait || e.external { // another crate without a surface: its entry's kind is not known
			out[traitID{e.crate, e.path}.key()] = true
		}
	}
	crate, path := t.preludeModule()
	var prelude map[string][]entry
	if crate == t.unitID {
		for _, n := range t.names(path, map[string]bool{}) {
			for _, e := range t.lookup(path, n, nsAll) {
				if e.kind == eTrait {
					add(e)
				}
			}
		}
	} else if s := t.surfaces[crate]; s != nil {
		prelude = s.containers[path]
	}
	for _, es := range prelude {
		for _, e := range es {
			if e.kind == eTrait {
				add(e)
			}
		}
	}
	c, ok := t.containers[scope]
	if !ok {
		return out
	}
	for _, es := range c.entries {
		for _, e := range es {
			add(e)
		}
	}
	for _, u := range c.uses {
		for _, e := range t.resolveUse(u) {
			add(e)
		}
	}
	for _, g := range c.globs {
		t.globTraits(scope, t.resolveUse(g), add)
	}
	return out
}

// globTraits adds the traits a glob import of targets in module scope brings into scope.
func (t *crateTable) globTraits(scope string, targets []entry, add func(entry)) {
	for _, target := range targets {
		switch {
		case target.kind != eMod && target.kind != eCrate:
			continue // an enum's glob brings its variants
		case target.crate == t.unitID:
			// the module's traits and the ones it re-exports (`pub use crate::x::Tr;`, its own globs')
			for _, n := range t.names(target.path, map[string]bool{}) {
				for _, e := range t.lookup(target.path, n, nsType) {
					if e.kind == eTrait && visibleFrom(e, scope) {
						add(e)
					}
				}
			}
		case !target.external && t.surfaces[target.crate] != nil:
			// another crate's module (diesel's `use diesel::prelude::*`: QueryDsl, RunQueryDsl, the expression
			// methods): the traits its surface lists there, every one public
			for _, es := range t.surfaces[target.crate].containers[target.path] {
				for _, e := range es {
					if e.kind == eTrait {
						add(e)
					}
				}
			}
		}
	}
}
