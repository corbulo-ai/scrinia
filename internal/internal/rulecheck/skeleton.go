package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// The skeleton mode writes, for every exported function and method a caller outside the module can
// reach, a rule that states only what the declaration decides — its identity, module and version, signature counts
// and the declaration line — marked incomplete, and beside it a note of what the declaration says for the hunter:
// the doc text and each position's declared type, whether an input can be called, and whether a position holds
// memory a callee could write through or a result could share. No model, no type checker, nothing fetched.

// skeletonRule is a rule as the skeleton writes it: the record format's fields the declaration decides, nothing else.
type skeletonRule struct {
	Pkg      string          `json:"pkg"`
	Recv     string          `json:"recv"`
	Name     string          `json:"name"`
	Module   string          `json:"module"`
	Versions skeletonRange   `json:"versions"`
	Summary  skeletonSummary `json:"summary"`
	Sources  []string        `json:"sources"`
}

type skeletonRange struct {
	Min string `json:"min"`
	Max string `json:"max"`
}

type skeletonSummary struct {
	Params   int  `json:"params"`
	Variadic bool `json:"variadic"`
	Results  int  `json:"results"`
	Complete bool `json:"complete"`
}

// skeletonNote is what the declaration says about one rule's callee, for the hunter; nothing loads it.
type skeletonNote struct {
	Pkg      string      `json:"pkg"`
	Recv     string      `json:"recv"`
	Name     string      `json:"name"`
	Doc      string      `json:"doc"`
	Receiver *notedSlot  `json:"receiver,omitempty"`
	Params   []notedSlot `json:"params"`
	Results  []notedSlot `json:"results"`
	// InterfaceMethod: a method an interface type declares. It has no body to read: until the record carries
	// `contract`, its rule describes only the module's own implementations of it, so it stays incomplete and states
	// nothing a caller's implementation could contradict.
	InterfaceMethod bool `json:"interface_method,omitempty"`
}

// notedSlot is one position of a declaration. PointerLike "no": a value of the type holds no memory a callee can
// write through (no write below the position) and a result of it shares nothing with an input (no alias). Callable,
// for inputs: "function", "interface" (an interface with a method: a method of it can be called), "no" or
// "unknown". For a variadic parameter Type is written "...T" and the answers are of each argument, of type T.
type notedSlot struct {
	Type        string `json:"type"`
	PointerLike string `json:"pointer_like"`
	Callable    string `json:"callable,omitempty"`
}

func (t tri) String() string {
	switch t {
	case yes:
		return "yes"
	case no:
		return "no"
	}
	return "unknown"
}

// skeletonOptions are the skeleton mode's command line.
type skeletonOptions struct {
	lang, src, module, version, out string
}

// skeletonReport says what the skeleton wrote and which package directories it did not read, each with the reason.
type skeletonReport struct {
	rules    int
	packages int
	skipped  []string
}

// skeleton reads every package of the module under o.src and writes rules.jsonl and notes.jsonl into o.out.
func skeleton(o skeletonOptions) (*skeletonReport, error) {
	switch o.lang {
	case "", "go":
	case "rust":
		lib, err := newRustLibrary(context.Background(), o.src, o.module, o.version)
		if err != nil {
			return nil, err
		}
		return foreignSkeleton(o, lib.entries(), nil)
	case "solidity":
		lib, err := newSolidityLibrary(context.Background(), o.src, o.module, o.version)
		if err != nil {
			return nil, err
		}
		es, skipped := lib.entries()
		return foreignSkeleton(o, es, skipped)
	default:
		return nil, fmt.Errorf("-lang %q is not go, rust or solidity", o.lang)
	}
	if err := checkSourceVersion(o); err != nil {
		return nil, err
	}
	src := newSources(o.src, o.module, "")
	dirs, err := packageDirs(o.src)
	if err != nil {
		return nil, err
	}
	rep := &skeletonReport{}
	var rules []skeletonRule
	var notes []skeletonNote
	for _, rel := range dirs {
		path := packagePath(o.module, rel)
		p, err := src.pkg(path)
		if errors.Is(err, errNoFiles) {
			rep.skipped = append(rep.skipped, path+": no file of it is built for linux/amd64, so no rule is written for it (nothing to fill)")
			continue
		}
		if err != nil {
			return nil, err
		}
		if p.name == "main" {
			rep.skipped = append(rep.skipped, path+": a command (package main), not importable")
			continue
		}
		rep.packages++
		rs, ns, err := skeletonOf(p, o)
		if err != nil {
			return nil, err
		}
		rules, notes = append(rules, rs...), append(notes, ns...)
	}
	rep.rules = len(rules)
	return rep, writeSkeleton(o, rules, notes)
}

// checkSourceVersion fails when -src does not exist, or when the directory names a version other than -module's:
// a module cache directory ends in "@<version>"; the standard library's source root's parent holds VERSION.
func checkSourceVersion(o skeletonOptions) error {
	info, err := os.Stat(o.src)
	if err != nil {
		return fmt.Errorf("-src: %w (a module not in the local cache is fetched beforehand, never by this tool)", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("-src %s is not a directory", o.src)
	}
	if o.module == c.StandardModule {
		b, err := os.ReadFile(filepath.Join(filepath.Dir(o.src), "VERSION"))
		if err != nil {
			return fmt.Errorf("the standard library's version: %w", err)
		}
		release, _, _ := strings.Cut(string(b), "\n")
		if release != o.version {
			return fmt.Errorf("-src %s is the standard library of %s, not %s", o.src, release, o.version)
		}
		return nil
	}
	abs, err := filepath.Abs(o.src)
	if err != nil {
		return fmt.Errorf("-src: %w", err)
	}
	if _, v, cached := strings.Cut(filepath.Base(abs), "@"); cached && v != o.version {
		return fmt.Errorf("-src %s is version %s of its module, not %s", o.src, v, o.version)
	}
	return nil
}

// packageDirs lists, relative to root, the directories that hold a non-test Go file and are packages a caller
// outside the module can import: not below internal, testdata or vendor, not hidden, not in a nested module (a
// directory with its own go.mod; the standard library's cmd is one).
func packageDirs(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel != "." {
			name := d.Name()
			if name == "internal" || name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if n := e.Name(); !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				out = append(out, filepath.ToSlash(rel))
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the packages of %s: %w", root, err)
	}
	return out, nil
}

// packagePath is the import path of a directory of the module: the module path and the directory, or for the
// standard library the directory alone.
func packagePath(module, rel string) string {
	switch {
	case module == c.StandardModule:
		return rel
	case rel == ".":
		return module
	}
	return module + "/" + rel
}

// skeletonOf writes the rule and note of every exported function and method of the package that a caller outside
// can reach (V3): functions, methods of exported or reachable types, and the methods an exported or reachable
// interface type declares itself (an embedded interface's methods are its own type's).
func skeletonOf(p *pkgSource, o skeletonOptions) ([]skeletonRule, []skeletonNote, error) {
	type decl struct {
		recv, name string
		pos        token.Pos
		doc        *ast.CommentGroup
		iface      bool // declared by an interface type
	}
	var ds []decl
	for key, f := range p.funcs {
		recv, name, _ := strings.Cut(key, ".")
		if ast.IsExported(name) && (recv == "" || p.reachable(recv)) {
			ds = append(ds, decl{recv, name, f.d.Pos(), f.d.Doc, false})
		}
	}
	for tname, td := range p.types {
		it, ok := td.expr.(*ast.InterfaceType)
		if !ok || !p.reachable(tname) {
			continue
		}
		for _, m := range it.Methods.List {
			for _, n := range m.Names {
				if ast.IsExported(n.Name) {
					ds = append(ds, decl{tname, n.Name, n.Pos(), m.Doc, true})
				}
			}
		}
	}
	sort.Slice(ds, func(i, j int) bool {
		if ds[i].recv != ds[j].recv {
			return ds[i].recv < ds[j].recv
		}
		return ds[i].name < ds[j].name
	})
	rules := make([]skeletonRule, 0, len(ds))
	notes := make([]skeletonNote, 0, len(ds))
	for _, x := range ds {
		d, ok := p.find(x.recv, x.name)
		if !ok {
			return nil, nil, fmt.Errorf("%s: %s%s is declared but not found", p.path, recvPrefix(x.recv), x.name)
		}
		at := p.src.fset.Position(x.pos)
		file, err := filepath.Rel(o.src, at.Filename)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", at.Filename, err)
		}
		file = filepath.ToSlash(file)
		cited := o.module
		if o.module == c.StandardModule {
			cited, file = p.path, "src/"+file
		}
		rules = append(rules, skeletonRuleOf(p.path, x.recv, x.name, d, o, cited, file, at.Line))
		n := noteOf(p.path, x.recv, x.name, x.doc.Text(), d)
		n.InterfaceMethod = x.iface
		notes = append(notes, n)
	}
	return rules, notes, nil
}

// skeletonRuleOf is the skeleton rule of one declaration: its key, module and version, counts and declaration line.
func skeletonRuleOf(pkg, recv, name string, d decl, o skeletonOptions, cited, file string, line int) skeletonRule {
	return skeletonRule{
		Pkg: pkg, Recv: recv, Name: name, Module: o.module,
		Versions: skeletonRange{o.version, o.version},
		Summary:  skeletonSummary{Params: d.paramCount(), Variadic: d.isVariadic(), Results: d.resultCount()},
		Sources:  []string{fmt.Sprintf("%s@%s %s:%d: declaration", cited, o.version, file, line)},
	}
}

// noteOf is the note of one declaration.
func noteOf(pkg, recv, name, doc string, d *declared) skeletonNote {
	n := skeletonNote{Pkg: pkg, Recv: recv, Name: name, Doc: doc, Params: []notedSlot{}, Results: []notedSlot{}}
	input := func(t tref) notedSlot {
		s := notedSlot{Type: types.ExprString(t.e), PointerLike: t.pointerLike().String(), Callable: callable(t)}
		if el, ok := t.e.(*ast.Ellipsis); ok {
			each := tref{t.p, t.file, el.Elt}
			s.PointerLike, s.Callable = each.pointerLike().String(), callable(each)
		}
		return s
	}
	if d.recvType != nil {
		r := input(tref{d.pkg, d.file, d.recvType})
		n.Receiver = &r
	}
	for _, t := range d.params() {
		n.Params = append(n.Params, input(tref{d.pkg, d.file, t}))
	}
	for _, t := range d.results() {
		x := tref{d.pkg, d.file, t}
		n.Results = append(n.Results, notedSlot{Type: types.ExprString(t), PointerLike: x.pointerLike().String()})
	}
	return n
}

// callable says whether an input of the type can be called: a function, an interface with a method, neither, or
// not decided by the declarations.
func callable(t tref) string {
	_, fn := t.isFunc()
	m := t.hasMethods()
	switch {
	case fn == yes:
		return "function"
	case m == yes:
		return "interface"
	case fn == unknown || m == unknown:
		return "unknown"
	}
	return "no"
}

// writeLines writes one JSON object per line; an existing file is not overwritten.
func writeLines[T any](path string, rows []T) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			return fmt.Errorf("encoding %s: %w", path, err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	_, werr := f.Write(buf.Bytes())
	if err := errors.Join(werr, f.Close()); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}
