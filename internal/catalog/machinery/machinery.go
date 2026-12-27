// Package machinery is the catalogue of github.com/RichardKnop/machinery/v1's tasks: a function registered on the
// server under a name, which a worker calls later, per task signature naming it; and the sending of a signature, which
// invokes the task by that name (invocation by name).
//
// Read at v1.10.8 (v1/server.go, v1/worker.go, v1/tasks/signature.go): RegisterTask stores the function in the
// server's registered tasks under the name (server.go:156-164); a worker looks a received signature's Name up there,
// exactly (worker.go Process: server.GetRegisteredTask(signature.Name)), and calls the function through reflection with
// the signature's arguments (tasks/task.go Call); SendTask publishes the signature to the broker (server.go:181-219).
package machinery

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"machinery", "richardknop"}

const (
	module = "github.com/RichardKnop/machinery"
	pkg    = module + "/v1"
)

// Package is the machinery catalogue package.
var Package = &c.Package{ID: 68, Name: "machinery", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = module, c.Versions{Min: "v1.10.8", Max: "v1.10.8"}
		return e
	}
	// a sent signature: the task named by its Name runs later in a worker, with its arguments
	send := func(name string, sig c.Endpoint, params uint8) c.Entry {
		return at(c.Rule(c.M(pkg, "Server", name), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: sig.At("Name")}, {Role: model.EffectData, At: sig.At("Args")}}, RolesComplete: true,
			Summary: &c.Summary{Params: params, NResults: 2, Results: []c.Result{{Slot: 0, Fresh: true}}}}))
	}
	return []c.Entry{
		send("SendTask", a0, 1), send("SendTaskWithContext", a1, 2),
		at(c.Rule(c.M(pkg, "Server", "RegisterTask"), c.Entry{
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: a0}}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, NResults: 1, Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated}}},
			Wiring:  []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1, Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}})),
	}
}
