// Package sdk is the catalogue of go.temporal.io/sdk: workflows and activities registered on a worker are entries
// the Temporal service invokes.
package sdk

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	workerPkg   = "go.temporal.io/sdk/worker"
	workflowPkg = "go.temporal.io/sdk/workflow"
	internalPkg = "go.temporal.io/sdk/internal" // the declaring package of workflow.Future, ChildWorkflowFuture, Settable
	// settled is the value a future settles to: futureImpl.value, which no exported field names (an interface value
	// holds the future)
	settled = internalPkg + ".Future#value"
)

// Package is the Temporal SDK catalogue package; its workflow and activity names are Temporal's, which every Temporal
// SDK speaks.
var Package = &c.Package{ID: 21, Name: "sdk", Entries: entries(), Protocol: "temporal", Cells: []c.Cell{
	{Name: settled, Source: "go.temporal.io/sdk@v1.39.0 internal/internal_workflow.go:54-60 futureImpl{value interface{}; err error; ready bool; …}; 418 Set stores value; 354 Get decodes it into valuePtr"},
}}

func entries() []c.Entry {
	a0 := c.Arg(0)
	var out []c.Entry
	for _, recv := range []string{"Worker", "Registry", "WorkflowRegistry", "ActivityRegistry"} {
		for _, m := range []string{"RegisterWorkflow", "RegisterWorkflowWithOptions", "RegisterActivity", "RegisterActivityWithOptions"} {
			w := c.Wiring{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryConsumer}
			if strings.HasPrefix(m, "RegisterActivity") {
				// a struct given whole registers each exported method of its method set as an activity
				// (go.temporal.io/sdk@v1.39.0 internal/internal_worker.go:735-763: registerActivityStructWithOptions
				// skips methods whose PkgPath is set); a function given is the one activity, as before
				w.Methods = &c.MethodFilter{Form: c.MethodsExported}
			}
			// the worker calls a registered function later, per task the service hands it (internal_worker.go
			// registerWorkflowFunction / registerActivityFunction keep it; the task pollers invoke it): stated as a
			// callback too, so a call reaching the method through a repository interface (a dispatch candidate, where
			// no wiring is read) registers it as well
			params := uint8(1)
			if strings.HasSuffix(m, "WithOptions") {
				params = 2
			}
			out = append(out, c.Rule(c.M(workerPkg, recv, m), c.Entry{Wiring: []c.Wiring{w}, Roles: names(m), RolesComplete: true,
				Summary: &c.Summary{Params: params, Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated}}}}))
		}
	}
	return append(out, executions()...)
}

// names are the roles of a registration's name (the by-name rule: a schedule naming a workflow or activity
// by a string reaches what is registered under it): the name a WithOptions registration's options give
// (RegisterOptions.Name, go.temporal.io/sdk@v1.39.0 internal/internal_worker.go:614-617 and 717-720: a non-empty
// Name replaces the default), else the registered function's own name (getFunctionName, internal_worker.go:1913-1925:
// the function's name after its last dot, a method value's "-fm" suffix trimmed; a struct's methods each under its
// method name, 750-753).
func names(register string) []c.OperandRole {
	out := []c.OperandRole{{Role: model.EffectHandlerName, At: c.Arg(0)}}
	if strings.HasSuffix(register, "WithOptions") {
		out = append(out, c.OperandRole{Role: model.EffectTopic, At: c.Arg(1).At("Name")})
	}
	return out
}

// executions are the calls a workflow schedules work with, and the futures that work settles (data across
// processes). Each publishes its schedule to the Temporal service: argument 1 is the function value or the name
// (a string: the registered name it reaches, internal_workflow.go getValidatedActivityFunction/getWorkflowFunctionName),
// arguments 2 on its data. go.temporal.io/sdk@v1.39.0 internal/workflow.go: ExecuteActivity(ctx, activity, args...),
// ExecuteLocalActivity(ctx, activity, args...) and ExecuteChildWorkflow(ctx, childWorkflow, args...) return a Future
// at once; the function value runs Later, in a worker process, given a context the SDK makes (its parameter 0) and
// the call's arguments from index 2 on (the encoded payloads decode into its parameters: the values themselves, as far
// as data goes). The rows pass each of those arguments to parameter 1, the SDK's one-input form; a function of more
// inputs receives them all as candidates of parameter 1 and its later parameters are passed nothing the rule states.
// Its result 0 settles the Future: the declared cell of the Future's object (settled) holds it. Future.Get(ctx,
// valuePtr) copies that cell below valuePtr. NewFuture's two results are one object (futureImpl: internal/workflow.go:
// 812-816 returns impl, impl), so Set(value, err) on the Settable writes the cell Get on the Future reads.
func executions() []c.Entry {
	a1, a2, r0 := c.Arg(1), c.Arg(2), c.Res(0)
	settles := c.CellOf(r0, settled)
	var out []c.Entry
	for _, fn := range []string{"ExecuteActivity", "ExecuteLocalActivity", "ExecuteChildWorkflow"} {
		out = append(out, c.Rule(c.Fn(workflowPkg, fn), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: a1}, {Role: model.EffectData, At: a2}}, RolesComplete: true, RolesVariadic: true,
			Summary: &c.Summary{Params: 3, Variadic: true, NResults: 1,
				Results: []c.Result{{Slot: 0, Fresh: true}},
				Callbacks: []c.Callback{{Function: a1, When: c.WhenLater, Params: []c.Passed{c.Made(), c.Pass(a2)},
					Results: []c.Returned{{To: &settles, How: c.HowCopy}, {How: c.HowCopy}}}}}}))
	}
	value := c.CellOf(c.Recv(), settled)
	into := c.Arg(1)
	into.Below = true
	for _, recv := range []string{"Future", "ChildWorkflowFuture"} {
		out = append(out, c.Rule(c.M(internalPkg, recv, "Get"), c.Entry{Contract: true, Summary: &c.Summary{Params: 2, NResults: 1,
			Flows: []c.Flow{{From: value, To: into, How: c.HowCopy}}}}))
	}
	// Set panics on a future already set (internal/internal_workflow.go:418-421); NewFuture where the workflow may only
	// be read, as in a query (assertNotInReadOnlyState, 740-747)
	out = append(out,
		c.Rule(c.M(internalPkg, "Settable", "Set"), c.Entry{Contract: true, Summary: &c.Summary{Params: 2, Panics: true,
			Flows: []c.Flow{{From: c.Arg(0), To: value, How: c.HowCopy}}}}),
		c.Rule(c.Fn(workflowPkg, "NewFuture"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 2, Panics: true,
			Results: []c.Result{{Slot: 0, Fresh: true}, {Slot: 1, Alias: &r0}}}}))
	return out
}
