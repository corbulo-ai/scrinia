// Package temporalio is the catalogue of Temporal's Python SDK (py:temporalio.activity, py:temporalio.workflow;
// lang/python names a Python module m as py:m): a function declared an activity and a workflow class's run method,
// which a worker runs later, per task the service hands it; and a workflow scheduling an activity or a child
// workflow, by the function or by its name.
//
// Keys: @activity.defn applied to a def (no arguments) is a call of (py:temporalio.activity, defn) with the function
// as argument 0: its callback and its registration, under the function's own name (the SDK's default, as Go's
// RegisterActivity); @activity.defn(name="x") returns the decorator, which the call applying it hands the function: a
// decorator factory's registration (catalog.Wiring.Target), under the name its name keyword gives (else its own).
// @workflow.run on a method likewise. workflow.execute_activity(f_or_name, ...) and its kin schedule the activity:
// argument 0 is the function value (invoked by value) or the registered name (a string: invoked by that name).
package temporalio

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"temporalio"}

const (
	activityPkg = "py:temporalio.activity"
	workflowPkg = "py:temporalio.workflow"
	source      = "temporalio 1.7 temporalio/activity.py defn(fn=None, *, name=None, no_thread_cancel_exception=False): " +
		"_Definition named fn.__name__ unless name is given, returns fn or, without fn, the decorator; " +
		"temporalio/workflow.py run(fn) marks the workflow's run method; execute_activity(activity, arg, ...) and " +
		"start_activity take a callable (its definition's name) or the activity's name as a string; " +
		"execute_child_workflow(workflow, ...) likewise; temporalio/worker/_activity.py runs an activity per task"
)

// Package is the Temporal Python SDK catalogue package; its workflow and activity names are Temporal's, which every
// Temporal SDK speaks.
var Package = &c.Package{ID: 314, Name: "temporalio", Entries: entries(), Protocol: "temporal"}

func entries() []c.Entry {
	a0 := c.Arg(0)
	fn, factory := c.Arity(a0, c.FormFunction), c.Arity(a0, c.FormAbsent)
	// defined is a decorator declaring the function at argument 0 a definition the worker runs later, per task,
	// under its own name; without the function it returns the decorator, which registers what it is applied to
	defined := func(named bool) c.Entry {
		params := uint8(1)
		if named {
			params = 2 // defn(fn=None, *, name=None, ...)
		}
		e := c.Entry{Source: source,
			Summary: &c.Summary{Params: params, Variadic: true, NResults: 1,
				Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated, If: fn}}},
			Wiring: []c.Wiring{
				{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: fn},
				{Kind: c.WireRegister, Target: true, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: factory},
			}}
		if named {
			e.Roles = []c.OperandRole{{Role: model.EffectHandlerName, At: a0}, {Role: model.EffectTopic, At: c.Named(1, "name")}}
			e.RolesComplete = true
		}
		return e
	}
	// scheduled is a call scheduling the activity or child workflow at argument 0: a function value runs later (in
	// a worker), a string is the name it is invoked by; the arguments from 1 on are its data
	scheduled := c.Entry{Source: source, Labels: []model.LabelKind{model.LabelPublish},
		Roles: []c.OperandRole{{Role: model.EffectTopic, At: a0}, {Role: model.EffectData, At: c.Arg(1)}}, RolesComplete: true,
		Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: a0, When: c.WhenLater, Params: []c.Passed{c.Pass(c.Arg(1))}}}}}
	out := []c.Entry{
		c.Rule(c.Fn(activityPkg, "defn"), defined(true)),
		c.Rule(c.Fn(workflowPkg, "run"), defined(false)),
	}
	for _, name := range []string{"execute_activity", "start_activity", "execute_local_activity", "start_local_activity",
		"execute_child_workflow", "start_child_workflow"} {
		out = append(out, c.Rule(c.Fn(workflowPkg, name), scheduled))
	}
	return out
}
