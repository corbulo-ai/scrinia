package typescript

import (
	"context"
	"fmt"

	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// StandardInput are the Standard types' inputs: the TypeScript lib files by file name (lib.es5.d.ts) and the
// @types/node files, package-relative (its typesVersions copies for older TypeScript versions excluded).
type StandardInput struct {
	Libs map[string][]byte
	Node map[string][]byte
}

// StandardLib is one lib file of the translation: its name, file and the libs it references.
type StandardLib struct {
	Name, File string
	Refs       []string
}

// StandardOutput is the Standard types' translation.
type StandardOutput struct {
	Libs      []StandardLib
	NodeFiles []string // the @types/node files read
	NodeRefs  []string // the libs @types/node references
	Decls     int
	Gaps      []stubs.Gap
	Record    []byte
}

// Standard module identities of the record's global surfaces: a lib's or @types/node's
// global values are the surface "lib:<name>" ("node:globals"); its global types the same with "#types".
const (
	stdLibPrefix   = "lib:"
	stdNodeGlobals = "node:globals"
	stdTypesSuffix = "#types"
)

// libName is a lib file's name as configurations and references name it ("lib" for lib.d.ts).
func libName(file string) string {
	n := strings.TrimSuffix(strings.TrimPrefix(file, "lib."), ".d.ts")
	if file == "lib.d.ts" {
		return "lib"
	}
	return n
}

// BuildStandard translates the lib files and @types/node together: every top-level declaration of a script file is
// a global (globalThis), as are declare global members; declare module "x" of a Node built-in is node:x. The record
// holds each lib's global values and types, @types/node's globals and every built-in module's export surface.
func (l *Language) BuildStandard(ctx context.Context, in StandardInput) (StandardOutput, error) {
	// never an earlier artifact, and no translator version: the records (a callable's body key) rest on their
	// content only, so a front-end edit leaves the artifact as it is
	l = &Language{grammars: l.grammars, seen: &seenLibraries{}}
	src := memSource{stubRootConfig: []byte(`{"compilerOptions": {"noLib": true, "types": [], "target": "esnext", "module": "esnext", "moduleResolution": "bundler"}}`)}
	for f, b := range in.Libs {
		if !strings.HasPrefix(f, "lib.") || !strings.HasSuffix(f, ".d.ts") || strings.Contains(f, "/") {
			return StandardOutput{}, fmt.Errorf("%s is no lib file", f)
		}
		src["lib/"+f] = b
	}
	var out StandardOutput
	for _, rel := range sortedKeys(in.Node) {
		if d, _, ok := dialectOf(rel); ok && d == DialectDeclaration {
			src["node/"+rel] = in.Node[rel]
			out.NodeFiles = append(out.NodeFiles, rel)
		}
	}
	r, err := l.memTranslate(ctx, src)
	if err != nil {
		return out, err
	}
	p := r.plan
	h := newStubHome()
	frags := map[string]*model.FileFragment{}
	refs := map[string]map[string]bool{}
	for _, path := range sortedKeys(src) {
		fi, ok := p.byPath[path]
		if !ok || path == stubRootConfig {
			continue
		}
		f, err := viewFragment(r.fragments[path])
		if err != nil {
			return out, fmt.Errorf("%s: %w", path, err)
		}
		frags[path] = f
		h.files[path] = "npm:@types/node//" + strings.TrimPrefix(path, "node/")
		if strings.HasPrefix(path, "lib/") {
			h.files[path] = stdLibPrefix + libName(strings.TrimPrefix(path, "lib/")) + "//"
		}
		if p.isScript(fi) {
			h.scripts[path] = true
		}
		h.global(path, f)
		ambientModules(h, path, f)
		owner := "node"
		if strings.HasPrefix(path, "lib/") {
			owner = libName(strings.TrimPrefix(path, "lib/"))
		}
		for _, d := range p.headers[fi].Directives {
			if d.Name == "reference-lib" {
				if refs[owner] == nil {
					refs[owner] = map[string]bool{}
				}
				refs[owner][strings.ToLower(d.Value)] = true
			}
		}
	}
	modules := nodeModules(frags, h) // before any identity is published: an export = namespace adds its prefix
	rec := &stubRecord{}
	globals := map[string]*surface{}
	gaps := map[[2]string]int{}
	for fi, path := range sortedKeys(frags) {
		f := frags[path]
		module := stdNodeGlobals
		if strings.HasPrefix(path, "lib/") {
			name := libName(strings.TrimPrefix(path, "lib/"))
			module = stdLibPrefix + name
			out.Libs = append(out.Libs, StandardLib{Name: name, File: strings.TrimPrefix(path, "lib/"), Refs: sortedKeys(refs[name])})
		}
		globalNames(f, h.scripts[path], module, globals)
		rec.decls = append(rec.decls, indexDecls(fi, f, path, h)...)
		out.Decls += len(f.Decls.Kind)
		for k := range f.Unresolveds.Kind {
			gaps[[2]string{"unresolved " + f.Unresolveds.Kind[k].String(), f.Unresolveds.Reason[k].String()}]++
		}
		for k := range f.Opaques.Kind {
			gaps[[2]string{"opaque " + f.Opaques.Kind[k].String(), f.Opaques.Reason[k].String()}]++
		}
	}
	out.NodeRefs = sortedKeys(refs["node"])
	for _, path := range sortedKeys(frags) {
		h.rewriteFragment(frags[path])
		rec.frags = append(rec.frags, frags[path])
	}
	for _, m := range sortedKeys(globals) {
		globals[m].hash = surfaceHash(globals[m])
		rec.surfaces = append(rec.surfaces, globals[m])
	}
	for _, m := range sortedKeys(modules) {
		rec.surfaces = append(rec.surfaces, h.mapSurface(m, modules[m]))
	}
	for ui := range p.units {
		ts, err := viewTypeSurface(r.units[ui])
		if err != nil {
			return out, err
		}
		if ts != nil {
			h.rewriteSurface(ts)
			rec.types = append(rec.types, ts)
		}
	}
	for _, k := range sortedGapKeys(gaps) {
		out.Gaps = append(out.Gaps, stubs.Gap{Kind: k[0], Reason: k[1], N: gaps[k]})
	}
	out.Record, err = rec.encode()
	return out, err
}

// globalNames adds a fragment's global declarations to module's value and type surfaces: a script's top-level
// declarations and every file's declare global members, each named (globalThis, name).
func globalNames(f *model.FileFragment, script bool, module string, into map[string]*surface) {
	d := &f.Decls
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	scopes := globalScopes(f)
	for i := range d.Kind {
		top := script && d.Parent[i] == model.NoDecl && d.Recv[i] == model.NoStr
		scope, inGlobal := scopes[d.Parent[i]]
		inGlobal = inGlobal && at(d.Recv[i]) == scope
		name := at(d.Name[i])
		if (!top && !inGlobal) || name == "" || d.Kind[i] == model.DeclImport {
			continue
		}
		value, typ := spaces(d.Kind[i], d.Sub[i])
		sym := translate.SymSpec{Kind: symKind(d.Kind[i], d.Sub[i]), Pkg: "globalThis", Name: name}
		for _, sp := range []struct {
			on bool
			m  string
		}{{value, module}, {typ, module + stdTypesSuffix}} {
			if !sp.on {
				continue
			}
			sf, ok := into[sp.m]
			if !ok {
				sf = &surface{path: sp.m, names: map[string]exportTarget{}}
				into[sp.m] = sf
			}
			if _, dup := sf.names[name]; !dup {
				sf.names[name] = exportTarget{outcome: exExact, sym: sym, typeOnly: !value}
			}
		}
	}
}

// spaces are the declaration spaces a declaration of kind and sub-kind binds its name in: a value (variables,
// functions, classes, enums, namespaces) and a type (classes, interfaces, aliases, enums, namespaces); a base row
// (anonymous) binds none.
func spaces(kind model.DeclKind, sub uint8) (value, typ bool) {
	switch kind {
	case model.DeclVariable, model.DeclCallable:
		return true, false
	case model.DeclNamespace:
		return true, true
	case model.DeclTypeDecl:
		switch model.TypeDeclKind(sub) {
		case model.TypeDeclClass, model.TypeDeclEnum:
			return true, true
		case model.TypeDeclStruct, model.TypeDeclInterface, model.TypeDeclDefined, model.TypeDeclAlias, model.TypeDeclInvalid, model.TypeDeclEvent, model.TypeDeclError:
		}
		return false, true
	case model.DeclInvalid, model.DeclImport, model.DeclTypeParam, model.DeclField, model.DeclParam, model.DeclResult, model.DeclVariant,
		model.DeclBase:
	}
	return false, false
}
