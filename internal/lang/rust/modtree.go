package rust

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// member is one file of a crate target: its module path, its presence condition and whether the unit owns it.
type member struct {
	file    int
	modPath string // crate-relative module path ("" for the crate root)
	cond    *cond  // the conjunction of every cfg from the crate root to the file
	owned   bool
}

// modFail is a `mod m;` whose file is not found (Reference, Modules: rustc errors E0583, E0761).
type modFail struct {
	file   int
	line   uint32
	name   string
	reason string // missing-file, ambiguous-file, unreadable-path, file-does-not-parse, reached-twice
}

// visit is one module file reached from a crate root.
type visit struct {
	file     int
	modPath  string
	cond     *cond
	dirOwner bool // a mod-rs file (crate root, mod.rs, or a file a #[path] names): its children are beside it
}

// candidate is one file a module item may load, under the condition selecting it, or why none.
type candidate struct {
	path     string
	when     *cond
	dirOwner bool
	fail     string
}

// moduleFiles lists the files `mod m;` loads: one per #[path] alternative (the default file under the condition
// that no conditional path applies), or the default file.
func (p *plan) moduleFiles(fpath string, dirOwner bool, h *header, inline []int32, m modFact) []candidate {
	base := dirOf(fpath)
	if !dirOwner {
		base = joinDir(base, stem(fpath))
	}
	for _, ix := range inline {
		im := h.Mods[ix]
		if len(im.Paths) == 1 && im.Paths[0].When == nil && im.Paths[0].Path != "" {
			base = joinDir(base, im.Paths[0].Path) // an inline module's #[path] names its directory
		} else {
			base = joinDir(base, im.Name)
		}
	}
	var out []candidate
	var conditional []*cond
	for _, pa := range m.Paths {
		if pa.Path == "" {
			return []candidate{{fail: "unreadable-path"}}
		}
		dir := base
		if len(inline) == 0 {
			dir = dirOf(fpath)
		}
		f, outside := join(dir, pa.Path)
		c := candidate{path: f, when: pa.When, dirOwner: true}
		if outside || !p.isSource(f) {
			c.fail = "missing-file"
		}
		if pa.When == nil {
			return []candidate{c}
		}
		conditional = append(conditional, c.when)
		out = append(out, c)
	}
	def := p.defaultFile(base, m.Name)
	if len(conditional) > 0 {
		def.when = condNotAny(conditional)
	}
	return append(out, def)
}

// defaultFile is m.rs or m/mod.rs in dir: exactly one must exist.
func (p *plan) defaultFile(dir, name string) candidate {
	flat, nested := joinDir(dir, name+".rs"), joinDir(dir, name+"/mod.rs")
	switch a, b := p.isSource(flat), p.isSource(nested); {
	case a && b:
		return candidate{fail: "ambiguous-file"}
	case a:
		return candidate{path: flat}
	case b:
		return candidate{path: nested, dirOwner: true}
	}
	return candidate{fail: "missing-file"}
}

// condNotAny is the condition that none of cs holds.
func condNotAny(cs []*cond) *cond {
	if len(cs) == 1 {
		return &cond{op: model.CondNot, kids: cs}
	}
	return &cond{op: model.CondNot, kids: []*cond{{op: model.CondOr, kids: cs}}}
}

// isSource reports a source file of the checkout.
func (p *plan) isSource(f string) bool {
	i, ok := p.byPath[f]
	return ok && p.isSourceIx(i)
}

// inlineChain is the inline modules enclosing item i of a header, outermost first.
func (p *plan) inlineChain(h *header, i int32) []int32 {
	var out []int32
	for x := h.Mods[i].Parent; x >= 0; x = h.Mods[x].Parent {
		out = append([]int32{x}, out...)
	}
	return out
}

// inlineNames are the module names of an inline chain.
func inlineNames(h *header, chain []int32) []string {
	out := make([]string, len(chain))
	for i, x := range chain {
		out[i] = h.Mods[x].Name
	}
	return out
}

// inlineCond is the conjunction of an inline chain's conditions.
func inlineCond(h *header, chain []int32) *cond {
	var c *cond
	for _, x := range chain {
		c = and(c, h.Mods[x].Cfg)
	}
	return c
}

// modJoin appends module names to a crate-relative module path.
func modJoin(base string, names ...string) string {
	var parts []string
	if base != "" {
		parts = append(parts, base)
	}
	return strings.Join(append(parts, names...), "::")
}

// joinDir joins slash paths ("" is the checkout root).
func joinDir(dir, rel string) string {
	if dir == "" {
		return path.Clean(rel)
	}
	return path.Clean(dir + "/" + rel)
}
