// Package python is Python on the kit. The interpreter's own parser and scope analysis (pyemit) read each file; this
// package resolves what Python resolves statically (modules and imports, a module's functions, classes and
// variables, a function's locals, self, a class's bases) and hands the kit checked trees. Python has no static
// types: a call is exact only where the language makes its callee certain (a module function or class named
// directly, self's methods through the class hierarchy, a local the function assigns once from a constructor);
// every other call is open, never guessed.
package python

import (
	"bytes"
	"context"
	_ "embed" // classList
	"errors"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

//go:embed python_node_classes.txt
var classList string

// ID is the identity of the Python language.
const ID model.LanguageID = 7

// Package is the build unit every Python declaration of the repository is named under.
const Package = "python/program"

// Language is Python on the kit: the front.Hooks the kit runs.
type Language struct {
	py     pyemit.Interpreter
	rows   []translate.Row
	byName map[string]uint16 // row of each node class
	isExpr map[string]bool
	// classNames are the table's node classes, given to the emitter: a file with a statement or expression of any
	// other class fails, named, never read without its row
	classNames string
	manifests  manifestReading // pyproject.toml and the lockfiles as last read (Modules, Dependency)
	// modulePaths are the library callees' arguments the catalogue names as modules (ModulePath), by callee
	modulePaths map[modulePathCallee][]ModulePath
	// modulePathsDigest is their digest, mixed into the code version: a translation depends on them
	modulePathsDigest string
}

// New is Python run by interpreter py, reading the libraries of a run (front.Libraries), whose catalogue names the
// arguments paths lists as modules.
func New(py pyemit.Interpreter, paths []ModulePath) (*front.LibraryLanguage, error) {
	l, err := newLanguage(py)
	if err != nil {
		return nil, err
	}
	l.setModulePaths(paths)
	return front.NewLibraries(l)
}

// newLanguage is Python's hooks: its construct table from the class list.
func newLanguage(py pyemit.Interpreter) (*Language, error) {
	var names []string
	l := &Language{py: py, byName: map[string]uint16{}, isExpr: map[string]bool{}}
	for _, line := range strings.Split(classList, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 && len(f) != 3 { // a class of a later version than 3.10 names the first version having it
			return nil, fmt.Errorf("class list line %q", line)
		}
		no := uint16(len(l.rows) + 1)
		r := translate.Row{No: no, Name: f[1], Status: translate.StatusModeled}
		if notModeled[f[1]] {
			r.Status, r.Reason = translate.StatusNotModeled, model.ReasonUnsupportedConstruct
		}
		l.rows = append(l.rows, r)
		l.byName[f[1]] = no
		names = append(names, f[1])
		l.isExpr[f[1]] = f[0] == "expr"
	}
	l.rows = append(l.rows, contextRows...)
	l.classNames = strings.Join(names, ",")
	return l, nil
}

// ID is Python's identity.
func (*Language) ID() model.LanguageID { return ID }

// BlockingIO is true: Python library calls return when their work is done (lang.BlockingIO).
func (*Language) BlockingIO() bool { return true }

// UnsetField is absent: an object has only the attributes written into it (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetAbsent }

// Name is Python's name.
func (*Language) Name() string { return "Python" }

// ClaimsSince is the model version an index holds what the assertions of its tests claim since (lang.ClaimsSince).
func (*Language) ClaimsSince() int { return 252 }

// Package is the unit's identity.
func (*Language) Package() string { return Package }

// Code is Python's code version (codeversion: the code its units run, codePackages), with the
// catalogue's module paths the translation reads (ModulePath) mixed in.
func (l *Language) Code() ([32]byte, error) {
	v, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return v, err
	}
	return codeversion.Salted(v, l.modulePathsDigest), nil
}

// EmitInputs is the node-class list the emitter is given (a file with a node of another class fails): part of each
// file's emit record key. The emitter reads the file alone (Emit: -I -S, one file), so Python is front.EmitsAlone.
func (l *Language) EmitInputs() []byte { return []byte(l.classNames) }

// Emitter is the emitter's and interpreter's identity.
func (l *Language) Emitter() []byte { return l.py.Identity[:] }

// Claims reports Python source files, and of a site-packages directory the files read as library code (its stubs
// and its distributions' METADATA and RECORD: ToolVendored).
func (l *Language) Claims(p string) bool {
	return strings.ToLower(path.Ext(p)) == ".py" || l.ToolVendored(p)
}

// Compiled reports every Python file: each is read on its own.
func (*Language) Compiled(p string) bool { return strings.ToLower(path.Ext(p)) == ".py" }

// Rows is the construct table.
func (l *Language) Rows() []translate.Row { return l.rows }

// FunctionRow is FunctionDef's row: the anchor of a callable stored Absent at the MaxOpsPerCallable fuse.
func (l *Language) FunctionRow() uint16 { return l.byName["FunctionDef"] }

// Runtime reports no package: the interpreter's runtime is below the language.
func (*Language) Runtime(string) bool { return false }

// MembersByName reports that a member call on a value of no class the source fixes names the member only (v.close():
// any method of the name may run): the unit's method sets (its classes', front.MethodSets) type no such receiver.
func (*Language) MembersByName() bool { return true }

// Access states that Python's files state the visibility their names write (visibility.go): a leading underscore, and
// a module's literal __all__. The language enforces neither, so a declaration is Public or Private by its name alone.
func (*Language) Access() model.DeclaredAccess { return model.DeclaredAccessStated }

// EntryRuns states that a module's top level runs once, when the module is first imported, and so does a main
// block (once per program); a test runs under its runner, one at a time.
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	switch role {
	case model.RoleInit, model.RoleMain:
		return model.RunsOnce
	case model.RoleTestEntry:
		return model.RunsInTurn // the standard runners run one test at a time
	case model.RoleInvalid, model.RoleNone, model.RoleBenchmark, model.RoleFuzz, model.RoleExample, model.RoleSynthetic:
	}
	return model.RunsUnstated
}

// Classify is the file's class by pytest's collection rule (test_*.py, *_test.py, conftest.py); every other file
// is source. A file of a site-packages directory is an installed dependency's: vendored, and no file of the
// project's unit (the installers write the tree; the interpreter resolves imports into it).
func (l *Language) Classify(p string, _ []byte) (lang.Classification, error) {
	if l.ToolVendored(p) {
		role := lang.RoleSource
		if _, rel, _ := sitePackagesRoot(p); distInfoFile(rel) {
			role = lang.RoleManifest
		}
		return lang.Classification{Class: model.CodeClassVendored, Role: role, Ignored: lang.IgnoredByToolRule}, nil
	}
	class := model.CodeClassSource
	if isTestFile(p) {
		class = model.CodeClassTest
	}
	return lang.Classification{Class: class, Role: lang.RoleSource}, nil
}

// Emit runs the emitter on file p of the checkout at dir: an interpreter process of its own reading one file, so
// the kit emits the unit's files at the run's width. Measured on an 83-file repository: 3.6 s one after another,
// 0.4 s at width 8; the time is the interpreter's start and the file's parse, per file.
func (l *Language) Emit(ctx context.Context, dir, p string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, l.py.Path, "-I", "-S", "-B", "-", dir, p, l.classNames)
	cmd.Dir = string(filepath.Separator) // see pyemit.New
	cmd.Stdin = bytes.NewReader(pyemit.Script())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		err = fmt.Errorf("%s: %w: %s", l.py.Path, err, strings.TrimSpace(stderr.String()))
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == rejectedStatus {
			return nil, &front.Rejected{Err: err}
		}
		return nil, err
	}
	return stdout.Bytes(), nil
}

// rejectedStatus is the emitter's exit status for a file the interpreter's own parser rejected (pyemit.py,
// REJECTED); any other failure of the emitter process is the emitter's own.
const rejectedStatus = 3

// Trees reads every file's tree, resolves the unit's modules and imports, and translates each module. The manifests
// are not read: every public module-level name is callable from outside (distribution.go).
func (l *Language) Trees(outs []front.Output) ([]*ctree.File, error) {
	return l.TreesFailed(outs, nil, nil)
}

// TreesFailed is Trees knowing the files the emitter failed on (failed: their paths): their modules are the
// repository's, untranslated, so what is imported from them is open (a parse failure), never a library's; and the
// manifests the unit read (Manifests), which say which modules outside code can import.
func (l *Language) TreesFailed(outs []front.Output, failed []string, manifests map[string][]byte) ([]*ctree.File, error) {
	src, err := l.read(outs, failed, manifests)
	if err != nil {
		return nil, err
	}
	trees, _, err := src.resolve(nil)
	return trees, err
}

// unitSource is one unit's files as the emitter read them: each file's module, named, and the files it failed on.
// The unit is resolved from it (resolve).
type unitSource struct {
	l      *Language
	mods   []*module // each file's module (its path, name and tree), in path order
	alias  map[string]*module
	failed map[string]bool
	dist   *distributions // which modules outside code can import (distribution.go)
	own    *ownModules    // which module of the repository an absolute import names (own_modules.go)
}

// read decodes the unit's emitter outputs and names its modules; manifests are the unit's manifests (nil: not read).
func (l *Language) read(outs []front.Output, failed []string, manifests map[string][]byte) (*unitSource, error) {
	u := &unit{l: l, mods: map[string]*module{}}
	paths := append([]string(nil), failed...)
	for _, o := range outs {
		paths = append(paths, o.Path)
	}
	roots := srcLayoutRoots(paths)
	for _, o := range outs {
		d, err := decode(o.Bytes, &sink{}) // each file's own: a node it cannot read fails that file alone (resolve)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", o.Path, err)
		}
		root := roots.of(o.Path)
		m := &module{path: o.Path, name: moduleName(o.Path, root), doc: d}
		if prev, dup := u.mods[m.name]; dup {
			// a package and a module of one name (a/ and a.py; src/a.py and a.py): the import system finds the
			// package first; the other file is importable by no name, so it is named by its path. Two packages of one
			// name (mesop's ai/, a directory of the checkout's root holding a project, and that project's src layout
			// package ai/src/ai/): the src layout's is the package its project installs under that name, the one
			// its code imports; the other is named by its path. Two packages neither or both of which are a src
			// layout's: the first in path order keeps the name.
			shadowed := m
			if outranks(m, root != "", prev, roots.of(prev.path) != "") {
				shadowed = prev
			}
			if shadowed.name == shadowed.path {
				return nil, fmt.Errorf("%s and %s are both module %s", prev.path, m.path, m.name)
			}
			shadowed.name = shadowed.path
			u.mods[shadowed.name] = shadowed
			if shadowed == m {
				u.order = append(u.order, m)
				continue
			}
		}
		u.mods[m.name] = m
		if root != "" {
			// with the checkout's root on the path, the directories down to src/ are namespace packages: src.flask
			// (or repo.src.flask) names the same module
			u.mods[rootPackage(root)+"."+m.name] = m
		}
		u.order = append(u.order, m)
	}
	u.failed = map[string]bool{}
	for _, p := range failed {
		root := roots.of(p)
		name := moduleName(p, root)
		u.failed[name] = true
		if root != "" {
			u.failed[rootPackage(root)+"."+name] = true
		}
	}
	sort.Slice(u.order, func(i, j int) bool { return u.order[i].path < u.order[j].path })
	src := &unitSource{l: l, mods: u.order, alias: u.mods, failed: u.failed, dist: readDistributions(paths, manifests)}
	names := map[string]string{}
	for _, p := range failed {
		names[p] = moduleName(p, roots.of(p))
	}
	for _, m := range u.order {
		names[m.path] = m.name
	}
	m, _ := l.manifests.read(manifests)
	needs := repositoryNeeds(m)
	src.own = newOwnModules(names, roots, src.dist, func(top string) bool { return needs[NormalizedName(top)] })
	return src, nil
}

// outranks reports whether file a (under a src layout root when aSrc) keeps a module name file b (bSrc) also has:
// a package over a module, and of two packages, a src layout's over one that is not. Otherwise b, the first in path
// order, keeps it.
func outranks(a *module, aSrc bool, b *module, bSrc bool) bool {
	aPkg, bPkg := strings.HasSuffix(a.path, "__init__.py"), strings.HasSuffix(b.path, "__init__.py")
	if aPkg != bPkg {
		return aPkg
	}
	return aPkg && aSrc && !bSrc
}

// resolve resolves the unit's modules and imports and translates each module; with a library reading w, names of
// library modules resolve into them, each read as it is reached (library_resolve.go). It returns the unit as
// resolved, for what a library reading reads of it afterwards.
//
// A file holding a node the translation cannot read (a field of a shape the reader does not expect) fails alone:
// its tree carries the error (ctree.File.Err, its translate sub-unit fails with it), and the unit is resolved again
// without it, as a file the emitter failed on, so nothing of the others rests on what was read of it. The names
// read of a file are read in unit-wide passes (declarations, class bases, method sets), so a statement's failure
// cannot be told from its file's: the file is the unit that fails (one type statement failed Lido's whole Python
// program, 2 MB of it).
func (s *unitSource) resolve(w *libWorld) ([]*ctree.File, *unit, error) {
	var unread []*ctree.File
	for {
		trees, u, err := s.resolveOnce(w)
		if err != nil {
			return nil, nil, err
		}
		bad := map[*module]error{}
		for _, m := range s.mods {
			if e := m.doc.errs.err; e != nil {
				bad[m] = e
			}
		}
		if len(bad) == 0 {
			return append(trees, unread...), u, nil
		}
		for _, m := range s.mods {
			if e := bad[m]; e != nil {
				unread = append(unread, &ctree.File{Path: m.path, Err: e})
			}
		}
		s = s.without(bad)
	}
}

// without is the unit's source with modules bad taken out, as files the emitter failed on: what the others import of
// them is open, never a library's. Their trees are read again from the files' own nodes, so a fresh resolution
// meets none of what the bad modules' sinks hold.
func (s *unitSource) without(bad map[*module]error) *unitSource {
	out := &unitSource{l: s.l, alias: map[string]*module{}, failed: map[string]bool{}, dist: s.dist, own: s.own}
	for n := range s.failed {
		out.failed[n] = true
	}
	for _, m := range s.mods {
		if bad[m] == nil {
			out.mods = append(out.mods, m)
		}
	}
	for name, m := range s.alias {
		if bad[m] != nil {
			out.failed[name] = true
			continue
		}
		out.alias[name] = m
	}
	return out
}

// resolveOnce is one resolution of the unit's modules (resolve).
func (s *unitSource) resolveOnce(w *libWorld) ([]*ctree.File, *unit, error) {
	u := &unit{l: s.l, mods: map[string]*module{}, returns: map[string]*ctree.TypeRef{}, failed: s.failed, dist: s.dist, own: s.own,
		declaredDefs: map[*Node]bool{}, defOrd: map[*Node]uint32{}, funcOf: map[*Node]*ctree.Func{}, typeOf: map[*Node]*ctree.Type{}, classNode: map[*Node]*class{}, globalTypes: map[string]*ctree.TypeRef{}, changedGlobals: map[string]*ctree.TypeRef{},
		lib: w, libMods: map[string]*module{}, libNone: map[string]bool{}}
	fresh := map[*module]*module{} // a module's names are the resolution's own: each resolution starts from the file's tree
	for _, m := range s.mods {
		fm := &module{path: m.path, name: m.name, doc: m.doc}
		fresh[m] = fm
		u.order = append(u.order, fm)
	}
	for name, m := range s.alias {
		u.mods[name] = fresh[m]
	}
	if w != nil {
		u.prefetch()
	}
	for _, m := range u.order {
		u.declare(m)
	}
	if err := u.resolveImports(); err != nil {
		return nil, nil, err
	}
	for _, m := range u.order {
		u.resolveBases(m)
	}
	for _, m := range u.order {
		u.classFields(m)
	}
	for _, m := range u.order {
		u.declaredTypes(m)
	}
	for _, m := range u.order {
		u.moduleTypes(m)
	}
	var out []*ctree.File
	for _, m := range u.order {
		out = append(out, u.translate(m))
	}
	return out, u, nil
}

// srcLayoutDir is the src/ layout (PEP 517 projects, setuptools' package_dir): the packages live in a src/
// directory, which is no package itself (no src/__init__.py), and are imported by their names below it (src/flask is
// flask). The directory is the checkout's src/, or a src/ below the checkout's root: a project's repository sits in
// the checkout under its name (requests/src/requests is requests).
const srcLayoutDir = "src/"

// srcRoots are the src layout directories of a unit's files, each ending in "src/".
type srcRoots []string

// srcLayoutRoots are the src/ directories (at the checkout's root or below it) holding a unit file and no
// __init__.py, longest first.
func srcLayoutRoots(paths []string) srcRoots {
	seen := map[string]bool{}
	pkg := map[string]bool{}
	for _, p := range paths {
		if strings.HasSuffix(p, "/__init__.py") {
			pkg[strings.TrimSuffix(p, "__init__.py")] = true
		}
		for i := 0; ; {
			j := strings.Index(p[i:], srcLayoutDir)
			if j < 0 {
				break
			}
			at := i + j
			if at == 0 || p[at-1] == '/' {
				seen[p[:at+len(srcLayoutDir)]] = true
			}
			i = at + len(srcLayoutDir)
		}
	}
	var out srcRoots
	for r := range seen {
		if !pkg[r] {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) || len(out[i]) == len(out[j]) && out[i] < out[j] })
	return out
}

// of is the src layout directory a file's module is named below: the longest holding it; "" for none.
func (r srcRoots) of(p string) string {
	for _, root := range r {
		if strings.HasPrefix(p, root) {
			return root
		}
	}
	return ""
}

// rootPackage is a src layout directory as the namespace package it is with the checkout's root on the path
// ("src/" is src, "requests/src/" requests.src).
func rootPackage(root string) string {
	return strings.ReplaceAll(strings.TrimSuffix(root, "/"), "/", ".")
}

// moduleName is a file's module: its path without .py, a package's __init__ named by its directory, below root
// (its src layout directory, "" for none) by its path below it.
func moduleName(p, root string) string {
	p = strings.TrimPrefix(p, root)
	p = strings.TrimSuffix(p, ".py")
	p = strings.TrimSuffix(p, "/__init__")
	return strings.ReplaceAll(p, "/", ".")
}

func sortStrings(s []string) { sort.Strings(s) }
