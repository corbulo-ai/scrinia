package rust

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The library hunt checks a rule file against the library's declarations and writes a library's
// skeleton from them. For Rust they are read here, by the walk the shapes are generated with (generateShapes), over
// the library's source: the identity of each callable is the one a call of it is linked to (the symbol the walk
// writes), and its position is the declaration row of its file's fragment.

// Answer is what a declared type decides about a fact: Yes, No, or Unknown when the declaration does not decide it
// (a type parameter, a type of a crate not walked).
type Answer uint8

// Answers.
const (
	Unknown Answer = iota
	Yes
	No
)

// LibraryType is a parameter's, the receiver's or the result's declared type, with what it decides: whether a value
// of it holds memory a callee can write through (a reference or raw pointer: yes; a primitive or a tuple of them:
// no), whether it can be null (a raw pointer only), and whether it can be called (a fn pointer, or a type parameter
// or trait object bounded by Fn, FnMut or FnOnce), with its parameter count when the type states it (-1 otherwise).
type LibraryType struct {
	Text        string
	PointerLike Answer
	Nilable     Answer
	Callable    Answer
	FnParams    int
	FnResults   int
}

// LibraryField is a field a library crate declares: of a struct (Owner its path in the crate) or of an enum variant
// (Owner <Enum>.<Variant>: option::Option.Some), by name (a tuple field's index).
type LibraryField struct{ Pkg, Owner, Name string }

// LibraryCallable is one callable a library crate declares that a caller outside it can name: its identity as a
// call of it is linked (Pkg the crate, Recv the owner's path in the crate or <Owner as Trait>, Name the function's
// path or the method's name), its declaration (file relative to the walked root, 1-based line), its receiver (nil:
// no self parameter), parameters and result (nil: it returns ()), whether a trait declares it (a call through the
// trait runs an implementation's) and whether it has a body.
type LibraryCallable struct {
	Pkg, Recv, Name string
	File            string
	Line            int
	Self            *LibraryType
	Params          []LibraryType
	Result          *LibraryType
	Trait, Body     bool
}

// LibraryCallables walks the library crates under root and lists their callables a caller outside can name, sorted
// by identity: the toolchain's standard library (core, alloc, std) when module is std (root rust-src's library/,
// version the release the embedded std shapes were generated from), else crate module at version, whose manifest
// is at root (a version the embedded crate stubs hold; its dependencies' paths resolve through the std shapes only,
// so a dependency crate's types stay unknown). The walked files must be the ones the shapes were generated from
// (their input digest): the declarations read are the ones the index reads.
//
// It also lists the fields those crates declare (LibraryField), sorted: what a declared cell naming a real field of
// a library type (an enum variant's payload) is checked against.
func (l *Language) LibraryCallables(ctx context.Context, root, module, version string) ([]LibraryCallable, []LibraryField, error) {
	std := module == "std"
	want, err := l.shapedInputs(module, version)
	if err != nil {
		return nil, nil, err
	}
	var paths []string
	atoms := append([]string(nil), stdAtoms...)
	deps := map[string]*surface{}
	if std {
		for _, c := range stdCrates {
			ps, err := sourceFiles(root, filepath.Join(root, c))
			if err != nil {
				return nil, nil, err
			}
			paths = append(paths, ps...)
		}
	} else {
		if paths, err = sourceFiles(root, root); err != nil {
			return nil, nil, err
		}
		for name, c := range l.shapes.std {
			deps[name] = c.surface
		}
		raw, err := os.ReadFile(filepath.Join(root, manifestName))
		if err != nil {
			return nil, nil, err
		}
		m := readManifest(manifestName, raw)
		if m.err != "" {
			return nil, nil, fmt.Errorf("%s: %s", manifestName, m.err)
		}
		for f := range m.file.Features {
			atoms = append(atoms, `feature="`+f+`"`)
		}
		for k, d := range m.file.Dependencies {
			if d.Optional {
				atoms = append(atoms, `feature="`+k+`"`)
			}
		}
	}
	type captured struct {
		sc   *shapeCrate
		file string
		frag []byte
	}
	var frags []captured
	crates, err := l.walkShapes(ctx, root, paths, atoms, deps, func(sc *shapeCrate, file string, frag []byte) {
		frags = append(frags, captured{sc, file, frag})
	})
	if err != nil {
		return nil, nil, err
	}
	for _, sc := range crates {
		if !std && sc.name != module && sc.name != crateName(module) {
			continue
		}
		files := make([]shapes.File, 0, len(sc.files))
		for _, f := range sc.files {
			files = append(files, shapes.File{Path: f.Path, SHA: f.SHA})
		}
		name := sc.name
		if !std {
			name = module
		}
		if d, ok := want[name]; !ok || d != inputDigest(files) {
			return nil, nil, fmt.Errorf("crate %s under %s is not the source the shapes of %s@%s were generated from", sc.name, root, module, version)
		}
		delete(want, name)
	}
	if len(want) > 0 {
		return nil, nil, fmt.Errorf("%s holds no crate %v of %s@%s", root, sortedNames(want), module, version)
	}
	var fields []LibraryField
	for _, sc := range crates {
		if !std && sc.name != module && sc.name != crateName(module) {
			continue
		}
		for owner, fs := range sc.env.fields {
			for _, f := range fs {
				fields = append(fields, LibraryField{Pkg: sc.env.crate, Owner: owner, Name: f.name})
			}
		}
	}
	sort.Slice(fields, func(i, j int) bool {
		a, b := fields[i], fields[j]
		if a.Pkg != b.Pkg {
			return a.Pkg < b.Pkg
		}
		if a.Owner != b.Owner {
			return a.Owner < b.Owner
		}
		return a.Name < b.Name
	})
	var out []LibraryCallable
	for _, c := range frags {
		if !std && c.sc.name != module && c.sc.name != crateName(module) {
			continue
		}
		cs, err := libraryCallables(c.sc, c.file, c.frag)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", c.file, err)
		}
		out = append(out, cs...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Pkg != b.Pkg {
			return a.Pkg < b.Pkg
		}
		if a.Recv != b.Recv {
			return a.Recv < b.Recv
		}
		return a.Name < b.Name
	})
	return out, fields, nil
}

// shapedInputs are the input digests, by crate, of what the embedded shapes hold of module at version: the std
// crates at the toolchain's release, or the stub of crate module at version.
func (l *Language) shapedInputs(module, version string) (map[string]string, error) {
	out := map[string]string{}
	if module == "std" {
		a, err := shapes.Std()
		if err != nil {
			return nil, err
		}
		if r := releaseOf(a.Header.Toolchain); r != version {
			return nil, fmt.Errorf("the std shapes are of %s, not %s", r, version)
		}
		for _, c := range a.Header.Crates {
			out[c.Name] = c.InputDigest
		}
		return out, nil
	}
	a, err := shapes.Stubs()
	if err != nil {
		return nil, err
	}
	for _, c := range a.Versions(module) {
		if c.Version == version {
			out[module] = c.InputDigest
			return out, nil
		}
	}
	return nil, fmt.Errorf("the crate stubs hold no %s@%s (a crate's rules apply only where its stub does: rsstubgen -mode crates)", module, version)
}

// libraryCallables reads one file fragment's callable declarations a caller outside the crate can name, with their
// signatures from the crate's env.
func libraryCallables(sc *shapeCrate, file string, frag []byte) ([]LibraryCallable, error) {
	b, err := store.Parse(frag)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return nil, fmt.Errorf("%w: a file fragment output without its section", store.ErrCorrupt)
	}
	var f model.FileFragment
	if err := b.View(i, store.SecFile, &f); err != nil {
		return nil, err
	}
	d := &f.Decls
	var out []LibraryCallable
	for k := range d.Kind {
		if d.Kind[k] != model.DeclCallable || d.Flags[k]&model.DeclExported == 0 {
			continue
		}
		sub := model.CallableKind(d.Sub[k])
		if sub != model.CallableFunction && sub != model.CallableMethod && sub != model.CallableInterfaceMethod {
			continue
		}
		name, recv := f.Strings.At(d.Name[k]), ""
		if d.Recv[k] != model.NoStr {
			recv = f.Strings.At(d.Recv[k])
		}
		key := fnKey(name)
		if sub != model.CallableFunction {
			key = methodKey(recv, name)
		}
		sig, ok := sc.env.fns[key]
		if !ok {
			continue // a declaration whose presence condition does not hold for the target
		}
		c := LibraryCallable{Pkg: sig.sym.Pkg, Recv: sig.sym.Recv, Name: sig.sym.Name, File: file,
			Line: lineOf(f.LineStarts, d.Site[k].Start), Trait: sub == model.CallableInterfaceMethod,
			Body: d.Flags[k]&model.DeclHasBody != 0}
		if sig.recv != nil {
			t := sc.env.libraryType(sig.recv, sig.form)
			c.Self = &t
		}
		for _, p := range sig.params {
			c.Params = append(c.Params, sc.env.libraryType(p, recvNone))
		}
		if sig.result != nil {
			t := sc.env.libraryType(sig.result, recvNone)
			c.Result = &t
		}
		out = append(out, c)
	}
	return out, nil
}

// lineOf is the 1-based line of a byte offset.
func lineOf(starts []uint32, off uint32) int {
	return sort.Search(len(starts), func(i int) bool { return starts[i] > off })
}

// LockedRegistryVersion reports whether a Cargo.lock (raw, at path) pins registry crate name at version: the hunt's
// citation of a library's dependency is allowed at exactly the version the library's lockfile builds it with.
func LockedRegistryVersion(path string, raw []byte, name, version string) (bool, error) {
	l := readLock(path, raw)
	if l.err != "" {
		return false, errors.New(l.err)
	}
	for _, p := range l.Packages {
		if p.Name == name && p.Version == version && strings.HasPrefix(p.Source, "registry+") {
			return true, nil
		}
	}
	return false, nil
}
