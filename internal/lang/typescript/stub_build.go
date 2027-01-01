package typescript

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
)

// StubPackage is one npm package to translate: the name consumers import it by and its
// files, paths relative to the package (package.json included). Only package.json and declaration files are read.
type StubPackage struct {
	Name  string
	Files map[string][]byte
}

// StubOutput is one package's translation: its entries, the files they reach, what they need from outside the
// package, what could not be established, and the record the stub artifact holds.
type StubOutput struct {
	Name    string
	Entries []stubs.Entry
	Files   []string // package.json and the declaration files the entries reach, package-relative
	Deps    []string // packages the declarations import or reference outside the package
	Missing []string // of Deps, those no package of the build provides
	Decls   int
	Gaps    []stubs.Gap
	Globals []string // UMD globals its entries declare: "name module"
	Shared  []string // declarations several entries export, published at the first
	Dropped []string // exports keys no declaration file resolves for, with the reason
	Record  []byte
}

// Files of the stub checkout besides the packages: a root workspace linking every package by its name, a root
// configuration resolving as a bundler does (conditions import and types; target ES2022, so its full default lib;
// no automatic @types: a package's declarations see @types/node only through their own reference), and a consumer
// importing every entry.
const (
	stubRootManifest = "package.json"
	stubRootConfig   = "tsconfig.json"
	stubConsumer     = "consumer.ts"
	stubConfigText   = `{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler", "target": "es2022", "types": [], "noEmit": true}}`
)

// stubBuild is one build's checkout and what it found.
type stubBuild struct {
	pkgs    []StubPackage
	src     memSource
	entries map[string][]stubEntry // package → entries
	decls   map[string][]string    // package → its declaration files, package-relative
	dropped map[string][]string    // package → exports keys no declaration file resolves for, with the reason
}

// BuildStubs translates packages together (one may re-export or name another's declarations): each package's
// entries are resolved as a consumer's imports, the declaration files they reach are translated by the language's
// own declaration translator, and each package's record holds its entries' export surfaces, its fragments and its
// type surfaces with every identity published (stubHome).
func (l *Language) BuildStubs(ctx context.Context, pkgs []StubPackage) ([]StubOutput, error) {
	if l.std == nil {
		return nil, fmt.Errorf("a stub build needs the Standard types (NewWithStandard)")
	}
	// never an earlier artifact, and no translator version: the records (a callable's body key) rest on their
	// content only, so a front-end edit leaves the artifact as it is
	l = &Language{grammars: l.grammars, std: l.std, seen: &seenLibraries{}}
	b := &stubBuild{pkgs: pkgs, src: memSource{}, entries: map[string][]stubEntry{}, decls: map[string][]string{},
		dropped: map[string][]string{}}
	if err := b.checkout(); err != nil {
		return nil, err
	}
	reach, missing, err := b.resolveEntries(ctx, l)
	if err != nil {
		return nil, err
	}
	src := memSource{stubRootManifest: b.src[stubRootManifest], stubRootConfig: b.src[stubRootConfig]}
	for _, p := range pkgs {
		src[p.Name+"/package.json"] = b.src[p.Name+"/package.json"]
	}
	for f := range reach {
		src[f] = b.src[f]
	}
	r, err := l.memTranslate(ctx, src)
	if err != nil {
		return nil, err
	}
	return b.outputs(r, reach, missing)
}

// checkout lays the packages out at their names, linked by a root workspace.
func (b *stubBuild) checkout() error {
	var members []string
	seen := map[string]bool{}
	for _, p := range b.pkgs {
		if seen[p.Name] || p.Name == "" {
			return fmt.Errorf("stub package %q is empty or listed twice", p.Name)
		}
		seen[p.Name] = true
		members = append(members, strconv.Quote(p.Name))
		pj, ok := p.Files["package.json"]
		if !ok {
			return fmt.Errorf("stub package %s has no package.json", p.Name)
		}
		pj, err := renamed(pj, p.Name)
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name, err)
		}
		b.src[p.Name+"/package.json"] = pj
		for _, rel := range sortedKeys(p.Files) {
			if d, _, ok := dialectOf(rel); ok && d == DialectDeclaration && !inNodeModules(rel) {
				b.src[p.Name+"/"+rel] = p.Files[rel]
				b.decls[p.Name] = append(b.decls[p.Name], rel)
			}
		}
		pk := readPackageJSON(p.Name+"/package.json", pj)
		if pk.err != "" {
			return fmt.Errorf("stub package %s: %s", p.Name, pk.err)
		}
		b.entries[p.Name] = stubEntries(p.Name, pk, b.decls[p.Name])
	}
	b.src[stubRootManifest] = []byte(`{"name": "stub-checkout", "private": true, "workspaces": [` + strings.Join(members, ", ") + `]}`)
	b.src[stubRootConfig] = []byte(stubConfigText)
	var imports strings.Builder
	for _, p := range b.pkgs {
		for _, e := range b.entries[p.Name] {
			imports.WriteString("import " + strconv.Quote(e.spec) + ";\n")
		}
	}
	b.src[stubConsumer] = []byte(imports.String())
	return nil
}

// owner is the package a file of the checkout belongs to ("" for the root files).
func (b *stubBuild) owner(path string) string {
	best := ""
	for _, p := range b.pkgs {
		if strings.HasPrefix(path, p.Name+"/") && len(p.Name) > len(best) {
			best = p.Name
		}
	}
	return best
}

// resolveEntries resolves the consumer's import of every entry (the type view's file), and walks the declaration
// files they reach. missing are, per package, the bare specifiers its reachable files import that nothing provides.
func (b *stubBuild) resolveEntries(ctx context.Context, l *Language) (reach map[string]bool, missing map[string]map[string]bool, err error) {
	p, _, err := l.memPlan(ctx, b.src)
	if err != nil {
		return nil, nil, err
	}
	f, ok := p.byPath[stubConsumer]
	if !ok {
		return nil, nil, fmt.Errorf("the stub consumer is not planned")
	}
	facts := p.headers[f].Facts
	k := 0
	var queue []string
	for _, pkg := range b.pkgs {
		es := b.entries[pkg.Name]
		var kept []stubEntry
		for _, e := range es {
			if k >= len(facts) || facts[k].Spec != e.spec {
				return nil, nil, fmt.Errorf("the stub consumer's import %d is not %s", k, e.spec)
			}
			o := p.res[p.owner[f]][f][k]
			k++
			if len(o.alts) == 0 || b.owner(o.alts[0].path) != pkg.Name {
				b.dropped[pkg.Name] = append(b.dropped[pkg.Name], fmt.Sprintf("%s: %s %s", e.spec, o.reason, o.detail))
				continue
			}
			e.file = o.alts[0].path
			e.via = strings.TrimSpace("exports " + e.key + " " + o.alts[0].key + " " + o.method)
			if pkgExports(b.src, pkg.Name) == nil {
				e.via = strings.TrimSpace(o.alts[0].key + " " + o.method)
			}
			kept = append(kept, e)
			queue = append(queue, e.file)
		}
		b.entries[pkg.Name] = kept
	}
	reach = map[string]bool{}
	missing = map[string]map[string]bool{}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		if reach[x] {
			continue
		}
		reach[x] = true
		fi, ok := p.byPath[x]
		if !ok {
			return nil, nil, fmt.Errorf("%s is reached but not planned", x)
		}
		for k, o := range p.res[p.owner[fi]][fi] {
			for _, a := range o.alts {
				if b.owner(a.path) != "" && !reach[a.path] {
					queue = append(queue, a.path)
				}
			}
			if spec := p.headers[fi].Facts[k].Spec; len(o.alts) == 0 && isBare(spec) && o.kind == outUnresolved {
				name, _ := splitPackage(spec)
				if missing[b.owner(x)] == nil {
					missing[b.owner(x)] = map[string]bool{}
				}
				missing[b.owner(x)][name] = true
			}
		}
	}
	return reach, missing, nil
}

// pkgExports is a package's "exports" (nil without).
func pkgExports(src memSource, name string) *npm.Value {
	pk := readPackageJSON(name+"/package.json", src[name+"/package.json"])
	return pk.exports
}

// deps are the packages a package's reachable files reach outside it, and those nothing provides.
func (b *stubBuild) deps(r *memRun, name string, missing map[string]bool) (deps, absent []string) {
	p := r.plan
	set := map[string]bool{}
	for path, fi := range p.byPath {
		if b.owner(path) != name {
			continue
		}
		for _, o := range p.res[p.owner[fi]][fi] {
			for _, a := range o.alts {
				if q := b.owner(a.path); q != "" && q != name {
					set[q] = true
				}
			}
		}
	}
	for m := range missing {
		set[m] = true
		absent = append(absent, m)
	}
	sort.Strings(absent)
	return sortedKeys(set), absent
}
