package typescript

import (
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
)

// allNames marks a module every export of which is reachable from outside the repository.
const allNames = "*"

// scriptTag and scriptAttr read an HTML page's module scripts (the page is read as text, never rendered).
var (
	scriptTag  = regexp.MustCompile(`(?is)<script\b([^>]*)>`)
	scriptAttr = regexp.MustCompile(`(?is)\b(type|src)\s*=\s*("([^"]*)"|'([^']*)'|([^\s>]+))`)
)

// findEntries reads the entry modules off the manifests (design note §7), never running anything: a package's
// main, bin and exports (build output mapped back to its source through a configuration's layout), an
// index.html page's module scripts (a leading / is the page's directory, as Vite serves it), and Nest's
// nest-cli.json sourceRoot/entryFile; a published package's main and exports name library modules, not a program's
// entry (entryTarget.program). A published package's (named, not private) main and exports modules expose
// their exports to the outside world; the names they re-export reach the declaring modules through the
// headers' re-export facts.
func (p *plan) findEntries() {
	p.mainFile, p.outside = map[int]bool{}, map[int]map[string]bool{}
	var seeds []int
	for _, pp := range sortedKeys(p.m.pkgs) {
		pk := p.m.pkgs[pp]
		if pk.err != "" {
			continue
		}
		published := pk.name != "" && !pk.private
		for _, t := range pk.entryTargets() {
			f, ok := p.entryFile(pk.dir, t.path)
			if !ok {
				continue
			}
			if t.program(published) {
				p.mainFile[f] = true
			}
			if published && t.field != fieldBin {
				seeds = append(seeds, f)
			}
		}
	}
	for _, mp := range sortedKeys(p.m.content) {
		dir := dirOf(mp)
		switch path.Base(mp) {
		case "index.html":
			for _, src := range moduleScripts(string(p.m.content[mp])) {
				t := strings.TrimPrefix(src, "./")
				if strings.HasPrefix(src, "/") {
					t = src[1:]
				}
				if f, ok := p.byPath[join(dir, t)]; ok && p.headers[f] != nil {
					p.mainFile[f] = true
				}
			}
		case "nest-cli.json":
			root, entry := "src", "main"
			if v, err := npm.ParseJSON(p.m.content[mp]); err == nil {
				if s, ok := v.StringAt("sourceRoot"); ok {
					root = s
				}
				if s, ok := v.StringAt("entryFile"); ok {
					entry = s
				}
			}
			if f, ok := p.byPath[join(dir, root+"/"+entry+".ts")]; ok && p.headers[f] != nil {
				p.mainFile[f] = true
			}
		}
	}
	p.reach(seeds)
}

// moduleScripts are the src of a page's <script type="module"> tags (a remote URL is no file of the checkout).
func moduleScripts(html string) []string {
	var out []string
	for _, tag := range scriptTag.FindAllStringSubmatch(html, -1) {
		typ, src := "", ""
		for _, a := range scriptAttr.FindAllStringSubmatch(tag[1], -1) {
			v := a[3] + a[4] + a[5]
			switch strings.ToLower(a[1]) {
			case "type":
				typ = v
			case "src":
				src = v
			}
		}
		if typ == "module" && src != "" && !strings.Contains(src, "//") {
			out = append(out, src)
		}
	}
	return out
}

// entryField is the package.json field that names an entry module.
type entryField uint8

const (
	fieldMain    entryField = iota + 1 // main
	fieldBin                           // bin: a command
	fieldExports                       // exports: what an import of the package resolves to
)

// entryTarget is one module a package.json names: its path, and the field naming it.
type entryTarget struct {
	path  string
	field entryField
}

// program reports whether the module is a program's entry, its initialiser the program's start (RoleMain), rather
// than a library's entry an importer loads (its initialiser RoleInit): a command (bin) is run; exports only says
// what an import resolves to, so it names library modules; main is what a published package's importers load
// (require of its name), and in a private or unnamed package — nothing outside imports it — the module node runs.
func (t entryTarget) program(published bool) bool {
	switch t.field {
	case fieldBin:
		return true
	case fieldMain:
		return !published
	case fieldExports:
		return false
	}
	return false
}

// entryTargets are the modules a package's main, bin and exports name, in field order.
func (pk *pkgJSON) entryTargets() []entryTarget {
	var out []entryTarget
	if pk.main != "" {
		out = append(out, entryTarget{path: pk.main, field: fieldMain})
	}
	var leaves func(v *npm.Value, field entryField)
	leaves = func(v *npm.Value, field entryField) {
		switch {
		case v == nil:
		case v.Kind == npm.KindString:
			out = append(out, entryTarget{path: v.Str, field: field})
		case v.Kind == npm.KindObject:
			for _, x := range v.Vals {
				leaves(x, field)
			}
		case v.Kind == npm.KindArray:
			for _, x := range v.Items {
				leaves(x, field)
			}
		}
	}
	leaves(pk.bin, fieldBin)
	leaves(pk.exports, fieldExports)
	return out
}

// entryFile is the source file a package entry names: the file itself, or the source of the build output it is.
func (p *plan) entryFile(dir, target string) (int, bool) {
	t := join(dir, strings.TrimPrefix(target, "./"))
	if f, ok := p.byPath[t]; ok && p.headers[f] != nil {
		return f, true
	}
	if h, ok := p.m.built(t, viewTypes); ok {
		if f, ok := p.byPath[h.path]; ok && p.headers[f] != nil {
			return f, true
		}
	}
	return 0, false
}

// reach marks the export names reachable from outside: every export of a seed, then through each module's
// re-exports (export … from, export * and local exports of imported bindings) the names of the modules they
// name, under the configuration that publishes the module.
func (p *plan) reach(seeds []int) {
	type item struct {
		file int
		name string
	}
	var queue []item
	add := func(f int, name string) {
		set := p.outside[f]
		if set == nil {
			set = map[string]bool{}
			p.outside[f] = set
		}
		if set[name] || set[allNames] {
			return
		}
		set[name] = true
		queue = append(queue, item{f, name})
	}
	for _, f := range seeds {
		add(f, allNames)
	}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		h := p.headers[it.file]
		ci := p.owner[it.file]
		target := func(k int) (int, bool) {
			for _, a := range p.res[ci][it.file][k].alts {
				if t, ok := p.byPath[a.path]; ok && p.headers[t] != nil {
					return t, true
				}
			}
			return 0, false
		}
		reexports(h, it.name, func(k int, name string) {
			if t, ok := target(k); ok {
				add(t, name)
			}
		})
	}
	for _, set := range p.outside {
		if set[allNames] {
			for n := range set {
				if n != allNames {
					delete(set, n)
				}
			}
		}
	}
}

// reexports calls next for each fact of a module through which it passes on export name (allNames: every one), with the
// name it has in the module the fact names: export … from, export *, and an export of an imported binding.
func reexports(h *header, name string, next func(fact int, name string)) {
	all := name == allNames
	for k, fc := range h.Facts {
		for _, bd := range fc.Bindings {
			switch {
			case fc.Form != formExport && fc.Form != formExportType:
				for _, e := range h.Exports {
					if e.Kind == "local:"+bd.Local && (all || e.Name == name) && bd.Imported != "*" {
						next(k, bd.Imported)
					}
				}
			case bd.Imported == "*" && bd.Local == "":
				if name != "default" {
					next(k, name) // export * never re-exports default
				}
			case bd.Imported == "*" && (all || bd.Local == name):
				next(k, allNames)
			case all || bd.Local == name:
				next(k, bd.Imported)
			}
		}
	}
}

// outsideText is a file's outside names for its key.
func (p *plan) outsideText(f int) string {
	var names []string
	for n := range p.outside[f] {
		names = append(names, n)
	}
	sort.Strings(names)
	main := "-"
	if p.mainFile[f] {
		main = "main"
	}
	return main + " " + strings.Join(names, ",")
}
