package typescript

import (
	"path"
	"slices"
	"strings"
)

// rootsOfOutputs finds what each configuration that writes files compiles, and from which directory (outputLayout.files
// and root). It runs once the projects' imports are resolved.
func (p *plan) rootsOfOutputs() {
	held := map[*config][]int{}
	included := func(c *config) []int { // each configuration's once, however many reference it
		fs, ok := held[c]
		if !ok {
			fs = p.included(c)
			held[c] = fs
		}
		return slices.Clip(fs)
	}
	for i := range p.m.outputs {
		o := &p.m.outputs[i]
		c := p.m.configs[o.config]
		files, root, known := p.program(c, included)
		if _, stated := c.opts["rootdir"]; stated || c.flag("composite", false) {
			root = layoutOf(c).srcDir // "" for a directory outside the checkout
		} else if len(c.missing) > 0 {
			root = "" // the configuration that is not there may state one
		}
		if !known {
			files = included(c)
		}
		o.files, o.root = files, root
	}
}

// rootSearch finds the deepest directory that holds every file a compiler emits for a configuration.
type rootSearch struct {
	p        *plan
	c        *config
	r        *resolver
	resolved map[int][]outcome // of a project's files, the outcomes of their facts
	others   map[int]bool      // the files of the projects it references, whose outputs it reads instead
	json     bool              // an import of a JSON file has it compiled too
	root     string
	maybe    []string // the directories of files that count where they exist, which the index does not know
}

// program is the files of the checkout configuration c has its compiler compile, those the included ones import among them,
// and the deepest directory holding every one it writes something for, from which it compiles where c states none
// (getCommonSourceDirectory, sourceFileMayBeEmitted and processImportedModules of TypeScript 5.9.3). known is false where an
// import is resolved neither to a file nor to a package, or a file is not read; root is "" then too.
func (p *plan) program(c *config, included func(*config) []int) (files []int, root string, known bool) {
	s := &rootSearch{p: p, c: c, others: p.referencedFiles(c, included)}
	for ci, o := range p.configs {
		if o == c {
			s.r, s.resolved = p.resolvers[ci], p.res[ci]
		}
	}
	if s.r == nil {
		s.r = p.newResolver(c)
	}
	if c.err != "" {
		return nil, "", false
	}
	s.json = c.flag("resolvejsonmodule", s.r.alg == algNodeNext || s.r.alg == algBundler || c.str("module") == "node20")
	for i, why := range p.failed[:p.census] {
		if fp := p.files[i].Path; why != "" && under(fp, c.dir) && programExt(fp, c.allowJS()) {
			return nil, "", false // what it imports is not known
		}
	}
	s.listed()
	files = included(c)
	in := map[int]bool{}
	for _, f := range files {
		in[f] = true
	}
	for i := 0; i < len(files); i++ {
		s.count(p.files[files[i]].Path)
		if c.flag("noresolve", false) {
			continue
		}
		next, ok := s.imports(files[i])
		if !ok {
			return nil, "", false
		}
		for _, t := range next {
			if !in[t] {
				in[t], files = true, append(files, t)
			}
		}
	}
	for _, d := range s.maybe {
		if d == "" || s.root == "" || !under(d, s.root) {
			return files, "", true
		}
	}
	return files, s.root, true
}

// count has the root hold the file at path fp, when the compiler writes something for it.
func (s *rootSearch) count(fp string) {
	d, _, _ := dialectOf(fp)
	if isDeclarationFile(fp) || d == DialectJavaScript && s.c.flag("noemitforjsfiles", false) {
		return
	}
	s.root = commonDir(s.root, dirOf(fp))
}

// listed notes the JSON files the configuration itself names or has a pattern for.
func (s *rootSearch) listed() {
	if !s.json {
		return
	}
	for _, o := range []*option{s.c.files, s.c.include} {
		if o == nil {
			continue
		}
		for _, x := range stringList(o) {
			if path.Ext(x) != ".json" {
				continue
			}
			dir, x := s.c.from(o.dir, x)
			before, _, _ := strings.Cut(x, "*")
			s.maybe = append(s.maybe, join(dir, path.Dir(before+"x")))
		}
	}
}

// imports are the files of the checkout that file f has the compiler take into the program; ok is false when an import is
// resolved neither to a file nor to a package, or f may state one that was not read.
func (s *rootSearch) imports(f int) (out []int, ok bool) {
	h, file := s.p.headers[f], s.p.files[f].Path
	if h == nil {
		return nil, false
	}
	for _, g := range h.Gaps { // it may hide an import
		if g.Statement == "program" || g.Statement == "import_statement" || g.Statement == "export_statement" {
			return nil, false
		}
	}
	d, _, _ := dialectOf(file)
	outs := s.resolved[f]
	for k, fc := range h.Facts {
		switch {
		case fc.Dynamic, fc.Form == formRequireResolve, fc.Form == formRequire && d != DialectJavaScript,
			fc.Form == formJSXRuntime, fc.Form == formJSXRuntimePragma, fc.Ambient && isRelative(fc.Spec):
			continue // the compiler follows none of these, or to a package
		}
		if ext := path.Ext(fc.Spec); assetExts[ext] && fc.Form != formReferencePath && fc.Form != formReferenceTypes {
			if ext == ".json" && s.json && !s.data(file, fc.Spec) {
				return nil, false
			}
			continue // it takes no other file that is no module
		}
		var o outcome
		if k < len(outs) {
			o = outs[k]
		} else {
			o = s.r.resolve(file, fc)
		}
		if len(o.alts) == 0 || o.alts[0].view != viewTypes {
			if o.kind != outStandard && !s.isPackage(file, fc) {
				return nil, false
			}
			continue
		}
		to := o.alts[0].path
		t, held := s.p.byPath[to]
		if o.method == "package" || inNodeModules(to) || held && (s.p.isLibrary(t) || s.others[t]) || !programExt(to, s.c.allowJS()) {
			continue // a package's file, another project's, or JavaScript the configuration does not take
		}
		if !held {
			return nil, false
		}
		out = append(out, t)
	}
	return out, true
}

// data notes the JSON file an import of file names; false when it cannot be told which that is.
func (s *rootSearch) data(file, spec string) bool {
	if !isRelative(spec) {
		return s.isPackage(file, fact{Form: formImport, Spec: spec})
	}
	p := join(dirOf(file), spec)
	switch {
	case p == "":
		return false
	case inNodeModules(p):
	case s.p.m.pkgs[p] != nil:
		s.root = commonDir(s.root, dirOf(p))
	default:
		s.maybe = append(s.maybe, dirOf(p))
	}
	return true
}

// isPackage reports that dependency f of file, which reaches no file, names a package: by its form, or, where the
// configuration maps such names to files too, because a package.json above the file requires it.
func (s *rootSearch) isPackage(file string, f fact) bool {
	switch {
	case f.Form == formReferenceTypes:
		return true
	case f.Form == formReferencePath || !isBare(f.Spec):
		return false
	}
	name, _ := splitPackage(f.Spec)
	if pk := s.p.m.nearestPackage(file); pk != nil && pk.name == name {
		return false // the package itself
	}
	if _, _, mapped := s.r.viaPaths(f.Spec, viewTypes); !mapped && s.r.baseURL == "" {
		return true
	}
	for d := dirOf(file); ; d = dirOf(d) {
		if pk := s.p.m.pkgAt(join(d, "package.json")); pk != nil {
			if _, ok := pk.deps[name]; ok {
				return true
			}
		}
		if d == "." {
			return false
		}
	}
}

// referencedFiles are the files the projects configuration c references include, transitively.
func (p *plan) referencedFiles(c *config, included func(*config) []int) map[int]bool {
	out, seen := map[int]bool{}, map[string]bool{c.path: true}
	queue := append([]string(nil), c.references...)
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		o, ok := p.m.configs[ref]
		if !ok || seen[ref] {
			continue
		}
		seen[ref] = true
		for _, f := range included(o) {
			out[f] = true
		}
		queue = append(queue, o.references...)
	}
	return out
}
