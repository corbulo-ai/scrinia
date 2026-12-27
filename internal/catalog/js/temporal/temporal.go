// Package temporal is the catalogue of Temporal's TypeScript SDK (npm:@temporalio/worker, npm:@temporalio/workflow,
// npm:@temporalio/client): a worker registers activities and workflows, which it runs later, per task the service
// hands it; a workflow calls an activity through a proxy, by the member's name; a client starts a workflow, by the
// function or by its name (a registered function is called; a call by name invokes what is registered under
// it).
//
// Keys and behaviour, read at 1.11.0:
//   - Worker.create(options) (worker/lib/worker.d.ts `static create(options: WorkerOptions): Promise<Worker>`, so
//     (npm:@temporalio/worker, "typeof Worker", create)): options.activities is an object whose function members are
//     the activities, each under its key (worker/lib/worker.ts: `Object.entries(activities)` into the activity
//     registry) — a module namespace `import * as activities` registers every function the module exports, under its
//     export name; options.workflowsPath is the path of the module the worker bundles, whose exported functions are
//     the workflows, each under its export name (worker/lib/workflow/bundler.ts; workflow/lib/worker-interface.ts
//     looks the workflow type up among the module's exports).
//   - proxyActivities(options) (workflow/lib/workflow.d.ts `proxyActivities<A>(options: ActivityOptions):
//     ActivityInterfaceFor<A>`) returns a Proxy whose every member is a function scheduling the activity of the
//     member's name (workflow.ts: `new Proxy({}, { get(_, activityType) { … scheduleActivity(activityType, args,
//     options) } })`): a call of any member of ActivityInterfaceFor publishes to the activity registered under that
//     name, with its arguments as the data.
//   - client.workflow.start(workflowTypeOrFunc, options) and execute (client/lib/workflow-client.d.ts): a function
//     value is started under its own name (`typeof workflowTypeOrFunc === 'string' ? … : workflowTypeOrFunc.name`)
//     and runs later, in a worker; a string is the registered name.
package temporal

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"temporal"}

const (
	workerPkg   = "npm:@temporalio/worker"
	workflowPkg = "npm:@temporalio/workflow"
	clientPkg   = "npm:@temporalio/client"
)

// Package is the Temporal TypeScript SDK catalogue package; its workflow and activity names are Temporal's, which
// every Temporal SDK speaks.
var Package = &c.Package{ID: 77, Name: "temporal-typescript", Entries: entries(), Protocol: "temporal"}

func entries() []c.Entry {
	activities, workflows := s.A0.At("activities"), s.A0.At("workflowsPath")
	register := func(h c.Endpoint) c.Wiring {
		return c.Wiring{Kind: c.WireRegister, Handler: s.P(h), Entry: model.EntryConsumer, Runs: model.RunsConcurrent}
	}
	// start and execute schedule the workflow at argument 0: a function value runs later (in a worker), a string is
	// the name it is invoked by; the options are the data
	started := func() *s.S {
		return s.AsyncMade(2).Label(model.LabelPublish).Role(model.EffectTopic, s.A0).Role(model.EffectData, s.A1).
			Calls(c.Callback{Function: s.A0, When: c.WhenLater})
	}
	return []c.Entry{
		s.R("create", func() *s.S {
			return s.AsyncMade(1).Wire(register(activities)).Wire(register(workflows)).
				Role(model.EffectHandlerName, activities).Role(model.EffectHandlerName, workflows)
		}).Rule(c.M(workerPkg, "typeof Worker", "create")),
		// every member of a proxy schedules the activity of the member's name, its arguments the data
		s.R("proxy member", func() *s.S {
			return s.AsyncMade(1).Variadic().Label(model.LabelPublish).CalledMember(model.EffectTopic).Role(model.EffectData, s.A0).Complete(true)
		}).Rule(c.M(workflowPkg, "ActivityInterfaceFor", "")),
		s.R("start", started).Rule(c.M(clientPkg, "WorkflowClient", "start")),
		s.R("execute", started).Rule(c.M(clientPkg, "WorkflowClient", "execute")),
	}
}
