// Package cfamily is the clang adapter of the kit: it runs the clang emitter (clangemit) on a compiled file,
// decodes its output, and turns clang's resolved tree into checked trees (kit/ctree) through a dialect's construct
// table. It knows clang, never a language: C and C++ are dialects (lang/c, lang/cpp). A dialect states its
// identity, the files it claims and compiles, the driver flags, and its table; C++'s dialect embeds C's and
// overrides what differs, so C++ inherits every C row it does not replace.
package cfamily

import (
	"crypto/sha256"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	clang "github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ID is the identity of the C/C++ language: one language whose files are C or C++ (dialects), as one program links
// them. A header's dialect is its includers'.
const ID model.LanguageID = 5

// Package is the build unit every C and C++ declaration of the repository is named under: one program, as the
// linker sees it (a C++ file calls a function a .c file defines by its name).
const Package = "c-family/program"

// Dialect is one clang language of the family: the files it compiles, its driver and flags, its construct table and
// what it states about undefined operations and library declarations.
type Dialect interface {
	Name() string
	// Claims reports the dialect's files (sources and headers); Compiled the ones compiled on their own.
	Claims(path string) bool
	Compiled(path string) bool
	// Driver is the clang driver the dialect compiles with (tc.CC or tc.CXX) and its flags.
	Driver(tc clang.Toolchain) string
	Flags() []string
	// Standard is the -std flag for the language standard a CMakeLists.txt states for the dialect (vars: the
	// CMAKE_C_STANDARD and CMAKE_CXX_STANDARD values it sets), "" when it states none the pinned clang reads.
	Standard(vars map[string]string) string
	Table() (*Table, error)
	// Library is the package a declaration outside the repository is named under (a C function's: "c", whatever
	// the dialect), the identity catalogue rules key it by.
	Library() string
	// UndefinedFails reports a dialect whose undefined operations (a division by zero, an index out of bounds, a
	// dereference of a null pointer) are marked may-fail: no handler of the language can catch them, so they act as
	// an uncaught failure. C++ marks none, since its handlers would appear to catch them (lang-kit.md §4).
	UndefinedFails() bool
	// Profile is what the dialect's language does where languages differ (lang.Language).
	Profile() model.Profile
	// Code is the dialect's code version (codeversion: the code its units run, its codePackages).
	Code() ([32]byte, error)
}

// dialect is a dialect with its table.
type dialect struct {
	d     Dialect
	table *Table
}

// Language is the C/C++ language on the kit: the front.Hooks the kit runs, with its dialects in order (a file is the
// first one's that claims it). The last dialect's table is the unit's: each later dialect extends the one before it
// (C++ extends C), keeping every row number, so it holds every row.
type Language struct {
	ds     []dialect
	tc     clang.Toolchain
	plugin *clang.Plugin
}

// New is the dialects ds run by the clang of toolchain tc with emitter plugin p, which the first compiled file
// builds (compiler.Emit).
func New(tc clang.Toolchain, p *clang.Plugin, ds ...Dialect) (*front.Language, error) {
	l := &Language{tc: tc, plugin: p}
	for _, d := range ds {
		t, err := d.Table()
		if err != nil {
			return nil, fmt.Errorf("%s table: %w", d.Name(), err)
		}
		if len(l.ds) > 0 {
			if err := t.extends(l.ds[len(l.ds)-1].table); err != nil {
				return nil, fmt.Errorf("%s table: %w", d.Name(), err)
			}
		}
		l.ds = append(l.ds, dialect{d: d, table: t})
	}
	if len(l.ds) == 0 {
		return nil, fmt.Errorf("C/C++ with no dialect")
	}
	return front.New(l)
}

// ID is the language's identity.
func (*Language) ID() model.LanguageID { return ID }

// BlockingIO is true: C and C++ library calls return when their work is done (lang.BlockingIO).
func (*Language) BlockingIO() bool { return true }

// UnsetField is undetermined: the storage of an object declared without an initialiser holds whatever it held (lang.UnsetFields).
func (*Language) UnsetField() store.UnsetField { return store.UnsetUndetermined }

// Name is its name.
func (*Language) Name() string { return "C/C++" }

// Package is its build unit's identity.
func (*Language) Package() string { return Package }

// Code is this adapter's code version and its dialects', in order: the dialect packages import this one, not the
// other way, so each states its own version.
func (l *Language) Code() ([32]byte, error) {
	own, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	h.Write(own[:])
	for _, d := range l.ds {
		v, err := d.d.Code()
		if err != nil {
			return [32]byte{}, fmt.Errorf("%s: %w", d.d.Name(), err)
		}
		h.Write([]byte(d.d.Name() + "\n"))
		h.Write(v[:])
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}

// Emitter is the plugin's identity (its source and the clang it is built for) and the drivers' paths.
func (l *Language) Emitter() []byte {
	out := append([]byte(nil), l.plugin.Identity[:]...)
	for _, d := range l.ds {
		out = append(out, []byte(d.d.Driver(l.tc))...)
	}
	return out
}

// dialectOf is the dialect of file p: the first that claims it.
func (l *Language) dialectOf(p string) (dialect, bool) {
	for _, d := range l.ds {
		if d.d.Claims(p) {
			return d, true
		}
	}
	return dialect{}, false
}

// Claims reports whether path is a dialect's.
func (l *Language) Claims(p string) bool {
	_, ok := l.dialectOf(p)
	return ok
}

// Compiled reports whether path is compiled on its own.
func (l *Language) Compiled(p string) bool {
	d, ok := l.dialectOf(p)
	return ok && d.d.Compiled(p)
}

// Rows is the unit's construct table: the last dialect's.
func (l *Language) Rows() []translate.Row { return l.ds[len(l.ds)-1].table.Rows() }

// FunctionRow is the row of a function's body (one number in every dialect's table), the anchor of a callable stored
// Absent: a function itself is a declaration, of which clang's list of statement classes has none.
func (l *Language) FunctionRow() uint16 {
	r, ok := l.ds[len(l.ds)-1].table.Row("CompoundStmt")
	if !ok {
		return 0
	}
	return r.No
}

// Runtime reports no package: the C and C++ runtimes are libraries below the language, named by no repository package.
func (*Language) Runtime(string) bool { return false }

// Access states that every callable, field and global carries its visibility: a class member's access (public,
// protected, private), a function's or variable's linkage outside every class (internal: Private to its translation
// unit; external: Public); a C struct's field is public, as clang reads it. A type has none.
func (*Language) Access() model.DeclaredAccess { return model.DeclaredAccessStated }

// RecordValues states that a class's (a struct's, a union's) value is the object itself, held by value: a pointer or
// a reference is a type of its own (front.RecordValues).
func (*Language) RecordValues() bool { return true }

// Profile is the rows every dialect states alike (model.Profile.Common): what holds of a file of the language
// whichever dialect it is compiled as. A header is compiled as each file that includes it is.
func (l *Language) Profile() model.Profile {
	p := l.ds[0].d.Profile()
	for _, d := range l.ds[1:] {
		p = p.Common(d.d.Profile())
	}
	return p
}

// Dialects are the language's dialects, each with the profile it declares (lang.Dialects).
func (l *Language) Dialects() []lang.Dialect {
	out := make([]lang.Dialect, 0, len(l.ds))
	for _, d := range l.ds {
		out = append(out, lang.Dialect{Name: d.d.Name(), Profile: d.d.Profile()})
	}
	return out
}

// DialectOf is the dialect file p is compiled as: the one that claims it, when p is compiled on its own. A header
// has none: it is compiled as each file that includes it is, and a C header is included by C++ files too.
func (l *Language) DialectOf(p string) string {
	d, ok := l.dialectOf(p)
	if !ok || !d.d.Compiled(p) {
		return ""
	}
	return d.d.Name()
}

// EntryRuns states that main runs once per process and a test of a test framework runs in turn.
func (*Language) EntryRuns(role model.CallableRole) model.EntryRuns {
	if role == model.RoleMain || role == model.RoleInit {
		return model.RunsOnce
	}
	if role == model.RoleTestEntry {
		return model.RunsInTurn
	}
	return model.RunsUnstated
}

// Classify is the file's class by the old index's C test-name rule (_test.c, _unittest.c, test_*.c, with the
// dialect's extensions); every other file is source.
func (l *Language) Classify(p string, _ []byte) (lang.Classification, error) {
	base := path.Base(p)
	stem := strings.TrimSuffix(base, path.Ext(base))
	class := model.CodeClassSource
	if strings.HasSuffix(stem, "_test") || strings.HasSuffix(stem, "_unittest") || strings.HasPrefix(stem, "test_") || inTestDir(p) {
		class = model.CodeClassTest
	}
	return lang.Classification{Class: class, Role: lang.RoleSource}, nil
}

// mergeImplicit adds to record prev the implicit members another translation unit of the same record declared:
// clang declares an implicit special member only where it is used, so each unit may know a different set.
func mergeImplicit(prev, d *Decl) {
	if d.Decl != "Record" {
		return
	}
	have := map[string]bool{}
	for _, m := range prev.Methods {
		have[m.Self.USR] = true
	}
	for _, m := range d.Methods {
		if m.Self.Implicit && !have[m.Self.USR] {
			prev.Methods = append(prev.Methods, m)
			have[m.Self.USR] = true
		}
	}
}

// overloadsOf finds the callables of the unit whose owner and name declare more than one (C++ overloads): each gets
// its ordinal in the order of its overload key (its name with its parameter types), which no file order changes.
func overloadsOf(decls []*Decl) overloads {
	groups := map[[2]string]map[string]string{} // owner and name → callable (overloadKey) → key
	add := func(r *Ref) {
		if r == nil || r.USR == "" {
			return
		}
		k := overloadGroup(r)
		if groups[k] == nil {
			groups[k] = map[string]string{}
		}
		groups[k][overloadKey(r)] = r.Name + r.Sig
	}
	for _, d := range decls {
		if d.Decl == "Function" {
			add(d.Self)
		}
		for _, m := range d.Methods {
			add(m.Self)
		}
	}
	out := overloads{}
	for k, g := range groups {
		if len(g) < 2 {
			continue
		}
		usrs := make([]string, 0, len(g))
		for u := range g {
			usrs = append(usrs, u)
		}
		sort.Slice(usrs, func(i, j int) bool { return g[usrs[i]] < g[usrs[j]] || g[usrs[i]] == g[usrs[j]] && usrs[i] < usrs[j] })
		for i, u := range usrs {
			// overloads written with one name and one parameter list (function templates differing in their
			// template parameters alone) share that text: each after the first carries its place among them, so
			// no two overloads have one key or one signature (a closure is keyed by the name and signature of the
			// function it is in)
			same, again := 0, ""
			for same < i && g[usrs[i-same-1]] == g[u] {
				same++
			}
			if same > 0 {
				again = "@" + strconv.Itoa(same) // not #, which names a closure of the function (front.closureName)
			}
			out[overloadIn(k, u)] = overload{ord: uint32(i), key: g[u] + again, again: again}
		}
	}
	return out
}

// overloadGroup is the owner and name whose declarations r is numbered among: a member's class and name, a
// function's qualified name.
func overloadGroup(r *Ref) [2]string {
	if r.Owner != "" {
		return [2]string{r.Owner, r.Name}
	}
	return [2]string{"", r.Q}
}

// overloadIn is the overloads entry of callable u (overloadKey) numbered in group k (overloadGroup). Each group
// numbers its own: a callable met under two names (an inline namespace printed in one unit, omitted in another)
// once had one entry the two groups overwrote in map order, so its ordinal, and whether two callables shared a key,
// changed run to run.
func overloadIn(k [2]string, u string) string { return k[0] + "\x00" + k[1] + "\x00" + u }

// of is r's entry, if it is an overload.
func (ov overloads) of(r *Ref) (overload, bool) {
	o, ok := ov[overloadIn(overloadGroup(r), overloadKey(r))]
	return o, ok
}

// inTestDir reports a path under a test or tests directory.
func inTestDir(p string) bool {
	for _, seg := range strings.Split(path.Dir(p), "/") {
		if seg == "test" || seg == "tests" {
			return true
		}
	}
	return false
}
