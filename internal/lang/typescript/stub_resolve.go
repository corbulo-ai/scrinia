package typescript

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// stubIndex serves the stub artifact at index time: every package's entry surfaces,
// decoded once when the language is made.
type stubIndex struct {
	a        *stubs.Artifact
	surfaces map[string]*surface // entry module → its export surface
	decls    *tindex             // every package's declarations by published identity (body typing): one index, so a
	// declare module 'x' augmentation in another package (vitest's of @vitest/expect's Assertion) merges in
}

// newStubIndex decodes every record's entry surfaces; a record that does not decode is an error (the artifact is
// checked by its staleness test, so this is corruption).
func newStubIndex(a *stubs.Artifact) (*stubIndex, error) {
	x := &stubIndex{a: a, surfaces: map[string]*surface{}, decls: &tindex{decls: map[tname][]tloc{}, owners: map[[2]string]bool{}}}
	for _, p := range a.Header.Packages {
		_, data, ok := a.Package(p.Name)
		if !ok {
			return nil, fmt.Errorf("stub package %s is listed but not served", p.Name)
		}
		ti, err := indexRecord(data, []byte(a.Header.Names))
		if err != nil {
			return nil, fmt.Errorf("stub package %s: %w", p.Name, err)
		}
		x.decls.merge(ti)
		sfs, err := decodeStubSurfaces(data, []byte(a.Header.Names))
		if err != nil {
			return nil, fmt.Errorf("stub package %s: %w", p.Name, err)
		}
		for _, e := range p.Entries {
			sf, ok := sfs[e.Module]
			if !ok {
				return nil, fmt.Errorf("stub package %s has no surface for its entry %s", p.Name, e.Module)
			}
			x.surfaces[e.Module] = sf
		}
	}
	return x, nil
}

// surface is an entry module's stub surface (nil when no stub serves it, or the language runs without stubs).
func (x *stubIndex) surface(module string) *surface {
	if x == nil {
		return nil
	}
	return x.surfaces[module]
}

// types are the stubs' declarations when a stub serves the package npm identity pkg (an entry module, or a file of
// a package npm:<package>//<path>) belongs to; nil otherwise.
func (x *stubIndex) types(pkg string) *tindex {
	if x == nil {
		return nil
	}
	spec, _, _ := strings.Cut(strings.TrimPrefix(pkg, "npm:"), "//")
	name, _ := splitPackage(spec)
	if _, _, ok := x.a.Package(name); !ok {
		return nil
	}
	return x.decls
}

// stubbed resolves a bare specifier nothing in the checkout provides to its stub (Known tier): the outcome is a stub
// of the entry module, completeness Exact when the stub is of the version the importer's lockfile records for the
// package the declarations come from, Open with StubVersion for another version or no lockfile entry. A package
// the artifact holds without this entry stays MissingDependency, the detail naming the stub.
func (r *resolver) stubbed(file string, f fact, o outcome) outcome {
	unprovided := o.kind == outUnresolved && o.reason == model.ReasonMissingDependency
	// a held package that ships JavaScript and no declarations (express 4 without @types/express in the checkout)
	// provides the run-time module only: the stub still types it
	untyped := o.kind == outExact && len(o.alts) == 1 && strings.HasPrefix(o.alts[0].path, "@lib/") && !isDeclarationFile(o.alts[0].path)
	if r.stubs == nil || !unprovided && !untyped || !isBare(f.Spec) || f.Form == formReferencePath || f.Form == formReferenceTypes {
		return o
	}
	s, ok := r.stubs.a.Lookup("npm:" + f.Spec)
	if !ok {
		name, _ := splitPackage(f.Spec)
		if p, _, held := r.stubs.a.Package(name); held {
			o.detail = joinDetail(o.detail, "the stub of "+p.Name+"@"+p.Version+" has no entry "+f.Spec)
		}
		return o
	}
	p := s.Package
	out := outcome{kind: outStub, method: "stub", detail: fmt.Sprintf("stub %s@%s %s", p.Name, p.Version, s.SHA)}
	if p.TypesFrom != "" {
		out.detail = fmt.Sprintf("stub %s@%s (%s) %s", p.Name, p.Version, p.TypesFrom, s.SHA)
	}
	types := p.TypesPackage()
	pk := r.m.nearestPackage(file)
	locked := ""
	if pk != nil {
		locked, _ = r.m.locks.Locked(pk.dir, types, pk.deps[types])
	}
	out.locked = locked
	if locked != p.Version {
		out.reason = model.ReasonStubVersion
		out.detail += " (locked " + types + "@" + locked + ")"
	}
	return out
}
