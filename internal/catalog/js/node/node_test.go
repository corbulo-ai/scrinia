package node

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

var modules = []string{"node:fs", "node:fs/promises", "node:path", "node:vm", "node:net"}

func assembled(t *testing.T) *c.Catalog {
	t.Helper()
	cat, err := c.New(New(modules))
	require.NoError(t, err)
	return cat
}

func one(t *testing.T, cat *c.Catalog, callee c.Callee) *c.Entry {
	t.Helper()
	es := cat.Lookup(callee)
	require.Len(t, es, 1, "%s has one rule", callee)
	return es[0]
}

// Every rule is a node: module's or a global's, sourced in this package; every module given is Standard, also one
// no contract names (node:vm: its callees are Runtime gaps).
func TestPackageShape(t *testing.T) {
	cat := assembled(t)
	for _, m := range modules {
		require.True(t, cat.Standard(m), m)
	}
	require.False(t, cat.Standard("npm:fs-extra"))
	p := New(modules)
	for _, e := range p.Entries {
		require.True(t, strings.HasPrefix(e.Callee.Pkg, "node:") || e.Callee.Pkg == s.Global, e.Callee.String())
		require.True(t, strings.HasPrefix(e.Source, "internal/catalog/js/node/"), "%s source %s", e.Callee, e.Source)
	}
	t.Logf("node contracts: %d, member rules: %d", len(p.Entries), len(p.Members))
}

func TestContracts(t *testing.T) {
	cat := assembled(t)
	g := mod(s.Global)
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"process.exit ends the process", g.cls(process, "exit"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, model.LeaveProcessExit, e.Exit)
			require.True(t, e.Summary.NoReturn)
		}},
		{"process.nextTick schedules with the arguments after the callback", g.cls(process, "nextTick"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.A1, *e.Summary.Callbacks[0].Rest)
			require.Contains(t, e.Labels, model.LabelSchedule)
		}},
		{"readFile calls its last function argument later with (error, data)", mod("node:fs").fn("readFile"), func(t *testing.T, e *c.Entry) {
			cb := e.Summary.Callbacks[0]
			require.Equal(t, c.LastFunc(), cb.Function)
			require.Equal(t, c.WhenLater, cb.When)
			require.Len(t, cb.Params, 2)
			require.Contains(t, e.Labels, model.LabelFile)
		}},
		{"writeFileSync is a file effect on its path and returns nothing", mod("node:fs").fn("writeFileSync"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.NilAlways, e.Summary.Results[0].Nil)
			require.Equal(t, []c.OperandRole{{Role: model.EffectPath, At: s.A0}}, e.Roles)
		}},
		{"fs/promises.readFile resolves later", mod("node:fs/promises").fn("readFile"), func(t *testing.T, e *c.Entry) {
			require.True(t, e.Summary.Results[0].Fresh)
			require.Empty(t, e.Summary.Callbacks)
		}},
		{"path.join computes from all its arguments", mod("node:path").fn("join"), func(t *testing.T, e *c.Entry) {
			require.True(t, e.Summary.Variadic)
			require.Equal(t, []c.Flow{{From: s.A0, To: s.R0, How: c.HowDerived}}, e.Summary.Flows)
		}},
		{"an emitter's on registers under the event name and returns the emitter", mod("globalThis").cls("NodeJS.EventEmitter", "on"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.WireRegister, e.Wiring[0].Kind)
			require.Equal(t, s.Self, *e.Summary.Results[0].Alias)
		}},
		{"emit publishes", mod("globalThis").cls("NodeJS.EventEmitter", "emit"), func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelPublish) }},
		{"a worker thread spawns", mod("node:worker_threads").cls("Worker", "constructor"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Labels, model.LabelSpawn)
		}},
		{"exec runs a command", mod("node:child_process").fn("exec"), func(t *testing.T, e *c.Entry) { require.Contains(t, e.Labels, model.LabelProcExec) }},
		{"createServer's listener is the root handler", mod("node:http").fn("createServer"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.WireServe, e.Wiring[0].Kind)
			require.True(t, e.Wiring[0].Deferred(false), "the last argument has no stored form yet")
			// the listener's first parameter is the client's request; net's createServer passes a socket, no request
			// of node:http's request and response classes
			require.Equal(t, []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest, Class: &c.ClassName{Pkg: "node:http", Name: "IncomingMessage"}},
				{Kind: c.PassMade, Class: &c.ClassName{Pkg: "node:http", Name: "ServerResponse"}}}, e.Summary.Callbacks[0].Params)
			ctor := one(t, cat, mod("node:http").cls("Server", "constructor"))
			require.Equal(t, e.Summary.Callbacks, ctor.Summary.Callbacks, "new http.Server(listener) is createServer's")
			require.Equal(t, []c.Passed{c.Made(), c.Made()}, one(t, cat, mod("node:net").fn("createServer")).Summary.Callbacks[0].Params)
		}},
		{"assert.fail always throws", mod("node:assert").fn("fail"), func(t *testing.T, e *c.Entry) { require.Equal(t, model.LeavePanic, e.Exit) }},
		{"node:test's test registers a test entry", mod("node:test").fn("test"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, model.EntryTest, e.Wiring[0].Entry)
		}},
		{"gunzipSync decodes argument 0", mod("node:zlib").fn("gunzipSync"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Flow{{From: s.A0, To: s.R0, How: c.HowDerived}}, e.Summary.Flows)
		}},
		{"hash.update feeds the hash and returns it", mod("node:crypto").cls("Hash", "update"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, s.Self, *e.Summary.Results[0].Alias)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, one(t, cat, tt.callee)) })
	}
	for _, miss := range []c.Callee{c.Fn("npm:fs-extra", "readFile"), c.Fn("src/fs.ts", "readFile"), c.Fn(s.Global, "exit"),
		c.M("src/app.ts", "Process", "exit"), mod("node:fs").fn("readFileAsync")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
}

// process.env.X is an environment read keyed by the member's name; a member of another type is not.
func TestMembers(t *testing.T) {
	cat := assembled(t)
	r := cat.Member(c.Member{Pkg: s.Global, Type: "NodeJS.ProcessEnv", Name: "DATABASE_URL"})
	require.NotNil(t, r)
	require.Equal(t, []c.Wiring{{Kind: c.WireConfigEnv, KeyIsMember: true}}, r.Wiring)
	require.Nil(t, cat.Member(c.Member{Pkg: "src/env.ts", Type: "ProcessEnv", Name: "DATABASE_URL"}))
	require.NotNil(t, cat.Member(c.Member{Pkg: s.Global, Type: process, Name: "argv"}))
	whole := cat.Member(c.Member{Pkg: s.Global, Type: process, Name: "env"})
	require.NotNil(t, whole, "the environment handed on whole is a value from outside")
	require.Equal(t, model.InputEnv, whole.Input)
	require.Nil(t, cat.Member(c.Member{Pkg: s.Global, Type: process, Name: "pid"}))
}
