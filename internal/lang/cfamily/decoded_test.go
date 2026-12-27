package cfamily

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	clang "github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// oneDialect is a dialect of .cc files compiled by the toolchain's C++ driver, with no table: what an emit and a
// decode need.
type oneDialect struct{}

func (oneDialect) Name() string                      { return "stand-in" }
func (oneDialect) Claims(p string) bool              { return strings.HasSuffix(p, ".cc") }
func (oneDialect) Compiled(p string) bool            { return strings.HasSuffix(p, ".cc") }
func (oneDialect) Driver(tc clang.Toolchain) string  { return tc.CXX }
func (oneDialect) Flags() []string                   { return nil }
func (oneDialect) Standard(map[string]string) string { return "" }
func (oneDialect) Table() (*Table, error)            { return nil, nil }
func (oneDialect) Library() string                   { return "c++" }
func (oneDialect) UndefinedFails() bool              { return false }
func (oneDialect) Profile() model.Profile            { return model.Profile{} }
func (oneDialect) Code() ([32]byte, error)           { return [32]byte{1}, nil }

// standInCompiler is a compiler whose driver is a shell script: asked for its version it answers, asked to build
// the emitter it writes an empty file, and asked to compile a unit it prints output and exits with status exit.
func standInCompiler(t *testing.T, output string, exit string) (*Language, *compiler, string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "unit.json")
	require.NoError(t, os.WriteFile(out, []byte(output), 0o644))
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'clang version 14.0.0 (a stand-in)'; exit 0; fi\n" +
		"case \" $* \" in *\" -shared \"*) while [ $# -gt 1 ]; do [ \"$1\" = -o ] && o=\"$2\"; shift; done; : > \"$o\"; exit 0 ;; esac\n" +
		"cat '" + out + "'\nexit " + exit + "\n"
	tc := clang.Toolchain{CC: filepath.Join(dir, "cc"), CXX: filepath.Join(dir, "cxx"), LLVMConfig: filepath.Join(dir, "llvm-config")}
	testexec.Write(t, tc.CC, script)
	testexec.Write(t, tc.CXX, script)
	testexec.Write(t, tc.LLVMConfig, "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 14.0.0; exit 0; fi\necho -I/stand-in\n")
	p, err := clang.Identify(context.Background(), tc, filepath.Join(dir, "emitters"))
	require.NoError(t, err)
	l := &Language{tc: tc, plugin: p, ds: []dialect{{d: oneDialect{}}}}
	checkout := filepath.Join(dir, "checkout")
	require.NoError(t, os.MkdirAll(checkout, 0o755))
	return l, &compiler{l: l, units: map[string][]flag{}}, checkout
}

const oneDecl = `{"emitter":"okemit/1","decls":[{"decl":"Function","file":"a.cc","at":4,"self":{"kind":"Function","name":"f","q":"f","usr":"c:@F@f#","sig":"()","file":"a.cc"},"s":0,"e":12,"params":[],"body":null}],"skipped":[],"errors":[{"file":"a.cc","s":3}],"absent":[]FATAL,"files":["a.cc"]}`

// TestUnitDecodedOnce: a unit's emitter output is decoded once, whether or not clang reported errors on it. A unit
// clang exits non-zero on is judged by its emit from the output's head (a whole document, no fatal mark), its
// declarations not decoded there; the unit's reader decodes them (before, the emit decoded the whole tree and the
// reader again: on a C++ repository whose units mostly lack a header, 48 of 104 s of decode CPU). A unit clang
// accepts is decoded by its reader alone; a fatal unit is rejected; a truncated output is no tree.
func TestUnitDecodedOnce(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, exit string
	}{{"clang reported errors and recovered", "1"}, {"clang accepted the unit", "0"}} {
		l, c, checkout := standInCompiler(t, strings.Replace(oneDecl, "FATAL", "", 1), tc.exit)
		before, declsBefore := decodes.Load(), declDecodes.Load()
		b, err := c.Emit(ctx, checkout, "a.cc")
		require.NoError(t, err, tc.name)
		_, u, err := l.decodeUnit(front.Output{Path: "a.cc", Bytes: b}, newSharedDecls())
		require.NoError(t, err, tc.name)
		require.Len(t, u.Decls, 1)
		require.Equal(t, "f", u.Decls[0].Self.Q)
		require.Equal(t, int64(1), decodes.Load()-before, "%s: decodes of the unit's output", tc.name)
		require.Equal(t, int64(1), declDecodes.Load()-declsBefore, "%s: decodes of its declaration", tc.name)
	}
	_, c, checkout := standInCompiler(t, strings.Replace(oneDecl, "FATAL", `,"fatal":true`, 1), "1")
	_, err := c.Emit(ctx, checkout, "a.cc")
	var rejected *front.Rejected
	require.ErrorAs(t, err, &rejected, "clang stopped on a fatal error of the file")

	_, c, checkout = standInCompiler(t, strings.Replace(oneDecl, "FATAL", "", 1)[:len(oneDecl)/2], "1")
	_, err = c.Emit(ctx, checkout, "a.cc")
	require.Error(t, err, "a truncated output")
	require.NotErrorAs(t, err, &rejected)
}

// unitOf is an emitter output of the given declarations.
func unitOf(decls ...string) []byte {
	return []byte(`{"emitter":"okemit/1","decls":[` + strings.Join(decls, ",") + `],"skipped":[],"errors":[],"absent":[],"files":["a.h"]}`)
}

func declOf(name string, at int) string {
	return fmt.Sprintf(`{"decl":"Function","file":"a.h","at":%d,"self":{"kind":"Function","name":"%s","q":"%s","usr":"c:@F@%s#","sig":"()","file":"a.h"},"s":0,"e":12,"params":[],"body":null}`, at, name, name, name)
}

// TestHeaderDeclarationsDecodedOnce: a declaration two outputs of a unit write with the same bytes (a header both
// include) is decoded once and is one declaration; one written with other bytes (another offset: another macro or
// arm) is decoded on its own; an output with no sharing decodes all of its own. What the program keeps is the same
// either way: the first unit's declarations, in order.
func TestHeaderDeclarationsDecodedOnce(t *testing.T) {
	sh := newSharedDecls()
	before := declDecodes.Load()
	u1, err := decode(unitOf(declOf("f", 4), declOf("g", 20)), sh)
	require.NoError(t, err)
	u2, err := decode(unitOf(declOf("g", 20), declOf("f", 4), declOf("f", 40)), sh)
	require.NoError(t, err)
	require.Equal(t, int64(3), declDecodes.Load()-before, "f@4, g@20 and f@40, each once")
	require.Same(t, u1.Decls[0], u2.Decls[1])
	require.Same(t, u1.Decls[1], u2.Decls[0])
	require.NotSame(t, u1.Decls[0], u2.Decls[2])
	require.Equal(t, uint32(40), u2.Decls[2].At)

	alone, err := decode(unitOf(declOf("g", 20), declOf("f", 4), declOf("f", 40)), nil)
	require.NoError(t, err)
	require.Equal(t, int64(6), declDecodes.Load()-before)
	for i := range alone.Decls {
		require.Equal(t, *alone.Decls[i], *u2.Decls[i], "declaration %d decodes the same shared or not", i)
	}

	none, err := decode([]byte(`{"emitter":"okemit/1","decls":[],"skipped":[],"errors":[],"absent":[],"files":[]}`), sh)
	require.NoError(t, err)
	require.NotNil(t, none.Decls)
	require.Empty(t, none.Decls)
	_, err = decode(unitOf(strings.Replace(declOf("h", 1), `"main"`, `"mane"`, 1)+`,{"decl":"Function","bogus":1}`), sh)
	require.ErrorContains(t, err, "unknown field", "a declaration is decoded strictly, shared or not")
}

// TestDecodeSplitStrict: an output read in parts (its declarations one at a time, the rest without them) reads as
// the whole document decoded strictly did: the same unit for any member order and white space, and an error for an
// output cut off anywhere, an unknown member, a malformed declaration or another emitter.
func TestDecodeSplitStrict(t *testing.T) {
	doc := unitOf(declOf("f", 4), declOf("g", 20))
	u, err := decode(doc, nil)
	require.NoError(t, err)
	var whole unitDoc
	require.NoError(t, json.Unmarshal(doc, &whole))
	require.Equal(t, whole, *u)
	spaced := []byte(` { "files" : ["a.h"] , "decls" : [ ` + declOf("f", 4) + ` , ` + declOf("g", 20) + ` ] ,"emitter":"okemit/1","skipped":[],"errors":[],"absent":[] } `)
	v, err := decode(spaced, nil)
	require.NoError(t, err)
	require.Equal(t, *u, *v)
	for n := 1; n < len(doc); n++ {
		_, err := decode(doc[:n], nil)
		require.Error(t, err, "cut at %d", n)
		_, err = head(doc[:n])
		require.Error(t, err, "head cut at %d", n)
	}
	for _, bad := range []string{
		strings.Replace(string(doc), `"files"`, `"filez"`, 1),
		strings.Replace(string(doc), `"at":4,`, `"at":4,"extra":1,`, 1),
		strings.Replace(string(doc), `"at":4,`, `"at":"4",`, 1),
		strings.Replace(string(doc), `"okemit/1"`, `"okemit/2"`, 1),
		strings.Replace(string(doc), `"decls":[`, `"decls":{`, 1),
	} {
		_, err := decode([]byte(bad), nil)
		require.Error(t, err, bad)
	}
	none, err := decode([]byte(`{"emitter":"okemit/1","decls":null}`), nil)
	require.NoError(t, err)
	require.Nil(t, none.Decls)
}

// TestDroppedDeclarationLeavesTheShare: a declaration the program drops (the same key as one added first, other
// bytes: a header another unit reads another way) is not held by the share past its adding; the kept ones are.
func TestDroppedDeclarationLeavesTheShare(t *testing.T) {
	p := (&Language{ds: []dialect{{d: oneDialect{}}}}).Reader().(*program)
	other := strings.Replace(declOf("f", 4), `"e":12`, `"e":13`, 1)
	p.Decode(front.Output{Path: "u0.cc", Bytes: unitOf(declOf("f", 4), declOf("g", 20))})()
	p.Decode(front.Output{Path: "u1.cc", Bytes: unitOf(other, declOf("g", 20))})()
	require.Len(t, p.decls, 2)
	require.Len(t, p.sh.by, 2, "f@4 and g@20 as kept; the variant of f@4 is let go")
	require.Len(t, p.sh.of, 2)
	for _, d := range p.decls {
		_, held := p.sh.of[d]
		require.True(t, held)
	}
}

// TestProgramSameSharedOrNot: the program a unit's outputs make is the same whether their declarations are shared
// or each decoded on its own.
func TestProgramSameSharedOrNot(t *testing.T) {
	outs := [][]byte{unitOf(declOf("f", 4), declOf("g", 20)), unitOf(declOf("g", 20), declOf("f", 4), declOf("f", 40))}
	read := func(sh *sharedDecls) []Decl {
		p := (&Language{ds: []dialect{{d: oneDialect{}}}}).Reader().(*program)
		p.sh = sh
		for i, b := range outs {
			p.Decode(front.Output{Path: fmt.Sprintf("u%d.cc", i), Bytes: b})()
		}
		var ds []Decl
		for _, d := range p.decls {
			ds = append(ds, *d)
		}
		return ds
	}
	shared, alone := read(newSharedDecls()), read(nil)
	require.Len(t, shared, 3)
	require.Equal(t, alone, shared)
}
