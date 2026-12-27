package rust

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
)

// StdGenerator is the version of the standard-library shapes' generation: it changes when the output for the same
// inputs changes.
const StdGenerator = "rsstubgen-std/5"

// stdCrates are the standard library's crates the shapes hold, in dependency order.
var stdCrates = []string{"core", "alloc", "std"}

// stdAtoms are the cfg options that hold for x86_64-unknown-linux-gnu as rustc sets them, with panic=unwind, no
// debug assertions and the crates' library build (not their tests); any other option does not hold.
var stdAtoms = []string{"unix", `target_os="linux"`, `target_family="unix"`, `target_arch="x86_64"`,
	`target_pointer_width="64"`, `target_env="gnu"`, `target_endian="little"`, `target_vendor="unknown"`,
	`target_has_atomic="8"`, `target_has_atomic="16"`, `target_has_atomic="32"`, `target_has_atomic="64"`,
	`target_has_atomic="ptr"`, `target_has_atomic_load_store="8"`, `target_has_atomic_load_store="16"`,
	`target_has_atomic_load_store="32"`, `target_has_atomic_load_store="64"`, `target_has_atomic_load_store="ptr"`,
	`panic="unwind"`, `target_feature="sse"`, `target_feature="sse2"`, `target_feature="fxsr"`, `relocation_model="pic"`,
	`target_abi=""`, `target_thread_local`,
	// rustc also sets the atomic keys without a value when the target has any width (core's
	// #[cfg(target_has_atomic_load_store)] atomic_int!), and the primitive alignments `--print cfg` lists
	`target_has_atomic`, `target_has_atomic_load_store`, `target_has_atomic_primitive_alignment="8"`,
	`target_has_atomic_primitive_alignment="16"`, `target_has_atomic_primitive_alignment="32"`,
	`target_has_atomic_primitive_alignment="64"`, `target_has_atomic_primitive_alignment="ptr"`}

// StdShapes generates the standard library's shapes from the toolchain's library source (library/ of rust-src):
// every .rs file and manifest of core, alloc and std, walked as one workspace.
func (l *Language) StdShapes(ctx context.Context, library, toolchain string) (shapes.Header, [][]byte, error) {
	var paths []string
	for _, c := range stdCrates {
		ps, err := sourceFiles(library, filepath.Join(library, c))
		if err != nil {
			return shapes.Header{}, nil, err
		}
		paths = append(paths, ps...)
	}
	out, err := l.generateShapes(ctx, library, paths, stdAtoms, nil)
	if err != nil {
		return shapes.Header{}, nil, err
	}
	h := shapes.Header{Generator: StdGenerator, Translator: l.Translator(), Toolchain: toolchain, Target: shapes.Target,
		Format: shapes.Format}
	var blobs [][]byte
	var deps []string
	for _, c := range out {
		b, err := encodeShape(c)
		if err != nil {
			return shapes.Header{}, nil, err
		}
		cr := shapes.Crate{Name: c.name, Version: releaseOf(toolchain), Source: "rust-src", Blob: len(blobs), Unexpanded: c.unexpanded,
			Deps: append([]string(nil), deps...)}
		for _, f := range c.files {
			cr.Files = append(cr.Files, shapes.File{Path: f.Path, SHA: f.SHA})
		}
		cr.InputDigest = inputDigest(cr.Files)
		h.Crates = append(h.Crates, cr)
		blobs = append(blobs, b)
		deps = append(deps, c.name)
	}
	if len(h.Crates) != len(stdCrates) {
		return shapes.Header{}, nil, fmt.Errorf("the library gave %d crates, want %v", len(h.Crates), stdCrates)
	}
	return h, blobs, nil
}

// inputDigest is the digest of a crate's input files (paths and hashes, in path order).
func inputDigest(files []shapes.File) string {
	sorted := append([]shapes.File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, f := range sorted {
		h.Write([]byte(f.Path + " " + f.SHA + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// releaseOf is the release in a rustc -V line ("rustc 1.99.1 (58cf8f9c3 2026-10-13)" -> "1.99.1").
func releaseOf(toolchain string) string {
	f := strings.Fields(toolchain)
	if len(f) < 2 {
		return toolchain
	}
	return f[1]
}

// CratesGenerator is the version of the crate stubs' generation.
const CratesGenerator = "rsstubgen-crates/5"

// CrateSpec is one crate version to stub: its name, version and the registry checksum a lockfile records.
type CrateSpec struct {
	Name, Version, Checksum string
}

// CrateShapes generates the stubs of crate versions from a cargo registry source directory (each crate version's
// sources at <registry>/<name>-<version>), in dependency order: a stub's dependencies among the specs resolve
// through their stubs (the highest generated version of the major line its manifest requires), std through the
// embedded std shapes. Every feature of a crate is taken as enabled (the code indexed against it compiles with the
// ones it uses; a feature's items are declarations, never a guess about a call): a crate's own presence
// conditions on features hold, every other option is the std target's.
func (l *Language) CrateShapes(ctx context.Context, registry, toolchain string, specs []CrateSpec) (shapes.Header, [][]byte, error) {
	type item struct {
		spec  CrateSpec
		dir   string
		m     *manifest
		deps  map[string]string // dependency package name → its requirement ("" when two disagree: not read)
		paths []string
	}
	var items []*item
	for _, s := range specs {
		dir := filepath.Join(registry, s.Name+"-"+s.Version)
		raw, err := os.ReadFile(filepath.Join(dir, manifestName))
		if err != nil {
			return shapes.Header{}, nil, fmt.Errorf("%s@%s is not in the registry cache: %w", s.Name, s.Version, err)
		}
		it := &item{spec: s, dir: dir, m: readManifest(manifestName, raw), deps: map[string]string{}}
		if it.m.err != "" {
			return shapes.Header{}, nil, fmt.Errorf("%s@%s: %s", s.Name, s.Version, it.m.err)
		}
		for _, k := range sortedNames(it.m.file.Dependencies) {
			d := it.m.file.Dependencies[k]
			name := k
			if d.Package != "" {
				name = d.Package
			}
			if prev, ok := it.deps[name]; ok && major(reqVersion(prev)) != major(reqVersion(d.Version)) {
				d.Version = "" // one package under two keys at two major lines (time's rand08 and rand09)
			}
			it.deps[name] = d.Version
		}
		if it.paths, err = sourceFiles(dir, dir); err != nil {
			return shapes.Header{}, nil, err
		}
		items = append(items, it)
	}
	// dependency order: a crate after every spec it depends on (by name), by repeated passes
	done := map[*item]bool{}
	byName := map[string][]*item{}
	for _, it := range items {
		byName[it.spec.Name] = append(byName[it.spec.Name], it)
	}
	var order []*item
	for len(order) < len(items) {
		progress := false
		for _, it := range items {
			if done[it] {
				continue
			}
			ready := true
			for dn, req := range it.deps {
				for _, d := range byName[dn] {
					// only the versions the requirement's major line selects are waited for
					if !done[d] && d != it && req != "" && major(d.spec.Version) == major(reqVersion(req)) {
						ready = false
					}
				}
			}
			if ready {
				done[it], progress = true, true
				order = append(order, it)
			}
		}
		if !progress {
			var stuck []string
			for _, it := range items {
				if !done[it] {
					stuck = append(stuck, it.spec.Name+"@"+it.spec.Version)
				}
			}
			return shapes.Header{}, nil, fmt.Errorf("the crate specs depend on each other in a cycle: %v", stuck)
		}
	}
	std, err := shapes.Std() // the std shapes the stubs resolve std through (l.shapes.std): its digest is recorded
	if err != nil {
		return shapes.Header{}, nil, err
	}
	h := shapes.Header{Generator: CratesGenerator, Translator: l.Translator(), Std: std.Header.Digest, Toolchain: toolchain,
		Target: shapes.Target, Format: shapes.Format}
	var blobs [][]byte
	generated := map[string][]*shapeCrate{}
	versionOf := map[*shapeCrate]string{}
	for _, it := range order {
		deps := map[string]*surface{}
		for name, c := range l.shapes.std {
			deps[name] = c.surface
		}
		var depIDs []string
		for _, dn := range sortedNames(it.deps) {
			if it.deps[dn] == "" {
				// the shapes key a dependency by its package name: one package at two major lines has no one
				// surface, so neither is read (its paths stay Open MissingDependency, never another version's)
				continue
			}
			if sc := pickDep(generated[dn], it.deps[dn], versionOf); sc != nil {
				deps[dn] = sc.surface
				depIDs = append(depIDs, dn+"@"+versionOf[sc])
			}
		}
		sc, err := l.crateShape(ctx, it.dir, it.m, it.paths, it.spec.Name, deps)
		if err != nil {
			return shapes.Header{}, nil, fmt.Errorf("%s@%s: %w", it.spec.Name, it.spec.Version, err)
		}
		b, err := encodeShape(sc)
		if err != nil {
			return shapes.Header{}, nil, err
		}
		cr := shapes.Crate{Name: it.spec.Name, Version: it.spec.Version, Source: "crates.io", Checksum: it.spec.Checksum, Unexpanded: sc.unexpanded,
			Blob: len(blobs), Deps: depIDs, ProcMacro: it.m.procMacro()}
		for _, f := range sc.files {
			cr.Files = append(cr.Files, shapes.File{Path: f.Path, SHA: f.SHA})
		}
		cr.InputDigest = inputDigest(cr.Files)
		h.Crates = append(h.Crates, cr)
		blobs = append(blobs, b)
		generated[it.spec.Name] = append(generated[it.spec.Name], sc)
		versionOf[sc] = it.spec.Version
	}
	return h, blobs, nil
}

// crateShape generates the shapes of the library crate of package name, whose manifest m and sources (paths,
// relative to dir) are under dir: every feature of the crate taken as enabled (the code indexed against it compiles
// with the ones it uses; a feature's items are declarations, never a guess about a call), every other option the std
// target's; its dependencies' paths resolve through deps (by package name) and std's shapes. Nothing is run: a
// build script's output and a procedural macro's expansion are not there (the generation counts them unexpanded).
func (l *Language) crateShape(ctx context.Context, dir string, m *manifest, paths []string, name string, deps map[string]*surface) (*shapeCrate, error) {
	atoms := append([]string(nil), stdAtoms...)
	for f := range m.file.Features {
		atoms = append(atoms, `feature="`+f+`"`)
	}
	for k, d := range m.file.Dependencies {
		if d.Optional {
			atoms = append(atoms, `feature="`+k+`"`)
		}
	}
	out, err := l.generateShapes(ctx, dir, paths, atoms, deps)
	if err != nil {
		return nil, err
	}
	var sc *shapeCrate
	for _, c := range out {
		if c.name == name || c.name == crateName(name) || c.name == strings.ReplaceAll(name, "_", "-") {
			sc = c
		}
	}
	if sc == nil {
		return nil, errors.New("no library crate")
	}
	sc.name = name // the identity a dependent's extern prelude gives it: its package name
	return sc, nil
}

// reqVersion is the version a simple requirement names ("^1.2", "=0.4.1", "1" → the digits).
func reqVersion(req string) string { return strings.TrimLeft(strings.TrimSpace(req), "^=~ ") }

// pickDep is the generated stub a requirement selects: the highest version of its major line, else none.
func pickDep(cands []*shapeCrate, req string, versionOf map[*shapeCrate]string) *shapeCrate {
	want := major(reqVersion(req))
	var best *shapeCrate
	for _, c := range cands {
		if major(versionOf[c]) != want {
			continue
		}
		if best == nil || versionLess(versionOf[best], versionOf[c]) {
			best = c
		}
	}
	return best
}

// sourceFiles are the .rs files and manifests under dir, slash-separated, relative to root.
func sourceFiles(root, dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".rs") && d.Name() != manifestName {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out, err
}
