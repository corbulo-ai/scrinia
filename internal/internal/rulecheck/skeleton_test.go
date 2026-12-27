package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/build"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readJSONL decodes every line of a JSON-lines file into T, refusing unknown fields.
func readJSONL[T any](t *testing.T, path string) []T {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var out []T
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var v T
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		require.NoError(t, dec.Decode(&v), sc.Text())
		out = append(out, v)
	}
	require.NoError(t, sc.Err())
	return out
}

func libSkeleton(t *testing.T) (string, *skeletonReport) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	rep, err := skeleton(skeletonOptions{src: "testdata/lib", module: "example.com/lib", version: "v1.0.0", out: out})
	require.NoError(t, err)
	return out, rep
}

// TestSkeleton_fixtureLibrary: the rules of testdata/lib, stated by hand from its source. Emitted: every exported
// function, every exported method of an exported type, of the unexported type an exported variable reaches
// (codec, through Default), and the methods exported interfaces declare (Stringer, Visitor); a generic function and
// a method of a generic type. Not emitted: the unexported function internal, hidden.Leak (nothing exported reaches
// hidden), Reader.String (promoted from Buffer: Buffer.String is the callee), an internal package, a command, a
// package built only for windows (both reported), and a nested module.
func TestSkeleton_fixtureLibrary(t *testing.T) {
	out, rep := libSkeleton(t)
	type want struct {
		key             string
		params, results int
		variadic        bool
		file            string
		line            int
	}
	wants := []want{
		{key: "#.Copy", params: 2, results: 2, file: "a.go", line: 9},
		{key: "#.Drop", params: 2, results: 1, file: "d.go", line: 26},
		{key: "#.Each", params: 2, file: "a.go", line: 12},
		{key: "#.Find", params: 2, results: 1, file: "a.go", line: 21},
		{key: "#.First", params: 1, results: 1, file: "d.go", line: 18},
		{key: "#.Hostname", results: 1, file: "a.go", line: 52},
		{key: "#.Join", params: 2, results: 1, variadic: true, file: "a.go", line: 6},
		{key: "#.Label", params: 2, file: "a.go", line: 46},
		{key: "#.Print", params: 1, results: 1, file: "a.go", line: 38},
		{key: "#.SetRank", params: 2, file: "a.go", line: 49},
		{key: "#.Sum", params: 1, results: 1, file: "d.go", line: 29},
		{key: "#.Use", params: 2, file: "c.go", line: 13},
		{key: "#.Walk", params: 2, file: "a.go", line: 31},
		{key: "#.Wrap", params: 2, results: 1, file: "c.go", line: 10},
		{key: "#Buffer.String", results: 1, file: "b.go", line: 10},
		{key: "#Buffer.Write", params: 1, results: 2, file: "b.go", line: 7},
		{key: "#Count.Value", results: 1, file: "b.go", line: 52},
		{key: "#Counter.Inc", results: 1, file: "d.go", line: 7},
		{key: "#Counter.Safe", results: 1, file: "d.go", line: 10},
		{key: "#Server.Serve", params: 1, file: "c.go", line: 22},
		{key: "#Stringer.String", results: 1, file: "b.go", line: 18},
		{key: "#Visitor.Visit", params: 1, results: 1, file: "b.go", line: 14},
		{key: "#codec.Encode", params: 1, results: 1, file: "b.go", line: 41},
		{key: "/gen#.Map", params: 2, results: 1, file: "gen/gen.go", line: 4},
		{key: "/gen#Box.Get", results: 1, file: "gen/gen.go", line: 10},
	}
	var expected []skeletonRule
	for _, w := range wants {
		head, recvName, _ := strings.Cut(w.key, "#")
		recv, name, _ := strings.Cut(recvName, ".")
		expected = append(expected, skeletonRule{
			Pkg: "example.com/lib" + head, Recv: recv, Name: name, Module: "example.com/lib",
			Versions: skeletonRange{"v1.0.0", "v1.0.0"},
			Summary:  skeletonSummary{Params: w.params, Variadic: w.variadic, Results: w.results},
			Sources:  []string{fmt.Sprintf("example.com/lib@v1.0.0 %s:%d: declaration", w.file, w.line)},
		})
	}
	assert.Equal(t, expected, readJSONL[skeletonRule](t, filepath.Join(out, "rules.jsonl")))
	assert.Equal(t, 3, rep.packages) // example.com/lib, gen, sub (sub declares no function)
	assert.Equal(t, len(wants), rep.rules)
	assert.Equal(t, []string{
		"example.com/lib/cmd/tool: a command (package main), not importable",
		"example.com/lib/winonly: no file of it is built for linux/amd64, so no rule is written for it (nothing to fill)",
	}, rep.skipped)

	// The record holds the format's fields and nothing else.
	data, err := os.ReadFile(filepath.Join(out, "rules.jsonl"))
	require.NoError(t, err)
	first, _, _ := strings.Cut(string(data), "\n")
	assert.Equal(t, `{"pkg":"example.com/lib","recv":"","name":"Copy","module":"example.com/lib","versions":{"min":"v1.0.0","max":"v1.0.0"},"summary":{"params":2,"variadic":false,"results":2,"complete":false},"sources":["example.com/lib@v1.0.0 a.go:9: declaration"]}`, first)
}

// TestSkeleton_notes: what each declaration says, stated by hand. pointer_like "no": nothing below the position can
// be written and a result cannot share memory with an input; callable: function, interface (with a method), no, or
// unknown (a type parameter's).
func TestSkeleton_notes(t *testing.T) {
	out, _ := libSkeleton(t)
	notes := map[string]skeletonNote{}
	for _, n := range readJSONL[skeletonNote](t, filepath.Join(out, "notes.jsonl")) {
		notes[n.Pkg+"#"+n.Recv+"."+n.Name] = n
	}
	assert.Len(t, notes, 25)
	in := func(typ, ptr, call string) notedSlot { return notedSlot{Type: typ, PointerLike: ptr, Callable: call} }
	res := func(typ, ptr string) notedSlot { return notedSlot{Type: typ, PointerLike: ptr} }
	recv := func(s notedSlot) *notedSlot { return &s }
	tests := []skeletonNote{
		{Pkg: "example.com/lib", Name: "Join", Doc: "Join joins parts with sep.\n",
			Params:  []notedSlot{in("string", "no", "no"), in("...string", "no", "no")},
			Results: []notedSlot{res("string", "no")}},
		{Pkg: "example.com/lib", Recv: "Buffer", Name: "Write", Doc: "Write appends p.\n", Receiver: recv(in("*Buffer", "yes", "no")),
			Params:  []notedSlot{in("[]byte", "yes", "no")},
			Results: []notedSlot{res("int", "no"), res("error", "yes")}},
		{Pkg: "example.com/lib", Recv: "Count", Name: "Value", Doc: "Value is the count.\n", Receiver: recv(in("Count", "no", "no")),
			Params: []notedSlot{}, Results: []notedSlot{res("int", "no")}},
		{Pkg: "example.com/lib", Recv: "codec", Name: "Encode", Doc: "Encode encodes n.\n", Receiver: recv(in("codec", "no", "no")),
			Params: []notedSlot{in("int", "no", "no")}, Results: []notedSlot{res("[]byte", "yes")}},
		{Pkg: "example.com/lib", Name: "Wrap", Doc: "Wrap returns h unchanged.\n",
			Params:  []notedSlot{in("Handler", "yes", "function"), in("string", "no", "no")},
			Results: []notedSlot{res("Handler", "yes")}},
		{Pkg: "example.com/lib", Name: "Walk", Doc: "Walk calls v.Visit for each number.\n",
			Params: []notedSlot{in("[]int", "yes", "no"), in("Visitor", "yes", "interface")}, Results: []notedSlot{}},
		{Pkg: "example.com/lib", Name: "Use", Doc: "Use takes a value it cannot call.\n",
			Params: []notedSlot{in("any", "yes", "no"), in("Other", "no", "no")}, Results: []notedSlot{}},
		{Pkg: "example.com/lib", Name: "Label", Doc: "Label notes the tag's text on the item.\n",
			Params: []notedSlot{in("*Item", "yes", "no"), in("sub.Tag", "no", "no")}, Results: []notedSlot{}},
		{Pkg: "example.com/lib", Recv: "Visitor", Name: "Visit", Receiver: recv(in("Visitor", "yes", "interface")),
			Params: []notedSlot{in("int", "no", "no")}, Results: []notedSlot{res("bool", "no")}, InterfaceMethod: true},
		{Pkg: "example.com/lib/gen", Name: "Map", Doc: "Map applies f to each element of xs.\n",
			Params:  []notedSlot{in("[]T", "yes", "no"), in("func(T) T", "yes", "function")},
			Results: []notedSlot{res("[]T", "yes")}},
		{Pkg: "example.com/lib/gen", Recv: "Box", Name: "Get", Doc: "Get is the value held.\n", Receiver: recv(in("*Box[T]", "yes", "no")),
			Params: []notedSlot{}, Results: []notedSlot{res("T", "unknown")}},
	}
	for _, want := range tests {
		key := want.Pkg + "#" + want.Recv + "." + want.Name
		t.Run(key, func(t *testing.T) { assert.Equal(t, want, notes[key]) })
	}
}

// TestSkeleton_passesTheValidator: the skeleton's rules have no finding of any check, on the fixture library and on
// the whole standard library of the local Go source tree.
func TestSkeleton_passesTheValidator(t *testing.T) {
	out, _ := libSkeleton(t)
	rules := filepath.Join(out, "rules.jsonl")
	assert.Equal(t, []string{}, findings(t, options{rules: []string{rules}, src: "testdata/lib", module: "example.com/lib", version: "v1.0.0"}))

	root := filepath.Join(build.Default.GOROOT, "src")
	out = filepath.Join(t.TempDir(), "std")
	rep, err := skeleton(skeletonOptions{src: root, module: "std", version: goRelease(t), out: out})
	require.NoError(t, err)
	require.Positive(t, rep.rules)
	o := stdOptions(t, filepath.Join(out, "rules.jsonl"))
	checked, err := run(o)
	require.NoError(t, err)
	assert.Equal(t, rep.rules, checked.rules)
	assert.Empty(t, checked.findings)
}

// TestSkeleton_refuses: no source, a module cache directory or a Go source tree of another version than -module's,
// and an output that would overwrite a file are errors.
func TestSkeleton_refuses(t *testing.T) {
	dir := t.TempDir()
	_, err := skeleton(skeletonOptions{src: filepath.Join(dir, "absent"), module: "example.com/m", version: "v1.0.0", out: filepath.Join(dir, "o1")})
	require.ErrorContains(t, err, "fetched beforehand, never by this tool")

	cached := filepath.Join(dir, "m@v1.2.0")
	require.NoError(t, os.MkdirAll(cached, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(cached, "m.go"), []byte("package m\n\n// F is f.\nfunc F() {}\n"), 0o644))
	_, err = skeleton(skeletonOptions{src: cached, module: "example.com/m", version: "v1.0.0", out: filepath.Join(dir, "o2")})
	require.ErrorContains(t, err, "is version v1.2.0 of its module, not v1.0.0")
	rep, err := skeleton(skeletonOptions{src: cached, module: "example.com/m", version: "v1.2.0", out: filepath.Join(dir, "o2")})
	require.NoError(t, err)
	assert.Equal(t, 1, rep.rules)
	_, err = skeleton(skeletonOptions{src: cached, module: "example.com/m", version: "v1.2.0", out: filepath.Join(dir, "o2")})
	require.ErrorContains(t, err, "file exists")

	root := filepath.Join(build.Default.GOROOT, "src")
	_, err = skeleton(skeletonOptions{src: root, module: "std", version: "go1.0.0", out: filepath.Join(dir, "o3")})
	require.ErrorContains(t, err, "is the standard library of "+goRelease(t)+", not go1.0.0")
}

func TestSkeleton_command(t *testing.T) {
	var out, errOut bytes.Buffer
	dir := filepath.Join(t.TempDir(), "out")
	code := realMain([]string{"skeleton", "-src", "testdata/lib", "-module", "example.com/lib@v1.0.0", "-out", dir}, &out, &errOut)
	assert.Equal(t, 0, code, errOut.String())
	assert.Equal(t, "not read: example.com/lib/cmd/tool: a command (package main), not importable\n"+
		"not read: example.com/lib/winonly: no file of it is built for linux/amd64, so no rule is written for it (nothing to fill)\n3 packages, 25 rules\n", out.String())

	for _, args := range [][]string{
		{"skeleton", "-src", "testdata/lib", "-module", "example.com/lib@v1.0.0"},
		{"skeleton", "-src", "testdata/lib", "-module", "example.com/lib", "-out", dir},
	} {
		assert.Equal(t, 2, realMain(args, &out, &errOut), args)
	}
}
