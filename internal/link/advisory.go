package link

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Advisories on library code. The run's OSV report (the dependency advisory lane's osv-scanner report
// over the checkout's lockfiles, osv.Read) lists advisories per locked (package, version). Each is stored as a fact on
// the library code it names in the generation: the affected callables' declarations when the advisory names symbols
// (a Go record's ecosystem_specific.imports[].symbols), the units of a package it names whole, or of the module when
// it names no package. Whether the repository reaches it is read from the library summaries at its calls
// (AdvisoryReach): an advisory's callables are never where a summary starts reading.

// advisoryVersion names the placement's code: raised when what the record states changes.
const advisoryVersion = "advisories 3"

// AdvisoryCode is the version of the code that places advisories: the record's name holds it.
func AdvisoryCode() ([32]byte, error) {
	v, err := Version()
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(append([]byte(advisoryVersion), v[:]...)), nil
}

// MaliciousHeld is an error naming the first held module version an advisory of advs lists as a malicious package
// (such a version is never fetched; one found held is refused); nil when none is held.
func MaliciousHeld(held string, advs []osv.Advisory, langs []lang.Language) error {
	for i := range advs {
		a := &advs[i]
		if !a.Malicious() {
			continue
		}
		lib, std, ok := lang.AdvisoryLibraryOf(langs, a.Package.Ecosystem, a.Package.Name, a.Package.Version)
		if !ok || std {
			continue
		}
		h, err := isHeld(held, lib.Ecosystem, lib.Module, lib.Version)
		if err != nil {
			return err
		}
		if h {
			return fmt.Errorf("%s %s@%s is held, and OSV lists it as a malicious package (%s): it is never fetched", lib.Ecosystem, lib.Module, lib.Version, a.IDs[0])
		}
	}
	return nil
}

// AdvisedSymbols are the library callables advisories advs name by symbol, each in the library the run's languages
// langs read its package as (PlaceAdvisories stores an advisory on the declaration of each): a language that
// declares only what the repository's code needs of a held package declares these too (lang.Libraries.Advised). An
// advisory of the standard library, or of an ecosystem no language reads, names none.
func AdvisedSymbols(advs []osv.Advisory, langs []lang.Language) []lang.LibrarySymbol {
	var out []lang.LibrarySymbol
	for i := range advs {
		a := &advs[i]
		lib, std, ok := lang.AdvisoryLibraryOf(langs, a.Package.Ecosystem, a.Package.Name, a.Package.Version)
		if !ok || std {
			continue
		}
		for _, im := range a.Imports {
			for _, sym := range im.Symbols {
				out = append(out, lang.LibrarySymbol{Library: lib, Pkg: im.Path, Symbol: sym})
			}
		}
	}
	return out
}

// isHeld reports whether the held directory holds a finished fetch of module version eco module@version.
func isHeld(held, eco, module, version string) (bool, error) {
	if held == "" {
		return false, nil
	}
	// A local version (osv.LocalVersion) is never fetched: OSV matching such a package by name (a workspace
	// package named like a malicious registry one) is not a fetched malicious package.
	if osv.LocalVersion(version) {
		return false, nil
	}
	dir, err := lang.HeldDir(held, eco, module, version)
	if err != nil {
		return false, nil // a version that names no directory (an address in its place) is held nowhere
	}
	_, ok, err := lang.HeldHash(dir)
	return ok, err
}

// PlaceAdvisories places the advisories advs in generation g (held: the run's held directory; langs: the run's
// languages, which name the library each advisory's package is): every advisory gets one
// row, every target one row per library unit holding it, and a target no unit holds one row with no unit and the
// reason (AdvisoryTargets).
func PlaceAdvisories(ctx context.Context, g *store.Generation, advs []osv.Advisory, held string, langs []lang.Language) (*model.AdvisoryRecord, error) {
	man := &g.Manifest
	units := &man.Units
	str := func(x model.StrIx) string { return man.Strings.At(x) }
	type version struct{ eco, module, version string }
	byPath := map[version]map[string][]uint32{} // a library module version's units by import path
	for u := range units.ImportPath {
		if units.Origin[u] != model.CodeOriginLibrary {
			continue
		}
		lr := units.Library[u]
		k := version{str(lr.Ecosystem), str(lr.Module), str(lr.Version)}
		if byPath[k] == nil {
			byPath[k] = map[string][]uint32{}
		}
		ip := model.PackageImportPath(str(units.ImportPath[u]))
		byPath[k][ip] = append(byPath[k][ip], uint32(u))
	}
	r := &model.AdvisoryRecord{}
	in := model.NewInterner(&r.Strings)
	opt := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	n, err := model.U32(len(advs), "advisories")
	if err != nil {
		return nil, err
	}
	r.Head.Advisories = n
	type target struct {
		kind     model.AdvisoryTargetKind
		pkg, sym string
		unit     uint32
		callable model.KeyHash
		reason   model.Reason
	}
	for ai := range advs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a := &advs[ai]
		lib, std, sliced := lang.AdvisoryLibraryOf(langs, a.Package.Ecosystem, a.Package.Name, a.Package.Version)
		module, ver := a.Package.Name, a.Package.Version
		if sliced {
			module, ver = lib.Module, lib.Version
		}
		r.Ecosystem, r.Module, r.Version = append(r.Ecosystem, in.Intern(a.Package.Ecosystem)), append(r.Module, in.Intern(module)), append(r.Version, in.Intern(ver))
		r.Severity, r.DatabaseSeverity = append(r.Severity, opt(a.Severity)), append(r.DatabaseSeverity, opt(a.DatabaseSeverity))
		name := func(k model.AdvisoryNameKind, s string) {
			r.Names.Advisory, r.Names.Kind, r.Names.Name = append(r.Names.Advisory, uint32(ai)), append(r.Names.Kind, k), append(r.Names.Name, in.Intern(s))
		}
		for _, s := range a.IDs {
			name(model.AdvisoryNameID, s)
		}
		for _, s := range a.Aliases {
			name(model.AdvisoryNameAlias, s)
		}
		for _, s := range a.Fixed {
			name(model.AdvisoryNameFixed, s)
		}
		var ts []target
		mv := byPath[version{lib.Ecosystem, module, ver}]
		// absent is why the generation holds no unit of a package of the advisory's module version
		absent := model.ReasonMissingDependency // the version is not held: its code is not there
		switch {
		case !sliced:
			absent = model.ReasonNotBuilt // no library slice of the ecosystem is built
		case std:
			absent = model.ReasonLibraryBodyNotImported // the standard library is never read: its code is never in the graph
		default:
			ok, err := isHeld(held, lib.Ecosystem, module, ver)
			if err != nil {
				return nil, err
			}
			if ok {
				absent = model.ReasonLibraryBodyNotImported // held, but no repository code imports the package
			}
		}
		if len(a.Imports) == 0 {
			paths := make([]string, 0, len(mv))
			for p := range mv {
				paths = append(paths, p)
			}
			sort.Strings(paths)
			for _, p := range paths {
				for _, u := range mv[p] {
					ts = append(ts, target{kind: model.AdvisoryTargetModule, unit: u})
				}
			}
			if len(ts) == 0 {
				ts = append(ts, target{kind: model.AdvisoryTargetModule, unit: model.NoIndex, reason: absent})
			}
		}
		for _, im := range a.Imports {
			us := mv[im.Path]
			if len(im.Symbols) == 0 {
				for _, u := range us {
					ts = append(ts, target{kind: model.AdvisoryTargetPackage, pkg: im.Path, unit: u})
				}
				if len(us) == 0 {
					ts = append(ts, target{kind: model.AdvisoryTargetPackage, pkg: im.Path, unit: model.NoIndex, reason: absent})
				}
				continue
			}
			byName := map[uint32]map[string]model.KeyHash{}
			for _, u := range us {
				ds, err := callableDecls(ctx, g, u)
				if err != nil {
					return nil, err
				}
				byName[u] = ds
			}
			for _, sym := range im.Symbols {
				placed := false
				for _, u := range us {
					if k, ok := byName[u][sym]; ok {
						ts = append(ts, target{kind: model.AdvisoryTargetCallable, pkg: im.Path, sym: sym, unit: u, callable: k})
						placed = true
					}
				}
				if !placed {
					// no unit of the package, or none of its units declares the symbol: no file of the package under
					// the run's configurations declares it (a build-constrained file, or a symbol of another version)
					why := absent
					if len(us) > 0 {
						why = model.ReasonConfiguration
					}
					ts = append(ts, target{kind: model.AdvisoryTargetCallable, pkg: im.Path, sym: sym, unit: model.NoIndex, reason: why})
				}
			}
		}
		for _, t := range ts {
			tt := &r.Targets
			tt.Advisory, tt.Kind = append(tt.Advisory, uint32(ai)), append(tt.Kind, t.kind)
			tt.Package, tt.Symbol = append(tt.Package, opt(t.pkg)), append(tt.Symbol, opt(t.sym))
			tt.Unit, tt.Callable, tt.Reason = append(tt.Unit, t.unit), append(tt.Callable, t.callable), append(tt.Reason, t.reason)
		}
	}
	return r, nil
}

// callableDecls are the callables library unit u declares, by the name an advisory's symbol gives ("F", "T.M"), with
// their declaration keys.
func callableDecls(ctx context.Context, g *store.Generation, u uint32) (map[string]model.KeyHash, error) {
	out := map[string]model.KeyHash{}
	fs := &g.Manifest.Files
	for fi := range fs.Unit {
		if fs.Unit[fi] != u {
			continue
		}
		f, err := g.Fragment(ctx, store.FileRow{Path: fs.Strings.At(fs.Path[fi]), Unit: u, Part: fs.Part[fi], Key: fs.File[fi]})
		if err != nil {
			return nil, err
		}
		d := &f.Decls
		for x, k := range d.Kind {
			if k != model.DeclCallable || d.Name[x] == model.NoStr {
				continue
			}
			name := f.Strings.At(d.Name[x])
			if r := d.Recv[x]; r != model.NoStr && f.Strings.At(r) != "" {
				name = f.Strings.At(r) + "." + name
			}
			out[name] = d.Key[x]
		}
	}
	return out, nil
}
