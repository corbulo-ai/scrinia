// Package web is the catalogue of the DOM and Web platform globals of lib.dom.d.ts that the Node and browser
// environments share or a browser adds (tier Standard): fetch and its Request, Response and Headers; URL and
// URLSearchParams; TextEncoder and TextDecoder; base64; Web Storage; event targets and their listeners; timers and
// animation frames; the console; Web Crypto; workers, message ports and sockets.
//
// As for the ECMAScript globals (package ecma), the behaviour is host code: these are hand contracts, and a
// Standard callee without one is a typed gap with reason Runtime (the Standard tier). Keys follow
// ("Catalogue keys"): a global function is (globalThis, "", name), a member is keyed on the lib.dom interface
// declaring it (localStorage.getItem is (globalThis, Storage, getItem)); window.fetch names the member of
// WindowOrWorkerGlobalScope, which is stated beside the global. A static of a class lib.dom declares as
// `declare var X: {…}` with no constructor interface (Response, AbortSignal, URL) is keyed on `typeof X`.
package web

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the Web platform catalogue package.
var Package = &c.Package{ID: 35, Name: "web", Standard: true, Paths: []string{s.Global},
	Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	for _, part := range [][]c.Entry{fetchEntries(), urlEntries(), codecEntries(), eventEntries(), timerEntries(), consoleEntries(),
		storageEntries(), cryptoEntries(), channelEntries()} {
		out = append(out, part...)
	}
	return out
}

func g(name string) c.Callee       { return c.Fn(s.Global, name) }
func m(recv, name string) c.Callee { return c.M(s.Global, recv, name) }
func ctor(recv string) c.Callee    { return m(recv, "constructor") }

// rules states each row for every receiver type that declares the member; each rule's source is its row's line.
func rules(rows []s.Row, recvs ...string) []c.Entry {
	var out []c.Entry
	for _, r := range rows {
		for _, recv := range recvs {
			out = append(out, r.Rule(m(recv, r.Name)))
		}
	}
	return out
}

// globals states each row as a global function and as the WindowOrWorkerGlobalScope member (window.fetch).
func globals(rows []s.Row) []c.Entry {
	var out []c.Entry
	for _, r := range rows {
		out = append(out, r.Rule(g(r.Name)), r.Rule(m("WindowOrWorkerGlobalScope", r.Name)))
	}
	return out
}

// fetchEntries: fetch reaches the network at the URL in argument 0; a Response's body readers resolve to values
// computed from the response (which comes from the network, not from an input). The readers are declared by Body
// (Request and Response extend it: r.json() names Body's json).
func fetchEntries() []c.Entry {
	// fetch(input, init): the request's method is init.method, GET when init or its method is not given (Fetch
	// standard, Request constructor step 25); its body is init.body (step 36: the init's body is the request's)
	fetch := []s.Row{s.R("fetch", func() *s.S {
		return s.AsyncMade(2).Label(model.LabelNetwork).Role(model.EffectURL, s.A0).MethodMember(s.A1, "method", model.MethodGet).
			MemberRole(model.EffectData, s.A1, "body")
	})}
	body := []s.Row{
		s.R("json", func() *s.S { return s.Async(0, s.Self).Label(model.LabelCodec) }),
		s.R("text", func() *s.S { return s.Async(0, s.Self) }),
		s.R("blob", func() *s.S { return s.Async(0, s.Self) }),
		s.R("arrayBuffer", func() *s.S { return s.Async(0, s.Self) }),
		s.R("bytes", func() *s.S { return s.Async(0, s.Self) }),
		s.R("formData", func() *s.S { return s.Async(0, s.Self) }),
	}
	// clone is Request's and Response's own (lib.dom's Body declares only the readers both inherit)
	clone := []s.Row{s.R("clone", func() *s.S { return s.Sig(0).Fresh().Derive(s.Self).Throws() })}
	headers := []s.Row{
		s.R("get", func() *s.S { return s.ReadElem(1) }),
		// set and append store the name and the value converted to strings (ByteString for Headers, USVString for
		// URLSearchParams; FormData keeps a Blob, converting any other value)
		s.R("set", func() *s.S { return s.Sig(2).Convert(s.Self.Elem(), s.A1).Convert(s.Self.Keys(), s.A0).Void().Throws() }),
		s.R("append", func() *s.S { return s.Sig(2).Convert(s.Self.Elem(), s.A1).Convert(s.Self.Keys(), s.A0).Void().Throws() }),
		s.R("has", func() *s.S { return s.Test(1) }),
		s.R("delete", func() *s.S { return s.Sig(1).Void().Clears(s.Self.Elem(), s.Self.Keys()) }),
		s.R("forEach", s.EachEntry),
		s.R("keys", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem(), s.Self.Keys()) }),
		s.R("values", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
		// entries are [name, value] pairs
		s.R("entries", func() *s.S { return s.Sig(0).Fresh().Into(s.R0.Elem().Elem(), s.Self.Elem(), s.Self.Keys()) }),
	}
	out := append(globals(fetch), rules(body, "Body")...)
	out = append(out, rules(clone, "Request", "Response")...)
	out = append(out, rules(headers, "Headers", "URLSearchParams", "FormData")...)
	out = append(out, c.Rule(m("Headers", "getSetCookie"), s.Elements(0, s.Self.Elem()).Entry()))
	return append(out,
		c.Rule(ctor("Request"), s.Sig(2).Void().DeriveInto(s.Self, s.A0, s.A1).Throws().Entry()),
		c.Rule(ctor("Response"), s.Sig(2).Void().DeriveInto(s.Self, s.A0, s.A1).Throws().Entry()),
		c.Rule(m("typeof Response", "json"), s.Sig(2).Fresh().Derive(s.A0, s.A1).Label(model.LabelCodec).Throws().Entry()),
		c.Rule(m("typeof Response", "error"), s.Sig(0).Fresh().Entry()),
		c.Rule(m("typeof Response", "redirect"), s.Sig(2).Fresh().Derive(s.A0).Throws().Entry()),
		c.Rule(ctor("Headers"), s.Sig(1).Void().DeriveInto(s.Self.Elem(), s.A0, s.A0.Elem()).DeriveInto(s.Self.Keys(), s.A0, s.A0.Keys()).Throws().Entry()),
		c.Rule(ctor("FormData"), s.Sig(1).Void().DeriveInto(s.Self.Elem(), s.A0).Entry()),
		c.Rule(ctor("Blob"), s.Sig(2).Void().DeriveInto(s.Self, s.A0.Elem()).Entry()),
		c.Rule(m("Blob", "text"), s.Async(0, s.Self).Entry()),
		c.Rule(m("Blob", "arrayBuffer"), s.Async(0, s.Self).Entry()),
		c.Rule(m("Blob", "slice"), s.Sig(3).Fresh().Derive(s.Self).Entry()),
	)
}
