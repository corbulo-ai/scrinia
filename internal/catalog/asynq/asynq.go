// Package asynq is the catalogue of github.com/hibiken/asynq's task handlers: a function registered on a ServeMux for a
// task type pattern, which the server calls later, per task of a matching type (a registered function is
// called); and a task enqueued by a client, which invokes the handlers whose pattern matches its type (invocation by name).
//
// Read at v0.24.1 (servemux.go, server.go, client.go, asynq.go). The mux matches a task's type by exact name, else by
// the longest registered prefix of it (servemux.go:77-95 match): a pattern is a prefix of the types it handles
// (EffectTopicPrefix; every pattern a prefix of the type is a candidate, the longest of one mux the one called). NewTask
// stores its type in the task's typename field (asynq.go:34-40); Client.Enqueue sends the task to the queue, whose
// server hands it to its mux by that type (client.go:299-382, processor.go).
package asynq

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"asynq", "hibiken"}

const pkg = "github.com/hibiken/asynq"

// Package is the asynq catalogue package.
var Package = &c.Package{ID: 67, Name: "asynq", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = pkg, c.Versions{Min: "v0.24.1", Max: "v0.24.1"}
		return e
	}
	typename := c.Res(0).At("typename")
	// servemux.go:135-140 HandleFunc registers the function (as a HandlerFunc) for the pattern; the server
	// (processor.go) calls the mux's ProcessTask per task, which calls the handler matched (servemux.go:49-58) with
	// a context it makes and the task, whose payload is a message from outside the program; tasks are processed
	// concurrently (Config.Concurrency workers)
	return []c.Entry{
		at(c.Rule(c.M(pkg, "ServeMux", "HandleFunc"), c.Entry{
			Roles: []c.OperandRole{{Role: model.EffectTopicPrefix, At: a0}}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), {Kind: c.PassExternal, Source: model.InputMessage}}}}},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1, Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}})),
		// asynq.go:34-40 NewTask makes a task of the type and payload given
		at(c.Rule(c.Fn(pkg, "NewTask"), c.Entry{
			Summary: &c.Summary{Params: 3, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Flows: []c.Flow{{From: a0, To: typename, How: c.HowCopy}, {From: a1, To: c.Res(0).At("payload"), How: c.HowCopy}}}})),
		// client.go Enqueue publishes the task under its type; the result is the task's info, or an error
		at(c.Rule(c.M(pkg, "Client", "Enqueue"), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: a0.At("typename")}, {Role: model.EffectData, At: a0.At("payload")}}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 2, Results: []c.Result{{Slot: 0, Fresh: true}}}})),
	}
}
