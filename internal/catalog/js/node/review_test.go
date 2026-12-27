package node

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func flow(from, to c.Endpoint, how c.How) c.Flow { return c.Flow{From: from, To: to, How: how} }

// Results as @types/node 25.3.3 declares them and the Node docs describe them.
func TestNodeResults(t *testing.T) {
	cat := assembled(t)
	g := mod(s.Global)
	tests := []struct {
		name   string
		callee c.Callee
		check  func(t *testing.T, e *c.Entry)
	}{
		{"process.on returns the process (`): this`)", g.cls(process, "on"), func(t *testing.T, e *c.Entry) { require.Equal(t, s.Self, *e.Summary.Results[0].Alias) }},
		{"process.once likewise", g.cls(process, "once"), func(t *testing.T, e *c.Entry) { require.Equal(t, s.Self, *e.Summary.Results[0].Alias) }},
		{"exec returns a ChildProcess and calls only a function callback", mod("node:child_process").fn("exec"), func(t *testing.T, e *c.Entry) {
			require.True(t, e.Summary.Results[0].Fresh)
			require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function)
		}},
		{"execFile likewise", mod("node:child_process").fn("execFile"), func(t *testing.T, e *c.Entry) { require.True(t, e.Summary.Results[0].Fresh) }},
		{"stream.finished returns a cleanup function", mod("node:stream").fn("finished"), func(t *testing.T, e *c.Entry) { require.True(t, e.Summary.Results[0].Fresh) }},
		{"stream.pipeline returns the destination, never the callback, and calls only a function callback", mod("node:stream").fn("pipeline"), func(t *testing.T, e *c.Entry) {
			require.Nil(t, e.Summary.Results[0].Alias)
			require.ElementsMatch(t, []c.Flow{flow(s.A1, s.R0, c.HowCopy), flow(s.A0.Elem(), s.A1.Elem(), c.HowCopy)}, e.Summary.Flows,
				"the result is one of the streams after the source (the destination), which receive the source's data")
			require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function)
		}},
		{"randomBytes(size, cb) returns undefined; randomBytes(size) a new buffer", mod("node:crypto").fn("randomBytes"), func(t *testing.T, e *c.Entry) {
			require.False(t, e.Summary.Results[0].Fresh)
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
			require.ElementsMatch(t, []c.Conditional{
				{Result: &c.Result{Nil: c.NilAlways}, Cond: *c.Arity(s.A1, c.FormFunction)},
				{Result: &c.Result{Fresh: true, Nil: c.NilNever}, Cond: *c.Arity(s.A1, c.FormAbsent)},
			}, e.Summary.Conditional)
		}},
		{"mkdirSync returns undefined unless recursive creates a directory", mod("node:fs").fn("mkdirSync"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
		}},
		{"statSync with throwIfNoEntry false returns undefined", mod("node:fs").fn("statSync"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil)
		}},
		{"lstatSync likewise", mod("node:fs").fn("lstatSync"), func(t *testing.T, e *c.Entry) { require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil) }},
		{"readFileSync is never absent", mod("node:fs").fn("readFileSync"), func(t *testing.T, e *c.Entry) { require.Equal(t, c.NilNever, e.Summary.Results[0].Nil) }},
		{"util.parseArgs reads options.args when given", mod("node:util").fn("parseArgs"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.At("args").Elem(), s.R0.Elem(), c.HowDerived))
		}},
		{"timers/promises setTimeout resolves with the value unchanged", mod("node:timers/promises").fn("setTimeout"), func(t *testing.T, e *c.Entry) {
			require.Equal(t, []c.Flow{flow(s.A1, s.R0.Elem(), c.HowCopy)}, e.Summary.Flows)
		}},
		{"readline.createInterface(input) takes the stream positionally", mod("node:readline").fn("createInterface"), func(t *testing.T, e *c.Entry) {
			require.Contains(t, e.Summary.Flows, flow(s.A0.Elem(), s.R0.Elem(), c.HowDerived))
		}},
		{"dns.lookup calls back with (err, address, family)", mod("node:dns").fn("lookup"), func(t *testing.T, e *c.Entry) { require.Len(t, e.Summary.Callbacks[0].Params, 3) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.check(t, one(t, cat, tt.callee)) })
	}
}

// Buffers: a subarray or slice and a Buffer over an ArrayBuffer share the receiver's memory (Node docs: "modifying
// the new Buffer slice will modify the original"), so they are not fresh copies; concat's elements are the bytes of
// the input buffers; a cipher's update buffers the partial block that final emits.
func TestBufferMemory(t *testing.T) {
	cat := assembled(t)
	g := mod(s.Global)
	for _, callee := range []c.Callee{g.cls("Buffer", "subarray"), g.cls("Buffer", "slice"), g.cls("BufferConstructor", "from")} {
		e := one(t, cat, callee)
		require.False(t, e.Summary.Results[0].Fresh, callee.String())
		require.False(t, e.Summary.Complete, "%s: the shared memory has no endpoint", callee)
	}
	concat := one(t, cat, g.cls("BufferConstructor", "concat"))
	require.Equal(t, []c.Flow{flow(s.A0.Elem().Elem(), s.R0.Elem(), c.HowCopy)}, concat.Summary.Flows)
	for _, recv := range []string{"Cipheriv", "Decipheriv"} {
		e := one(t, cat, mod("node:crypto").cls(recv, "update"))
		require.Contains(t, e.Summary.Flows, flow(s.A0, s.Self, c.HowDerived), recv)
	}
}

// Trailing callbacks are the last function argument: write(chunk), end(), listen(port), request(url) and
// createServer(opts) call nothing that is not a function.
func TestTrailingCallbacks(t *testing.T) {
	cat := assembled(t)
	for _, callee := range []c.Callee{mod("node:stream").cls("Writable", "write"), mod("node:stream").cls("Writable", "end"),
		mod("node:net").cls("Server", "listen"), mod("node:http").fn("request"), mod("node:http").fn("createServer"),
		mod("node:fs").fn("watch"), mod("node:fs").fn("readFile"), mod("node:test").fn("test"), mod("node:crypto").fn("scrypt")} {
		e := one(t, cat, callee)
		require.Equal(t, c.LastFunc(), e.Summary.Callbacks[0].Function, callee.String())
	}
}

// node:test: an each-hook runs once per test; a MockTracker's method, getter and setter replace obj[name], and the
// mocks call the implementations given (Open: through the result function).
func TestNodeTesting(t *testing.T) {
	cat := assembled(t)
	tm := mod("node:test")
	for _, name := range []string{"beforeEach", "afterEach"} {
		require.Equal(t, c.WhenRepeated, one(t, cat, tm.fn(name)).Summary.Callbacks[0].When, name)
	}
	for _, name := range []string{"before", "after"} {
		require.Equal(t, c.WhenLater, one(t, cat, tm.fn(name)).Summary.Callbacks[0].When, name)
	}
	for _, name := range []string{"method", "getter", "setter"} {
		e := one(t, cat, tm.cls("MockTracker", name))
		require.Equal(t, []c.Endpoint{s.A0.Elem()}, e.Summary.Writes, name)
		require.False(t, e.Summary.Complete, name)
	}
	require.False(t, one(t, cat, tm.cls("MockTracker", "fn")).Summary.Complete)
	require.Empty(t, cat.Lookup(tm.cls("MockTracker", "timers")), "timers is a property")
}

// Keys: the http message classes redeclare on/once (http.d.ts), so they are emitters; write and end are
// stream.Writable's; FileHandle is fs/promises'; http.Server and https.Server inherit net.Server's listen and
// close, and node:http2 has no request, get or Server class of that shape. req.headers is IncomingMessage's.
func TestNodeKeys(t *testing.T) {
	cat := assembled(t)
	h := mod("node:http")
	for _, recv := range []string{"OutgoingMessage", "ClientRequest", "IncomingMessage", "ServerResponse"} {
		if recv == "ServerResponse" {
			continue // ServerResponse inherits OutgoingMessage's on
		}
		require.Len(t, cat.Lookup(h.cls(recv, "on")), 1, recv)
	}
	for _, miss := range []c.Callee{h.cls("ClientRequest", "write"), h.cls("ClientRequest", "end"), h.cls("OutgoingMessage", "write"),
		h.cls("OutgoingMessage", "end"), mod("node:fs").cls("FileHandle", "readFile"), h.cls("Server", "listen"), h.cls("Server", "close"),
		mod("node:https").cls("Server", "listen"), mod("node:http2").fn("request"), mod("node:http2").fn("get"),
		mod("node:http2").cls("Server", "listen")} {
		require.Empty(t, cat.Lookup(miss), miss.String())
	}
	r := cat.Member(c.Member{Pkg: "node:http", Type: "IncomingMessage", Name: "headers"})
	require.NotNil(t, r)
	require.Equal(t, model.InputHeader, r.Input)
}
