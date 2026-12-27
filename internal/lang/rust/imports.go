package rust

// sysroot are the crates every target may name without a manifest entry: std and core are in every crate's extern
// prelude (Reference, "Extern prelude"); alloc, proc_macro and test only through `extern crate`.
var sysroot = []string{"std", "core"}

// prelude is a unit's extern prelude: the crate identity each name in it denotes — a dependency (the library unit
// of a workspace package, else the package name), the package's own library for its other targets, std and core.
func (p *plan) prelude(u *unit) map[string]string {
	out := map[string]string{}
	for _, s := range sysroot {
		out[s] = s
	}
	pk := u.pkg
	if k := u.target.kind; k != kindLib && k != kindLibTest && k != kindBuildScript && pk.lib >= 0 {
		out[p.units[pk.lib].target.name] = p.units[pk.lib].id
	}
	for _, d := range pk.deps {
		if !builds(u.target.kind, d.group) {
			continue
		}
		id := d.pkgName
		if dp, ok := p.pkgByDir[d.path]; ok && d.path != "" && !d.outside && dp.lib >= 0 {
			id = p.units[dp.lib].id
		}
		out[crateName(d.key)] = id
	}
	return out
}
