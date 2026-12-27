package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/lang/rust"
)

// rustLibrary is a Rust library's declarations as the Rust front end's shapes walk reads them: the toolchain's
// standard library (module std, its crates core, alloc and std; -src is rust-src's library/ at the release the
// embedded std shapes were generated from) or one crate (module its package name; -src the crate's source at the
// version, a stubbed version). A callable's identity is the one a call of it is linked to: Pkg the crate, Recv the
// owner's path in the crate (a generic type without its arguments: option::Option) or <Owner as Trait>
// (<option::Option as clone::Clone>), Name the function's path (mem::replace) or the method's name.
type rustLibrary struct {
	root, module string
	by           map[c.Callee][]rust.LibraryCallable
	crates       map[string]bool
	// deps are crate source roots (a cargo registry's src/<index> directory): a source may cite a crate the
	// library's Cargo.lock (at -src) pins, at exactly that version, read under <root>/<crate>-<version>
	deps []string
	// fields are the fields the library's crates declare (of structs and enum variants)
	fields map[rust.LibraryField]bool
}

func newRustLibrary(ctx context.Context, root, module, version string) (*rustLibrary, error) {
	l, err := rust.New()
	if err != nil {
		return nil, err
	}
	cs, fields, err := l.LibraryCallables(ctx, root, module, version)
	if err != nil {
		return nil, err
	}
	lib := &rustLibrary{root: root, module: module, by: map[c.Callee][]rust.LibraryCallable{}, crates: map[string]bool{},
		fields: map[rust.LibraryField]bool{}}
	for _, f := range fields {
		lib.fields[f] = true
	}
	for _, x := range cs {
		k := c.Callee{Pkg: x.Pkg, Recv: x.Recv, Name: x.Name}
		lib.by[k] = append(lib.by[k], x)
		lib.crates[x.Pkg] = true
	}
	return lib, nil
}

func (l *rustLibrary) declaration(r record.Record, name string, rep *report) decl {
	if !l.crates[r.Pkg] {
		rep.add(name, "identity", fmt.Sprintf("crate %s is not a crate of module %s", r.Pkg, l.module))
		return nil
	}
	cs := l.by[c.Callee{Pkg: r.Pkg, Recv: r.Recv, Name: r.Name}]
	if len(cs) == 0 {
		rep.add(name, "declaration", fmt.Sprintf("no callable %s%s in crate %s that a caller outside can name", recvPrefix(r.Recv), r.Name, r.Pkg))
		return nil
	}
	for _, x := range cs[1:] {
		if len(x.Params) != len(cs[0].Params) || (x.Self == nil) != (cs[0].Self == nil) || (x.Result == nil) != (cs[0].Result == nil) {
			rep.add(name, "declaration", fmt.Sprintf("declared %d times with different signatures (%s:%d, %s:%d)", len(cs), cs[0].File, cs[0].Line, x.File, x.Line))
			return nil
		}
	}
	return rustDecl{cs[0]}
}

func (l *rustLibrary) find(callee c.Callee) decl {
	if cs := l.by[callee]; len(cs) > 0 {
		return rustDecl{cs[0]}
	}
	return nil
}

func (l *rustLibrary) field(pkg, owner, name string) tri {
	if l.fields[rust.LibraryField{Pkg: pkg, Owner: owner, Name: name}] {
		return yes
	}
	return no
}

func (l *rustLibrary) interfaceMethod(pkg, recv, name string) (params, results int, is, known bool) {
	cs := l.by[c.Callee{Pkg: pkg, Recv: recv, Name: name}]
	if len(cs) == 0 {
		return 0, 0, false, false
	}
	d := rustDecl{cs[0]}
	return d.paramCount(), d.resultCount(), cs[0].Trait, true
}

// cite: a source of the standard library names the crate whose directory holds the cited file (core, alloc, std);
// a crate's names the crate. Either is read at the rule's first version.
func (l *rustLibrary) cite(cite citation, r record.Record) (root string, bad []string) {
	want := l.module
	if l.module == c.StandardModule {
		want, _, _ = strings.Cut(cite.file, "/")
	}
	if cite.of != want && len(l.deps) > 0 && !l.crates[cite.of] {
		return l.dependency(cite)
	}
	if cite.of != want {
		bad = append(bad, fmt.Sprintf("%s is not %s, the crate of %s: a source names the crate of the file it cites", cite.of, want, cite.file))
	}
	if v := r.Versions; v != nil && cite.version != v.Min {
		bad = append(bad, fmt.Sprintf("read at %s, but the rule's range starts at %s", cite.version, v.Min))
	}
	return l.root, bad
}

// rustDecl is one Rust callable. Rust has no variadic functions of its own (an extern "C" one is not a library
// callable a rule describes) and one result (a tuple is one value; () is none).
type rustDecl struct{ c rust.LibraryCallable }

func (d rustDecl) paramCount() int  { return len(d.c.Params) }
func (d rustDecl) isVariadic() bool { return false }
func (d rustDecl) resultCount() int {
	if d.c.Result == nil {
		return 0
	}
	return 1
}
func (d rustDecl) hasReceiver() bool { return d.c.Self != nil }
func (d rustDecl) hasBody() bool     { return d.c.Body }

func (d rustDecl) slot(e record.Endpoint) (slotType, bool) {
	switch {
	case e.Kind == "arg" && e.Index >= 0 && e.Index < len(d.c.Params):
		return rustSlot{d.c.Params[e.Index]}, true
	case e.Kind == "recv" && d.c.Self != nil:
		return rustSlot{*d.c.Self}, true
	case e.Kind == "res" && e.Index == 0 && d.c.Result != nil:
		return rustSlot{*d.c.Result}, true
	}
	return nil, false
}

type rustSlot struct{ t rust.LibraryType }

func triOf(a rust.Answer) tri {
	switch a {
	case rust.Yes:
		return yes
	case rust.No:
		return no
	}
	return unknown
}

func (s rustSlot) pointerLike() tri { return triOf(s.t.PointerLike) }
func (s rustSlot) nilable() tri     { return triOf(s.t.Nilable) }
func (s rustSlot) function() (params, results int, is tri) {
	return s.t.FnParams, s.t.FnResults, triOf(s.t.Callable)
}
func (s rustSlot) invocable() tri       { return triOf(s.t.Callable) }
func (s rustSlot) hasMethod(string) tri { return unknown }
func (s rustSlot) text() string         { return s.t.Text }
func (s rustSlot) errorOrBool() bool    { return s.t.Text == "bool" }

// entries are the skeleton's: every callable, citing the crate of its file (std: core, alloc or std).
func (l *rustLibrary) entries() []skelEntry {
	var out []skelEntry
	for _, k := range sortedCallees(l.by) {
		for _, x := range l.by[k][:1] {
			cited := l.module
			if l.module == c.StandardModule {
				cited, _, _ = strings.Cut(x.File, "/")
			}
			out = append(out, skelEntry{pkg: x.Pkg, recv: x.Recv, name: x.Name, cited: cited, file: x.File, line: x.Line,
				d: rustDecl{x}, contract: x.Trait && !x.Body})
		}
	}
	return out
}

// dependency resolves a citation of a crate the library depends on: the library's Cargo.lock pins it at exactly the
// cited version from a registry, and its source is under one of the -deps roots.
func (l *rustLibrary) dependency(cite citation) (root string, bad []string) {
	lock := filepath.Join(l.root, "Cargo.lock")
	raw, err := os.ReadFile(lock)
	if err != nil {
		return "", []string{fmt.Sprintf("%s is not a crate of module %s, and the library's Cargo.lock cannot be read to see whether it pins it: %v", cite.of, l.module, err)}
	}
	ok, err := rust.LockedRegistryVersion(lock, raw, cite.of, cite.version)
	switch {
	case err != nil:
		return "", []string{err.Error()}
	case !ok:
		return "", []string{fmt.Sprintf("%s@%s is not a registry crate the library's Cargo.lock pins: a dependency is cited at the version locked", cite.of, cite.version)}
	}
	for _, d := range l.deps {
		dir := filepath.Join(d, cite.of+"-"+cite.version)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir, nil
		}
	}
	return "", []string{fmt.Sprintf("%s@%s, which the library's Cargo.lock pins, is in no -deps root", cite.of, cite.version)}
}
