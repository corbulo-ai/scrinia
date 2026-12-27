package web

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// storageEntries: localStorage and sessionStorage are Storage objects; their items persist beyond the page (a
// store effect): a value read comes back from what an earlier setItem wrote under the key, as the string setItem
// converted it to (WebIDL DOMString: String(value), never the stored object).
func storageEntries() []c.Entry {
	read, write := c.Read(model.LabelStore), c.Write(model.LabelStore)
	rows := []s.Row{
		s.R("getItem", func() *s.S { return s.ReadElem(1).Label(model.LabelStore).Access(read) }),
		s.R("setItem", func() *s.S {
			return s.Sig(2).Convert(s.Self.Elem(), s.A1).Convert(s.Self.Keys(), s.A0).Void().Label(model.LabelStore).Access(write).Throws() // a full quota throws
		}),
		s.R("removeItem", func() *s.S {
			return s.Sig(1).Void().Clears(s.Self.Elem(), s.Self.Keys()).Label(model.LabelStore).Access(write)
		}),
		s.R("clear", func() *s.S {
			return s.Sig(0).Void().Clears(s.Self.Elem(), s.Self.Keys()).Label(model.LabelStore).Access(write)
		}),
		s.R("key", func() *s.S { return s.Sig(1).Copy(s.Self.Keys()).Maybe().Label(model.LabelStore).Access(read) }),
	}
	return rules(rows, "Storage")
}

// cryptoEntries: Web Crypto. randomUUID and getRandomValues read randomness (getRandomValues fills and returns its
// argument); SubtleCrypto's operations resolve to values computed from their inputs.
func cryptoEntries() []c.Entry {
	out := []c.Entry{
		c.Rule(m("Crypto", "randomUUID"), s.Sig(0).External(s.R0, model.InputRandom).Label(model.LabelRandomRead).Entry()),
		c.Rule(m("Crypto", "getRandomValues"), s.Sig(1).Alias(s.A0).Clears(s.A0.Elem()).Label(model.LabelRandomRead).Throws().Entry()),
	}
	ops := map[string]uint8{"digest": 2, "encrypt": 3, "decrypt": 3, "sign": 3, "verify": 4, "importKey": 5, "exportKey": 2,
		"deriveKey": 5, "deriveBits": 3, "wrapKey": 4, "unwrapKey": 7}
	for _, name := range []string{"digest", "encrypt", "decrypt", "sign", "verify", "importKey", "exportKey", "deriveKey",
		"deriveBits", "wrapKey", "unwrapKey"} {
		n := ops[name]
		from := []c.Endpoint{}
		for i := uint8(0); i < n; i++ {
			from = append(from, c.Arg(i))
		}
		out = append(out, c.Rule(m("SubtleCrypto", name), s.Async(n, from...).Entry()))
	}
	return append(out, c.Rule(m("SubtleCrypto", "generateKey"), s.AsyncMade(3).Label(model.LabelRandomRead).Entry()))
}

// channelEntries: workers run another module on another thread (Spawn); postMessage and send publish a structured
// clone of the message (W10); sockets and event streams reach the network at the URL in argument 0.
func channelEntries() []c.Entry {
	post := []s.Row{s.R("postMessage", func() *s.S { return s.Publish(2) })}
	out := rules(post, "Worker", "MessagePort", "Window", "BroadcastChannel", "DedicatedWorkerGlobalScope", "ServiceWorker")
	out = append(out, post[0].Rule(g("postMessage")))
	return append(out,
		c.Rule(ctor("Worker"), s.Sig(2).Void().Label(model.LabelSpawn).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(ctor("SharedWorker"), s.Sig(2).Void().Label(model.LabelSpawn).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(m("Worker", "terminate"), s.Cancel(0).Entry()),
		c.Rule(ctor("MessageChannel"), s.Sig(0).Void().Entry()),
		c.Rule(ctor("BroadcastChannel"), s.Sig(1).Void().Entry()),
		c.Rule(ctor("WebSocket"), s.Sig(2).Void().Label(model.LabelNetwork).Role(model.EffectURL, s.A0).Throws().Entry()),
		c.Rule(m("WebSocket", "send"), s.Sig(1).Void().Label(model.LabelNetwork, model.LabelPublish).Throws().Entry()),
		c.Rule(m("WebSocket", "close"), s.Sig(2).Void().Label(model.LabelNetwork).Entry()),
		c.Rule(ctor("EventSource"), s.Sig(2).Void().Label(model.LabelNetwork).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(m("EventSource", "close"), s.Sig(0).Void().Label(model.LabelNetwork).Entry()),
		c.Rule(m("XMLHttpRequest", "open"), s.Sig(5).Void().Role(model.EffectURL, s.A1).Throws().Entry()),
		c.Rule(m("XMLHttpRequest", "send"), s.Sig(1).Void().Label(model.LabelNetwork).Throws().Entry()),
		c.Rule(m("Navigator", "sendBeacon"), s.Test(2).Label(model.LabelNetwork).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(m("Location", "assign"), s.Sig(1).Void().Label(model.LabelNetwork).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(m("Location", "replace"), s.Sig(1).Void().Label(model.LabelNetwork).Role(model.EffectURL, s.A0).Entry()),
		c.Rule(m("Location", "reload"), s.Sig(0).Void().Label(model.LabelNetwork).Entry()),
		c.Rule(m("History", "pushState"), s.Sig(3).Void().Throws().Entry()),
		c.Rule(m("History", "replaceState"), s.Sig(3).Void().Throws().Entry()),
	)
}
