// Package pubsub is the catalogue of cloud.google.com/go/pubsub's receiving: a function handed to a subscription's
// Receive, which the client calls later, per message the subscription delivers (a registered function is
// called).
//
// Read at v1.33.0 (subscription.go:1232 Receive: "calls f with the outstanding messages from the subscription",
// concurrently, until ctx is done; it blocks until then). A publication names a topic (Client.Topic's id) and a
// subscription another id, bound to a topic outside the program: no name joins a Publish to a Receive, so neither
// states one.
package pubsub

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "cloud.google.com/go/pubsub"

// Package is the Google Cloud Pub/Sub catalogue package.
var Package = &c.Package{ID: 69, Name: "pubsub", Entries: entries()}

func entries() []c.Entry {
	a1 := c.Arg(1)
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = pkg, c.Versions{Min: "v1.33.0", Max: "v1.33.0"}
		return e
	}
	// Receive calls f per message, on goroutines of its own (NumGoroutines, MaxOutstandingMessages), with a context
	// it derives from ctx and the message: its Data is what was published
	return []c.Entry{
		at(c.Rule(c.M(pkg, "Subscription", "Receive"), c.Entry{Labels: []model.LabelKind{model.LabelBlocking},
			Summary: &c.Summary{Params: 2, NResults: 1, Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), {Kind: c.PassExternal, Source: model.InputMessage, Body: "Data"}}}}},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a1, Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}})),
	}
}
