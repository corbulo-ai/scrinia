package front

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// fakeLibLang is fakeLang reading library source: its library key is key, its emitter reads the file it is given.
type fakeLibLang struct {
	fakeLang
	key string
}

func (fakeLibLang) AdvisoryLibrary(eco, name, version string) (lang.Library, bool, bool) {
	if eco != "FakeEco" {
		return lang.Library{}, false, false
	}
	return lang.Library{Ecosystem: "fake", Module: name, Version: version}, false, true
}
func (fakeLibLang) ToolVendored(p string) bool { return filepath.Base(filepath.Dir(p)) == "deps" }
func (f fakeLibLang) LibraryKey(*LibraryRun) ([][]byte, error) {
	return [][]byte{[]byte(f.key)}, nil
}
func (fakeLibLang) LibraryTrees(context.Context, []Output, []string, *LibraryRun) (*LibraryRead, error) {
	return &LibraryRead{}, nil
}
func (fakeLibLang) PlannedLibraries([]Output, []string, *LibraryRun) ([]lang.PlannedLibrary, error) {
	return nil, nil
}
func (fakeLibLang) LibraryEcosystem() string { return "fake" }
func (f fakeLibLang) Emit(_ context.Context, dir, path string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
	if err != nil {
		return nil, err
	}
	if string(b) == "bad" {
		return nil, &Rejected{Err: fmt.Errorf("%s is rejected", path)}
	}
	return append([]byte("emitted "), b...), nil
}

// fakeSumLang is fakeLibLang reading library callables' code.
type fakeSumLang struct{ fakeLibLang }

func (fakeSumLang) LibraryCode(*LibraryRun, any) (LibraryCode, error) {
	return nil, fmt.Errorf("not asked")
}

// TestLibraryInterfaces: a language on the kit is library-aware only when its hooks read library source, and its
// steps summarise library callables only when its hooks read their code. A language without the hooks (C, C++)
// answers no advisory and plans no summary pass.
func TestLibraryInterfaces(t *testing.T) {
	plain, err := New(fakeLang{})
	require.NoError(t, err)
	var l lang.Language = plain
	_, aware := l.(lang.LibraryAware)
	_, checkout := l.(lang.CheckoutLibraries)
	_, sums := plain.Steps().(lang.LibrarySummarizer)
	_, publishes := plain.Steps().(lang.Publisher)
	require.False(t, aware || checkout || sums || publishes, "a language without library hooks reads no library")
	_, err = NewLibraries(fakeLang{})
	require.Error(t, err)

	lib, err := NewLibraries(fakeLibLang{})
	require.NoError(t, err)
	l = lib
	la, aware := l.(lang.LibraryAware)
	require.True(t, aware)
	_, vendored := l.(lang.ToolVendored)
	require.True(t, vendored)
	got, std, ok := la.AdvisoryLibrary("FakeEco", "n", "1.0")
	require.True(t, ok)
	require.False(t, std)
	require.Equal(t, lang.Library{Ecosystem: "fake", Module: "n", Version: "1.0"}, got)
	_, _, ok = la.AdvisoryLibrary("OtherEco", "n", "1.0")
	require.False(t, ok)
	_, sums = lib.Steps().(lang.LibrarySummarizer)
	require.False(t, sums, "library source read, no callable's code: no summary pass")
	held := la.WithLibraries(&lang.Libraries{Held: "/held"})
	require.Equal(t, lib.Version(), held.Version())
	_, aware = held.(lang.LibraryAware)
	require.True(t, aware, "the language of a run is still library-aware")
	require.Nil(t, lib.libs, "WithLibraries changes the run's language, never the registered one")

	sum, err := NewLibraries(fakeSumLang{})
	require.NoError(t, err)
	_, sums = sum.Steps().(lang.LibrarySummarizer)
	require.True(t, sums)
}

// TestLibraryKey: the unit's key holds the language's library key when the run has libraries, and only then: a
// run with no held directory and no third-party file keys the unit as a language without the hooks does.
func TestLibraryKey(t *testing.T) {
	lim, err := capacity.Effective(1<<30, 1)
	require.NoError(t, err)
	files := []lang.File{{Path: "a.src"}}
	key := func(l lang.Language) run.Key {
		st, err := l.Steps().Resolve(context.Background(), files, make([]run.Result, 1), fakeSource{}, lim)
		require.NoError(t, err)
		require.Len(t, st.Units, 1)
		k, err := st.Units[0].Key(nil)
		require.NoError(t, err)
		return k
	}
	plain, err := New(fakeLang{})
	require.NoError(t, err)
	one, err := NewLibraries(fakeLibLang{key: "one"})
	require.NoError(t, err)
	two, err := NewLibraries(fakeLibLang{key: "two"})
	require.NoError(t, err)
	libs := &lang.Libraries{Held: "/held"}
	require.Equal(t, key(plain), key(one), "no library in the run: the key of the unit alone")
	require.NotEqual(t, key(one), key(one.WithLibraries(libs)))
	require.NotEqual(t, key(one.WithLibraries(libs)), key(two.WithLibraries(libs)), "a changed library changes the key")
	require.Equal(t, key(one.WithLibraries(libs)), key(one.WithLibraries(libs)))
	require.NotEqual(t, key(one), key(one.WithCheckoutLibraries([]lang.File{{Path: "deps/x.src"}})))
}

// memSource reads the files it holds.
type memSource map[string]string

func (m memSource) Read(p string) ([]byte, error) {
	b, ok := m[p]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(b), nil
}

// TestLibraryEmit: library files are emitted in the order asked, a held file where it is and a checkout file from
// the checkout's source; a file the parser rejects is its own output's error, the others stand.
func TestLibraryEmit(t *testing.T) {
	lim, err := capacity.Effective(1<<30, 4)
	require.NoError(t, err)
	held := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(held, "p"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(held, "p", "h.src"), []byte("held"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(held, "p", "bad.src"), []byte("bad"), 0o644))
	h := fakeLibLang{}
	s := &steps{l: &Language{h: h}, lim: lim}
	le := &libraryEmitter{s: s, src: memSource{"deps/c.src": "checkout"}, comp: h}
	outs, err := le.emit(context.Background(), []LibraryFile{{Dir: held, Path: "p/h.src"}, {Path: "deps/c.src"}, {Dir: held, Path: "p/bad.src"}})
	require.NoError(t, err)
	require.Len(t, outs, 3)
	require.Equal(t, "p/h.src", outs[0].Path)
	require.Equal(t, "emitted held", string(outs[0].Bytes))
	require.Equal(t, "emitted checkout", string(outs[1].Bytes))
	var rej *Rejected
	require.ErrorAs(t, outs[2].Err, &rej)
	dir := le.dir
	require.NotEmpty(t, dir)
	require.NoError(t, le.close())
	_, err = os.Stat(dir)
	require.True(t, os.IsNotExist(err), "the checkout files' copies are removed")
	_, err = le.emit(context.Background(), []LibraryFile{{Path: "deps/missing.src"}})
	require.Error(t, err, "a checkout library file that cannot be read fails the reading")
	require.NoError(t, le.close())
}

// TestLibraryDemandRecord: the demand list a unit stores is read back sorted and distinct.
func TestLibraryDemandRecord(t *testing.T) {
	lib := lang.Library{Ecosystem: "fake", Module: "m", Version: "1.0", Hash: "h"}
	demand := []lang.LibraryCallable{
		{Library: lib, Pkg: "p", Config: "default", Recv: "T", Name: "m"},
		{Library: lib, Pkg: "p", Config: "default", Name: "f"},
		{Library: lib, Pkg: "p", Config: "default", Recv: "T", Name: "m"},
	}
	l, err := NewLibraries(fakeSumLang{})
	require.NoError(t, err)
	b := store.NewBuilder(store.KindTypes, l.stamps())
	require.NoError(t, addDemand(b, demand))
	out, err := b.Bytes()
	require.NoError(t, err)
	empty, err := store.NewBuilder(store.KindTypes, l.stamps()).Bytes()
	require.NoError(t, err)
	sz := l.Steps().(lang.LibrarySummarizer)
	got, err := sz.LibraryDemand([]run.Result{{Output: out}, {Output: empty}, {State: run.StateFailed}})
	require.NoError(t, err)
	require.Equal(t, []lang.LibraryCallable{demand[1], demand[0]}, got)
}

// TestLibraryPublishedRecord: the published names a unit stores are read back in the language's order (of two
// names of one declaration the first holds), by a language reading library source with or without summaries.
func TestLibraryPublishedRecord(t *testing.T) {
	names := []lang.PublishedName{
		{Pkg: "lib/b.src", Path: "T", Module: "pub", Base: "T", Name: "T"},
		{Pkg: "lib/a.src", Path: "f", Module: "pub", Name: "f"},
		{Pkg: "lib/b.src", Path: "T", Module: "pub.sub", Base: "T", Name: "T"},
	}
	for _, h := range []Hooks{fakeLibLang{}, fakeSumLang{}} {
		l, err := NewLibraries(h)
		require.NoError(t, err)
		b := store.NewBuilder(store.KindTypes, l.stamps())
		require.NoError(t, addPublished(b, names))
		out, err := b.Bytes()
		require.NoError(t, err)
		pb, ok := l.Steps().(lang.Publisher)
		require.True(t, ok)
		got, err := pb.PublishedNames([]run.Result{{State: run.StateFailed}, {Output: out}})
		require.NoError(t, err)
		require.Equal(t, names, got)
	}
}

// TestLibraryDeclarationFlags: a library callable is declared with its body not imported and has no Callables row;
// one given a body all the same is refused.
func TestLibraryDeclarationFlags(t *testing.T) {
	l, err := New(fakeLang{})
	require.NoError(t, err)
	tree := &ctree.File{Path: "lib.src", Funcs: []*ctree.Func{{Name: "f", Kind: model.CallableFunction, NotImported: true, Exported: true}},
		Types: []*ctree.Type{{Name: "T", Fields: []*ctree.Field{{Name: "x", Type: ctree.Unknown(model.ReasonMissingType), NotImported: true}},
			Methods: []*ctree.Func{{Name: "m", Owner: "T", Kind: model.CallableMethod, Instance: true, NotImported: true}}}}}
	dw := &declWriter{l: l, pkg: "lib", file: lang.File{Path: "lib.src", Class: model.CodeClassVendored}, content: []byte("f T m x")}
	out, tasks, err := dw.fragment(tree)
	require.NoError(t, err)
	require.Empty(t, tasks)
	b, err := store.Parse(out)
	require.NoError(t, err)
	i, ok := b.First(store.SecFile)
	require.True(t, ok)
	var frag model.FileFragment
	require.NoError(t, b.View(i, store.SecFile, &frag))
	flags := map[string]model.DeclFlags{}
	for d, k := range frag.Decls.Kind {
		if k == model.DeclCallable || k == model.DeclField {
			flags[frag.Strings.At(frag.Decls.Name[d])] = frag.Decls.Flags[d]
		}
	}
	require.Len(t, flags, 3)
	for name, f := range flags {
		require.NotZero(t, f&model.DeclBodyNotImported, name)
		require.Zero(t, f&model.DeclHasBody, name)
	}
	require.Empty(t, frag.Callables.Decl)

	tree.Funcs[0].Body = &ctree.Stmt{Kind: ctree.StmtBlock}
	dw = &declWriter{l: l, pkg: "lib", file: lang.File{Path: "lib.src", Class: model.CodeClassVendored}, content: []byte("f T m x")}
	_, _, err = dw.fragment(tree)
	require.ErrorContains(t, err, "not imported")
}
