// Package nats is the catalogue of github.com/nats-io/nats.go's publish and subscribe: a message published to a
// subject is handed to the handlers subscribed to that subject, in another process (the payload hop, memgraph's
// payload family, matched by the network run's publication step).
package nats

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/nats-io/nats.go"

// Package is the nats catalogue package.
var Package = &c.Package{ID: 59, Name: "nats", Entries: entries()}

func entries() []c.Entry {
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = pkg, c.Versions{Min: "v1.37.0", Max: "v1.37.0"}
		return e
	}
	arg := func(r model.EffectRole, i uint8) c.OperandRole { return c.OperandRole{Role: r, At: c.Arg(i)} }
	// a handler (MsgHandler, nats.go:837) is called later, per message, with the message (nats.go:683-692 Msg: its
	// Data is what was published)
	handled := func(fn c.Endpoint) []c.Callback {
		return []c.Callback{{Function: fn, When: c.WhenRepeated,
			Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputMessage, Body: "Data"}}}}
	}
	sub := []c.Result{{Slot: 0, Fresh: true}}
	return []c.Entry{
		// nats.go:3691-3693 Publish sends data on the subject
		at(c.Rule(c.M(pkg, "Conn", "Publish"), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{arg(model.EffectTopic, 0), arg(model.EffectData, 1)}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, NResults: 1}})),
		// nats.go:4219-4221 Subscribe and 4254-4256 QueueSubscribe register the handler for the subject (a queue
		// group shares the messages among its members); the subscription is returned
		at(c.Rule(c.M(pkg, "Conn", "Subscribe"), c.Entry{Labels: []model.LabelKind{model.LabelSchedule},
			Roles: []c.OperandRole{arg(model.EffectTopic, 0)}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, NResults: 2, Results: sub, Callbacks: handled(c.Arg(1))}})),
		at(c.Rule(c.M(pkg, "Conn", "QueueSubscribe"), c.Entry{Labels: []model.LabelKind{model.LabelSchedule},
			Roles: []c.OperandRole{arg(model.EffectTopic, 0)}, RolesComplete: true,
			Summary: &c.Summary{Params: 3, NResults: 2, Results: sub, Callbacks: handled(c.Arg(2))}})),
	}
}
