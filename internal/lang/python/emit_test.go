package python

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
)

func testLanguage(t *testing.T) *Language {
	t.Helper()
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := newLanguage(py)
	require.NoError(t, err)
	return l
}

// TestEmitEncodings: a file is decoded as Python decodes it — a UTF-8 byte order mark, a coding cookie — and every
// node's range is in the file's own bytes: the def's start is where "def" is in the file.
func TestEmitEncodings(t *testing.T) {
	l := testLanguage(t)
	dir := t.TempDir()
	files := map[string][]byte{
		"bom.py":   []byte("\xef\xbb\xbfdef f():\n    return \"\xc3\xa9\"\n"),
		"latin.py": []byte("# -*- coding: latin-1 -*-\ns = \"\xe9\"\ndef g():\n    return s\n"),
	}
	for name, src := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), src, 0o600))
		out, err := l.Emit(context.Background(), dir, name)
		require.NoError(t, err, name)
		var d struct {
			Module struct {
				Body []struct {
					C string `json:"c"`
					S int    `json:"s"`
				} `json:"body"`
			} `json:"module"`
		}
		require.NoError(t, json.Unmarshal(out, &d), name)
		var def int
		for _, b := range d.Module.Body {
			if b.C == "FunctionDef" {
				def = b.S
			}
		}
		require.Equal(t, bytes.Index(src, []byte("def ")), def, name)
	}
}

// TestEmitUnknownClass: a statement or expression of a class the construct table has no row for fails its file,
// named — never read without its row (a newer Python's TryStar, here a table without Pass).
func TestEmitUnknownClass(t *testing.T) {
	l := testLanguage(t)
	var keep []string
	for _, c := range strings.Split(l.classNames, ",") {
		if c != "Pass" {
			keep = append(keep, c)
		}
	}
	l.classNames = strings.Join(keep, ",")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "p.py"), []byte("x = 1\npass\n"), 0o600))
	_, err := l.Emit(context.Background(), dir, "p.py")
	require.ErrorContains(t, err, "Pass at line 2 is no node class of the construct table")
	var rej *front.Rejected
	require.False(t, errors.As(err, &rej), "a check of the emitter is the emitter's failure, not the file's")
}

// TestEmitRejected: a file the interpreter's own decoder or parser rejects is stated as rejected (front.Rejected),
// with the interpreter's reason: a syntax error, an indentation error, a coding cookie naming no codec, bytes that
// are not the declared encoding's, a null byte.
func TestEmitRejected(t *testing.T) {
	l := testLanguage(t)
	dir := t.TempDir()
	for name, c := range map[string]struct{ src, why string }{
		"syntax.py": {"def half(:\n", "SyntaxError"},
		"indent.py": {"def f():\nreturn 1\n", "IndentationError"},
		"cookie.py": {"# -*- coding: no-such-codec -*-\nx = 1\n", "SyntaxError"},
		"bytes.py":  {"s = \"\xff\xfe\"\n", "SyntaxError"},
		"null.py":   {"x = 1\x00\n", "cannot contain null bytes"}, // a ValueError to 3.11, a SyntaxError from 3.12
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(c.src), 0o600))
		_, err := l.Emit(context.Background(), dir, name)
		var rej *front.Rejected
		require.True(t, errors.As(err, &rej), "%s: %v", name, err)
		require.ErrorContains(t, err, c.why, name)
	}
}

// scopedNodes are the lambdas and comprehensions of an emitted tree, in the tree's order: each with its first
// parameter (a lambda) or first target (a comprehension) and the names of the scope the emitter gave it (nil: none).
type scopedNode struct {
	own   string
	scope []string
	has   bool
}

func scopedNodes(t *testing.T, raw json.RawMessage, out *[]scopedNode) {
	t.Helper()
	switch {
	case bytes.HasPrefix(raw, []byte("[")):
		var list []json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &list))
		for _, r := range list {
			scopedNodes(t, r, out)
		}
	case bytes.HasPrefix(raw, []byte("{")):
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &fields))
		var class string
		if c, ok := fields["c"]; ok {
			require.NoError(t, json.Unmarshal(c, &class))
		}
		if class == "Lambda" || class == "ListComp" || class == "DictComp" {
			var n struct {
				Args struct {
					Args []struct {
						Arg string `json:"arg"`
					} `json:"args"`
				} `json:"args"`
				Generators []struct {
					Target struct {
						ID string `json:"id"`
					} `json:"target"`
				} `json:"generators"`
				Scope map[string][]string `json:"scope"`
			}
			require.NoError(t, json.Unmarshal(raw, &n))
			s := scopedNode{has: n.Scope != nil}
			if class == "Lambda" {
				s.own = n.Args.Args[0].Arg
			} else {
				s.own = n.Generators[0].Target.ID
			}
			for name := range n.Scope {
				s.scope = append(s.scope, name)
			}
			sortStrings(s.scope)
			*out = append(*out, s)
		}
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sortStrings(keys)
		for _, k := range keys {
			if k != "scope" {
				scopedNodes(t, fields[k], out)
			}
		}
	}
}

// TestEmitScopeOrder: every lambda and comprehension is written with its own scope's symbols, also when several of
// one kind stand on one line: each scope here binds one name x and reads the global g_x, so its symbols are exactly
// those two (a comprehension also holds its implicit first-iterable parameter .0). Under "from __future__ import
// annotations" an annotation is never evaluated: a lambda written in one has no scope.
func TestEmitScopeOrder(t *testing.T) {
	tests := []struct {
		name, src string
		unscoped  []string // the lambdas written in annotations the file never evaluates
	}{
		{name: "a comprehension in another's first iterable", src: "r = [g_a(a) for a in [g_b(b) for b in g_b]]\n"},
		{name: "a lambda in a lambda's default", src: "r = lambda a=(lambda b: g_b(b)): g_a(a)\n"},
		{name: "lambdas in a parameter's annotation and default",
			src: "def f(p: (lambda a: g_a(a)) = (lambda b: g_b(b)), *, k: (lambda c: g_c(c)) = (lambda d: g_d(d)), **kw: (lambda e: g_e(e))): pass\n"},
		{name: "lambdas in a comprehension's element and condition", src: "r = [(lambda a: g_a(a)) for x in xs if g_x(x) and (lambda b: g_b(b))(x)]\n"},
		{name: "lambdas in a dict comprehension's key and value", src: "r = {(lambda a: g_a(a)): (lambda b: g_b(b)) for x in xs if g_x(x)}\n"},
		{name: "annotations never evaluated", unscoped: []string{"a", "c", "d"},
			src: "from __future__ import annotations\nclass C:\n    s: T[lambda a: g_a(a)] = (lambda b: g_b(b))\n" +
				"    def m(self, v: T[lambda c: g_c(c)]) -> T[lambda d: g_d(d)]: return [g_e(e) for e in g_e]\n"},
	}
	l := testLanguage(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "m.py"), []byte(tt.src), 0o600))
			out, err := l.Emit(context.Background(), dir, "m.py")
			require.NoError(t, err)
			var d struct {
				Module json.RawMessage `json:"module"`
			}
			require.NoError(t, json.Unmarshal(out, &d))
			var nodes []scopedNode
			scopedNodes(t, d.Module, &nodes)
			require.NotEmpty(t, nodes)
			var unscoped []string
			for _, n := range nodes {
				if !n.has {
					unscoped = append(unscoped, n.own)
					continue
				}
				var names []string
				for _, s := range n.scope {
					if s != ".0" {
						names = append(names, s)
					}
				}
				require.ElementsMatch(t, []string{n.own, "g_" + n.own}, names, "the scope of the one binding %s", n.own)
			}
			sortStrings(unscoped)
			require.Equal(t, tt.unscoped, unscoped)
		})
	}
}
