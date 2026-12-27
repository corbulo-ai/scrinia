package typescript

import (
	"cmp"
	"path"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// outputLayout is where a configuration writes its build output and the source directory it compiles from, for
// TypeScript's mapping of an output file named by a package's exports or imports back to its source
// (tryLoadInputFileForPath).
type outputLayout struct {
	config  string   // the config file
	outDirs []string // outDir, declarationDir
	srcDir  string   // rootDir; with composite, the config's directory; else the common directory of its sources
	files   []int    // the files it compiles, imported ones among them; only the included ones where an import is not resolved
	root    string   // the directory it compiles from, imported files counted; "" when that is not known (rootsOfOutputs)
}

// outputExts maps an output file's extension to the source extensions it is compiled from, in TypeScript's order.
var outputExts = []struct {
	out  string
	srcs []string
}{{".d.mts", []string{".mts", ".mjs"}}, {".d.cts", []string{".cts", ".cjs"}}, {".d.ts", []string{".tsx", ".ts", ".jsx", ".js"}},
	{".mjs", []string{".mts", ".mjs"}}, {".cjs", []string{".cts", ".cjs"}}, {".jsx", []string{".tsx", ".ts", ".jsx", ".js"}},
	{".js", []string{".tsx", ".ts", ".jsx", ".js"}}}

// layoutOf is the output layout c's options state; srcDir is empty when they state no source directory.
func layoutOf(c *config) outputLayout {
	o := outputLayout{config: c.path, outDirs: []string{c.dirOpt("outdir"), c.dirOpt("declarationdir")}, srcDir: c.dirOpt("rootdir")}
	if o.srcDir == "" && c.flag("composite", false) {
		o.srcDir = c.dir
	}
	return o
}

// readOutputs collects the layout of every configuration of the checkout that writes files, a project or not (a build
// configuration a script names is none). One that states no source directory compiles from the common directory of its
// files, as TypeScript does.
func (p *plan) readOutputs() {
	for _, cp := range sortedKeys(p.m.configs) {
		c := p.m.configs[cp]
		o := layoutOf(c)
		if c.err != "" || c.flag("noemit", false) || o.outDirs[0] == "" && o.outDirs[1] == "" {
			continue
		}
		if o.srcDir == "" {
			for _, f := range p.included(c) {
				if fp := p.files[f].Path; !isDeclarationFile(fp) {
					o.srcDir = commonDir(o.srcDir, dirOf(fp))
				}
			}
		}
		p.m.outputs = append(p.m.outputs, o)
	}
}

// commonDir is the deepest directory holding a and b ("" holds nothing yet).
func commonDir(a, b string) string {
	if a == "" {
		return b
	}
	for !under(b, a) {
		a = dirOf(a)
	}
	return a
}

// built returns the source of the build output path p names (a file, or without its extension a file or a directory's
// index), when no such file is in the checkout: a package.json, an import below a package or a paths mapping names what a
// build writes. A relative import of an absent file stays unresolved, as TypeScript leaves it. The writer is found among all configurations (readOutputs), not the importer's own: a package
// is built by its own. Configurations that write p from different sources leave it unknown.
func (m *manifests) built(p string, v view) (*hit, bool) {
	if p == "" || v == viewRuntime && isDeclarationFile(p) {
		return nil, false
	}
	names := []string{p}
	if path.Ext(p) == "" {
		names = append(names, p+".js", p+"/index.js")
	}
	for _, name := range names {
		var found *hit
		for _, o := range m.outputs {
			h, ok := o.source(m, name)
			if !ok || m.lib.heldPackage(h.path) != nil {
				continue
			}
			if found != nil && found.path != h.path {
				return nil, false
			}
			if found == nil {
				found = h
			}
		}
		if found != nil {
			return found, true
		}
	}
	return nil, false
}

// source returns the source a build output at p maps to.
func (o outputLayout) source(m *manifests, p string) (*hit, bool) {
	if o.srcDir == "" || o.config == "" || strings.Contains(p, "node_modules/") {
		return nil, false
	}
	for _, od := range o.outDirs {
		if od == "" || p == od || !under(p, od) {
			continue
		}
		rel := strings.TrimPrefix(p, od+"/")
		if od == "." {
			rel = p
		}
		for _, e := range outputExts {
			stem, ok := strings.CutSuffix(rel, e.out)
			if !ok {
				continue
			}
			for _, s := range e.srcs {
				if c := join(o.srcDir, stem+s); c != "" && m.sources[c] {
					return &hit{path: c, detail: "build output " + p + " of " + o.config + " mapped to its source"}, true
				}
			}
			break
		}
	}
	return nil, false
}

// tsVersion is the TypeScript version whose rules the resolver follows (typesVersions ranges are matched to it).
var tsVersion = [2]int{5, 9}

// typesVersionsPath maps a subpath through "typesVersions": the first range TypeScript's version satisfies, then
// its best pattern (as paths).
func typesVersionsPath(tv *npm.Value, sub string) (string, bool) {
	if tv.Kind != npm.KindObject {
		return "", false
	}
	for i, rng := range tv.Keys {
		if !rangeMatches(rng) {
			continue
		}
		m := tv.Vals[i]
		if m.Kind != npm.KindObject {
			return "", false
		}
		key := sub
		if key == "" {
			key = "index"
		}
		best, star := -1, ""
		for j, k := range m.Keys {
			pre, suf, wild := strings.Cut(k, "*")
			if !wild && k == key { // an exact key beats every pattern (tsc matchPatternOrExact)
				best, star = j, ""
				break
			}
			if wild && strings.HasPrefix(key, pre) && strings.HasSuffix(key, suf) && len(key) >= len(pre)+len(suf) &&
				(best < 0 || len(pre) > strings.Index(m.Keys[best], "*")) {
				best, star = j, key[len(pre):len(key)-len(suf)]
			}
		}
		if best < 0 {
			return "", false
		}
		ts, err := m.Vals[best].Strings()
		if err != nil || len(ts) == 0 {
			return "", false
		}
		return strings.Replace(ts[0], "*", star, 1), true
	}
	return "", false
}

// rangeMatches matches a typesVersions range against tsVersion as tsc's VersionRange reads it: alternatives joined
// by "||", each a hyphen range ("4.1 - 5") or comparators separated by spaces, all of which must hold (">=4.1 <6").
func rangeMatches(r string) bool {
	for _, alt := range strings.Split(r, "||") {
		if lo, hi, ok := strings.Cut(alt, " - "); ok {
			if comparatorMatches(">="+strings.TrimSpace(lo)) && comparatorMatches("<="+strings.TrimSpace(hi)) {
				return true
			}
			continue
		}
		all := strings.Fields(alt)
		for len(all) > 0 && comparatorMatches(all[0]) {
			all = all[1:]
		}
		if len(all) == 0 && strings.TrimSpace(alt) != "" {
			return true
		}
	}
	return false
}

// comparatorMatches matches one comparator ("*", ">=4.1", "<5", "5.2") against tsVersion.
func comparatorMatches(r string) bool {
	r = strings.TrimSpace(r)
	if r == "*" {
		return true
	}
	op := ""
	for _, o := range []string{">=", "<=", ">", "<", "="} {
		if strings.HasPrefix(r, o) {
			op, r = o, strings.TrimSpace(strings.TrimPrefix(r, o))
			break
		}
	}
	parts := strings.SplitN(r, ".", 3)
	var v [2]int
	for i := 0; i < len(v) && i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return false
		}
		v[i] = n
	}
	c := cmp.Compare(tsVersion[0], v[0])
	if c == 0 && len(parts) > 1 {
		c = cmp.Compare(tsVersion[1], v[1])
	}
	switch op {
	case ">=":
		return c >= 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case "<":
		return c < 0
	}
	return c == 0
}
