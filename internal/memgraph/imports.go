package memgraph

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// File imports, read in the pass over the published files' declarations (constants.go):
//   - a file whose fragment states its imports (model.UnitImportsStated) holds the attribute imports: each DeclImport
//     row's target, the unit it imports (its package path: a Go package, a TypeScript, Solidity or Python module's
//     file, a C or C++ header) or, for an import of one member, the member's symbol key; importCount how many. A
//     file whose fragment does not state them (one written before the model stated it) holds neither, and holds
//     importsUnrecorded: which files it imports is not recorded, which is not "imports nothing".
//   - FamFileImport is a file → each repository file an import of it names: the file whose path is the package path
//     it imports, or for a member the file whose path is the member's package (a module that is a file: a
//     TypeScript or Python module's), else the file declaring the member (the callable or declaration node holding
//     the member's identity key, N1: the same name the import's symbol states). An import of a package whose files are a unit of
//     their own (a Go package) names no file; nor does a member no held node is (a package variable).

// FamFileImport is a file → each repository file its recorded imports name (above).
const FamFileImport graphaccess.Family = 95

func init() {
	Families = append(Families, FamFileImport)
	familyNames[FamFileImport] = "file-import"
	familyDecls[FamFileImport] = famDecl{Fanout: PerNode, Pairs: []pair{{KindFile, KindFile}}}
	recorded := func(gr *Graph, n uint32) bool {
		if gr.Kinds[n] != KindFile {
			return false
		}
		_, ok := gr.fileImports[n-gr.fileBase]
		return ok
	}
	registerAttrs(&heldAttr{Name: "imports", Carriers: kinds(KindFile), Has: recorded,
		Keys: func(gr *Graph, n uint32, visit func(string)) {
			if recorded(gr, n) {
				for _, p := range gr.fileImports[n-gr.fileBase] {
					visit(p)
				}
			}
		}},
		// importCount is how many imports the file declares, held where they are recorded (0 is "imports nothing")
		&heldAttr{Name: "importCount", Carriers: kinds(KindFile), Has: recorded, Num: func(gr *Graph, n uint32) (uint32, bool) {
			if !recorded(gr, n) {
				return 0, false
			}
			return uint32(len(gr.fileImports[n-gr.fileBase])), true
		}},
		// importsUnrecorded marks a file with declarations whose fragment does not state its imports: what it imports
		// is not recorded, so no answer over imports is complete at it
		&heldAttr{Name: "importsUnrecorded", Carriers: kinds(KindFile),
			Has: func(gr *Graph, n uint32) bool { return gr.Kinds[n] == KindFile && gr.importsUnrecorded[n-gr.fileBase] },
			Num: func(gr *Graph, n uint32) (uint32, bool) {
				return 1, gr.Kinds[n] == KindFile && gr.importsUnrecorded[n-gr.fileBase]
			}})
}

// importTarget is one import of file row from: the package path it imports, or the member's identity key and the
// package it is named under.
type importTarget struct {
	from      uint32
	name, pkg string
	member    bool
}

// fileImportRows records the import declarations of fragment f, file row r, when the fragment states them: each the
// unit it imports (its package path), or for an import of one member the member's symbol key; sorted, once each.
// Each is also kept in gr.importTargets, for fileImportEdges.
func (gr *Graph) fileImportRows(r uint32, f *model.FileFragment) {
	if f.Header.Semantics&model.UnitImportsStated == 0 {
		// a library slice states no imports (only the called part of the dependency is read): a repository file's
		// fragment without them is one written before the model stated them
		if o := gr.g.Manifest.Units.Origin; int(gr.g.Manifest.Files.Unit[r]) >= len(o) || o[gr.g.Manifest.Files.Unit[r]] != model.CodeOriginLibrary {
			gr.importsUnrecorded[r] = true
		}
		return
	}
	d, sy := &f.Decls, &f.Syms
	targeted, seen := map[string]bool{}, map[string]bool{}
	out := []string{}
	for x, k := range d.Kind {
		if k != model.DeclImport || d.Target[x] == model.NoSym || int(d.Target[x]) >= len(sy.Name) {
			continue
		}
		s := d.Target[x]
		t := importTarget{from: r, member: sy.Kind[s] != model.SymPackage}
		if t.member {
			// one member of a unit (an import of a name, a re-export)
			var ok bool
			if t.name, ok = fragSymKey(f, s); !ok {
				continue
			}
			t.pkg = f.Strings.At(sy.Pkg[s])
		} else if sy.Pkg[s] != model.NoStr {
			t.name = f.Strings.At(sy.Pkg[s])
		}
		if t.name == "" || targeted[t.name] {
			continue
		}
		targeted[t.name] = true
		gr.importTargets = append(gr.importTargets, t)
		// the attribute names the import path (Unit.package's name): a package two checkout directories declare is
		// identified inside the index by its path, a NUL and its directory (model.PackageID), which no answer shows
		shown := publishedImport(t)
		if seen[shown] {
			continue
		}
		seen[shown] = true
		out = append(out, shown)
	}
	sort.Strings(out)
	gr.fileImports[r] = out
}

// publishedImport is import t as the imports attribute names it: the import path of the package it imports
// (model.PackageImportPath), or for a member the member's key under its package's import path.
func publishedImport(t importTarget) string {
	if !t.member {
		return model.PackageImportPath(t.name)
	}
	if rest, ok := strings.CutPrefix(t.name, t.pkg); ok {
		return model.PackageImportPath(t.pkg) + rest
	}
	return t.name
}

// fileImportEdges are the FamFileImport rows of every recorded import that names a repository file, once per pair of
// files; read after the identity keys are held (holdKeys), which name the members.
func (gr *Graph) fileImportEdges() []row {
	targets := gr.importTargets
	gr.importTargets = nil
	if len(targets) == 0 {
		return nil
	}
	ft := &gr.g.Manifest.Files
	byPath := map[string][]uint32{} // file nodes by path
	for r := range ft.Path {
		p := ft.Strings.At(ft.Path[r])
		byPath[p] = append(byPath[p], gr.fileBase+uint32(r))
	}
	wanted := map[string][]uint32{} // each member key imported → the file nodes declaring it
	for _, t := range targets {
		if t.member {
			wanted[t.name] = nil
		}
	}
	for n, k := range gr.keys {
		if _, ok := wanted[k]; !ok {
			continue
		}
		switch gr.Kinds[n] {
		case KindCallable:
			if gr.Fn(n) {
				wanted[k] = append(wanted[k], gr.fns[n].fileNode)
			}
		case KindDecl:
			p, ok := gr.declPlaces[n]
			if !ok {
				continue
			}
			for _, f := range byPath[p.file] {
				if ft.Unit[f-gr.fileBase] == gr.decl[n-gr.declBase].Unit {
					wanted[k] = append(wanted[k], f)
				}
			}
		}
	}
	var out []row
	seen := map[[2]uint32]bool{}
	for _, t := range targets {
		to := byPath[t.name]
		if t.member {
			// a member of a module that is a file (named under the file's path), else the file declaring it
			if to = byPath[t.pkg]; len(to) == 0 {
				to = wanted[t.name]
			}
		}
		from := gr.fileBase + t.from
		for _, f := range to {
			if f != from && !seen[[2]uint32{from, f}] {
				seen[[2]uint32{from, f}] = true
				out = append(out, row{from: from, to: f, fam: FamFileImport})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].from != out[j].from {
			return out[i].from < out[j].from
		}
		return out[i].to < out[j].to
	})
	return out
}
