package golang

import (
	"context"
	"crypto/sha256"
	"fmt"
	"go/types"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// applicationPackage is one package of n files around a type App with a method, two functions, closures, a generic
// instance, a variable's initialiser and an import that does not resolve in each: what a unit finds on first use
// (declared type expressions, the repository's packages, method sets) is asked for by many functions at once.
func applicationPackage(n int) map[string]string {
	files := map[string]string{"go.mod": "module p\n\ngo 1.25\n",
		"app.go": "package p\n\ntype Store interface{ Get(string) (int, error) }\n\ntype App struct {\n\tStore\n\tn int\n}\n\n" +
			"type Box[T any] struct{ v T }\n\nfunc (b Box[T]) Get() T { return b.v }\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = strings.ReplaceAll(`package p

import (
	"context"
	"io"

	"example.org/missing/kv"
)

var defaultN = func() int { return len("N") }()

type optsN struct{ r io.Reader; c kv.Client }

func (a *App) DoN(ctx context.Context, o optsN) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			n = a.n
		}
	}()
	for i := range defaultN {
		go func() { a.n += i }()
	}
	if o.c.Has("N") {
		return a.helperN(o.r, Box[*App]{v: a})
	}
	return a.Get("N")
}

func (a *App) helperN(r io.Reader, b Box[*App]) (int, error) { return r.Read(make([]byte, b.Get().n)) }

func wireN(a App, s Store) *App { a.Store = s; return &a }
`, "N", fmt.Sprint(i))
	}
	return files
}

// A unit's functions translate side by side, and what it stores is the same at every width: each resolve unit's output and
// every part, byte for byte.
func TestUnitSameAtEveryWidth(t *testing.T) {
	files := applicationPackage(24)
	at := func(w int) *langtest.Translated[*resolveRecord] {
		tr := langtest.TranslateAt(t, sharedLanguage(t), files, nil, w, decodeRecord)
		require.Empty(t, tr.Errs)
		return tr
	}
	one := at(1)
	require.Len(t, one.Outs, 1)
	require.Contains(t, one.Bodies, "App.Do23.func2")
	for _, w := range []int{2, 16} {
		many := at(w)
		require.Equal(t, one.Outs, many.Outs, "width %d", w)
		require.Equal(t, one.Parts, many.Parts, "width %d", w)
		require.Equal(t, one.Hits, many.Hits, "width %d", w)
	}
}

// settling is the unit of a resolve unit's work that calls before in every sub-unit it settles.
type settling struct {
	run.Unit
	before func(run.UnitID)
}

func (settling) Profile() *run.Profile { return nil }

func (s settling) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
	s.before(id)
	out, err := work()
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, err
}

// A cancelled run stops a unit between its functions: those under way end, no other starts, and the unit ends with the
// context's error.
func TestUnitStopsWhenCancelled(t *testing.T) {
	const width, after = 4, 10
	src := langtest.Src{}
	var files []lang.File
	for p, text := range applicationPackage(24) {
		b := []byte(text)
		src[p] = b
		c, err := sharedLanguage(t).Classify(p, b, src)
		require.NoError(t, err)
		files = append(files, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	lim, err := capacity.Effective(4<<30, width)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := sharedLanguage(t).Steps()
	var parsed []run.Result
	for _, s := range st.Parse(files, src, lim).Units {
		out, err := s.Work(ctx, nil, nil)
		require.NoError(t, err)
		parsed = append(parsed, run.Result{ID: s.ID, State: run.StateDone, Output: out})
	}
	rs, err := st.Resolve(ctx, files, parsed, src, lim)
	require.NoError(t, err)
	require.Len(t, rs.Units, 1)
	var mu sync.Mutex
	started := 0
	_, err = rs.Units[0].Work(ctx, settling{before: func(run.UnitID) {
		mu.Lock()
		defer mu.Unlock()
		if started++; started == after {
			cancel()
		}
	}}, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.LessOrEqual(t, started, after+width, "of %d sub-units", 24*4)
}

// A type's method sets are made once per unit, not once per value of the type in each function: naming an application
// type with thousands of methods in thousands of functions cost their product.
func TestMethodSetsOncePerType(t *testing.T) {
	var mu sync.Mutex
	made := map[string]int{}
	methodsProbe = func(x *types.Named) {
		mu.Lock()
		defer mu.Unlock()
		made[x.String()]++
	}
	defer func() { methodsProbe = nil }()
	tr := langtest.TranslateAt(t, sharedLanguage(t), applicationPackage(24), nil, 1, decodeRecord)
	require.Empty(t, tr.Errs)
	require.Contains(t, made, "p.App")
	for name, n := range made {
		require.Equal(t, 1, n, name)
	}
}
