// Package goredis is the catalogue of github.com/redis/go-redis/v9's publish and subscribe: a message published to a
// channel is received by the subscriptions of that channel, or of a pattern matching it, in another process (the
// payload hop, memgraph's payload family, matched by the network run's publication step).
package goredis

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/redis/go-redis/v9"

// Package is the go-redis catalogue package.
var Package = &c.Package{ID: 58, Name: "goredis", Entries: entries()}

func entries() []c.Entry {
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = pkg, c.Versions{Min: "v9.17.3", Max: "v9.17.3"}
		return e
	}
	arg := func(r model.EffectRole, i uint8) c.OperandRole { return c.OperandRole{Role: r, At: c.Arg(i)} }
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	out := []c.Entry{
		// pubsub_commands.go:16-20 Publish sends the message to the channel; the result counts the subscribers
		// that received it (an *IntCmd made at the call). The client methods are cmdable's (commands.go:264, the
		// client embeds it); Cmdable is the interface every client implements.
		at(c.Rule(c.M(pkg, "cmdable", "Publish"), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{arg(model.EffectTopic, 1), arg(model.EffectData, 2)}, RolesComplete: true,
			Summary: &c.Summary{Params: 3, NResults: 1, Results: fresh}})),
		at(c.OfInterface(c.Rule(c.M(pkg, "Cmdable", "Publish"), c.Entry{Contract: true, Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{arg(model.EffectTopic, 1), arg(model.EffectData, 2)}, RolesComplete: true,
			Summary: &c.Summary{Params: 3, NResults: 1, Results: fresh}}))),
		// redis.go:1263-1279 Subscribe and PSubscribe make the client's PubSub and subscribe it to the channels
		// (PSubscribe: to the patterns, which match channels as globs); the PubSub is returned.
		at(c.Rule(c.M(pkg, "Client", "Subscribe"), c.Entry{Roles: []c.OperandRole{arg(model.EffectTopic, 1)}, RolesComplete: true,
			RolesVariadic: true, Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: fresh}})),
		at(c.Rule(c.M(pkg, "Client", "PSubscribe"), c.Entry{Roles: []c.OperandRole{arg(model.EffectPattern, 1)}, RolesComplete: true,
			RolesVariadic: true, Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: fresh}})),
		// pubsub.go:507-530 ReceiveMessage waits for the subscription's next message (pubsub.go:383-388 Message:
		// its Payload is what was published); the message comes from the server, of the subscription the receiver is.
		// It returns the message with a nil error, (520) and nil with every other one (511, 523).
		// Channel's delivery (pubsub.go:544, a channel the PubSub fills) is not stated: no row states a library-made
		// channel's elements.
		at(c.Rule(c.M(pkg, "PubSub", "ReceiveMessage"), c.Entry{Labels: []model.LabelKind{model.LabelBlocking},
			Summary: &c.Summary{Params: 1, NResults: 2, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilMaybe}},
				Facts:     []c.Fact{c.NotNil(0, c.NoError(1))},
				Flows:     []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}},
				Externals: []c.External{{To: c.Res(0), Source: model.InputMessage, Body: "Payload"}}}})),
	}
	return out
}
