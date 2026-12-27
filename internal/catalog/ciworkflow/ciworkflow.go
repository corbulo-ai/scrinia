// Package ciworkflow is the catalogue of CI workflow files (format yaml): the environment a workflow, its jobs and
// their steps run their commands with, when and how these run (§3.9), and what the runner and the actions most
// used give the steps (§3.20).
package ciworkflow

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the CI workflow catalogue package.
var Package = &c.Package{ID: 203, Name: "ciworkflow", Docs: []c.DocRule{{
	Format: "yaml",
	Match:  c.DocMatch{Under: []string{".github/workflows", ".gitea/workflows", ".forgejo/workflows"}},
	Interp: c.InterpActions,
	Entries: []c.DocEntry{
		env(nil),
		env([]string{"jobs", "*"}, job),
		env([]string{"jobs", "*", "steps", "[]"}, job, step),
		{At: []string{"on"}, Form: c.FormEvents, Role: model.KeyRunEvent,
			Filters: []string{"types", "branches", "branches-ignore", "tags", "tags-ignore", "paths", "paths-ignore", "workflows"}},
		run(model.KeyRunSchedule, "", []string{"on", "schedule", "[]", "cron"}),
		run(model.KeyRunOverlap, "", []string{"concurrency"}),
		run(model.KeyRunOverlap, "", []string{"jobs", "*", "concurrency"}, job),
		run(model.KeyRunTimeLimit, "360", []string{"jobs", "*", "timeout-minutes"}, job),
		run(model.KeyRunCommand, "", []string{"jobs", "*", "steps", "[]", "run"}, job, step),
		run(model.KeyRunDirectory, "", []string{"jobs", "*", "steps", "[]", "working-directory"}, job, step),
		run(model.KeyRunTimeLimit, "", []string{"jobs", "*", "steps", "[]", "timeout-minutes"}, job, step),
		{At: []string{"jobs", "*", "needs"}, Form: c.FormNames, Role: model.KeyRunAfter, Scopes: []c.DocScope{job}},
		condition([]string{"jobs", "*", "if"}, job),
		condition([]string{"jobs", "*", "steps", "[]", "if"}, job, step),
		rights([]string{"permissions"}),
		rights([]string{"jobs", "*", "permissions"}, job),
		run(model.KeyRunShell, "", []string{"defaults", "run", "shell"}),
		run(model.KeyRunShell, "", []string{"jobs", "*", "defaults", "run", "shell"}, job),
		run(model.KeyRunShell, "", []string{"jobs", "*", "steps", "[]", "shell"}, job, step),
		run(model.KeyRunDirectory, "", []string{"defaults", "run", "working-directory"}),
		run(model.KeyRunDirectory, "", []string{"jobs", "*", "defaults", "run", "working-directory"}, job),
		run(model.KeyRunKind, "", []string{"jobs", "*", "runs-on"}, job),
		scalar(model.KeyRunImage, []string{"jobs", "*", "container"}, job),
		run(model.KeyRunImage, "", []string{"jobs", "*", "container", "image"}, job),
		scalar(model.KeyRunApproval, []string{"jobs", "*", "environment"}, job),
		run(model.KeyRunApproval, "", []string{"jobs", "*", "environment", "name"}, job),
		run(model.KeyRunVaries, "", []string{"jobs", "*", "strategy", "matrix"}, job),
		run(model.KeyRunUses, "", []string{"jobs", "*", "uses"}, job),
		run(model.KeyRunInput, "", []string{"jobs", "*", "with"}, job),
		run(model.KeyRunInput, "", []string{"jobs", "*", "secrets"}, job),
		run(model.KeyRunUses, "", []string{"jobs", "*", "steps", "[]", "uses"}, job, step),
		run(model.KeyRunInput, "", []string{"jobs", "*", "steps", "[]", "with"}, job, step),
	},
	Source: "docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax (env, jobs.<job_id>.env, " +
		"jobs.<job_id>.steps[*].env; contexts env and secrets; on.schedule, concurrency, jobs.<job_id>.needs, " +
		"jobs.<job_id>.timeout-minutes: 360 by default, steps[*].run, uses, with, shell; on with its filters, " +
		"if, permissions, defaults.run, runs-on, container, environment, strategy.matrix, jobs.<job_id>.uses, with and secrets); Gitea and Forgejo Actions read the same syntax",
}, {
	Format: "yaml",
	Match:  c.DocMatch{Names: []string{"action.yml", "action.yaml"}},
	Interp: c.InterpActions,
	Entries: []c.DocEntry{
		{At: []string{"inputs"}, Form: c.FormNames, Role: model.KeyRunInput, ValueField: "default"},
		env([]string{"runs", "steps", "[]"}, part),
		run(model.KeyRunCommand, "", []string{"runs", "steps", "[]", "run"}, part),
		run(model.KeyRunDirectory, "", []string{"runs", "steps", "[]", "working-directory"}, part),
		run(model.KeyRunShell, "", []string{"runs", "steps", "[]", "shell"}, part),
		condition([]string{"runs", "steps", "[]", "if"}, part),
		run(model.KeyRunUses, "", []string{"runs", "steps", "[]", "uses"}, part),
		run(model.KeyRunInput, "", []string{"runs", "steps", "[]", "with"}, part),
		run(model.KeyRunUses, "", []string{"runs", "main"}, program),
		run(model.KeyRunUses, "", []string{"runs", "post"}, program),
		run(model.KeyRunCondition, "", []string{"runs", "post-if"}),
	},
	Source: "docs.github.com/en/actions/reference/workflows-and-actions/metadata-syntax (inputs.<input_id>.default, " +
		"runs.steps[*].run, shell, if, env, working-directory, uses, with; runs.main, post and post-if; runs.pre is not run for an action of the repository itself: actions/runner src/Runner.Worker/ActionRunner.cs)",
}}, Runner: runner, Actions: actions, Publishes: publishes}

var (
	job  = c.DocScope{Depth: 1, Kind: model.DataScopeJob}
	step = c.DocScope{Depth: 3, Kind: model.DataScopeJob, NameField: []string{"name"}}
	// part is a step of an action made of steps, program one of the programs of an action that is one.
	part    = c.DocScope{Depth: 2, Kind: model.DataScopeAction, NameField: []string{"name"}}
	program = c.DocScope{Depth: 1, Kind: model.DataScopeAction}
)

// run is a property of how a workflow, a job or a step is run.
func run(role model.KeyRole, unsaid string, at []string, scopes ...c.DocScope) c.DocEntry {
	return c.DocEntry{At: at, Form: c.FormValue, Role: role, Default: unsaid, Scopes: scopes}
}

// scalar is a property written as a text; a map there has members of its own.
func scalar(role model.KeyRole, at []string, scopes ...c.DocScope) c.DocEntry {
	e := run(role, "", at, scopes...)
	e.ScalarOnly = true
	return e
}

// condition is what has to hold for a job or a step to run.
func condition(at []string, scopes ...c.DocScope) c.DocEntry {
	e := run(model.KeyRunCondition, "", at, scopes...)
	e.Expression = true
	return e
}

// rights are those of the run's own token.
func rights(at []string, scopes ...c.DocScope) c.DocEntry {
	e := run(model.KeyRunRight, "", at, scopes...)
	e.None = true
	return e
}

// env is the env map at a member path.
func env(at []string, scopes ...c.DocScope) c.DocEntry {
	return c.DocEntry{At: append(at, "env"), Form: c.FormMember, Role: model.KeySets, Cell: model.CellEnv, Scopes: scopes}
}
