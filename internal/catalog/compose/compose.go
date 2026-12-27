// Package compose is the catalogue of Docker Compose files (format yaml): what a service's environment, env_file and
// build arguments say of the variables its container starts with, and how the service is run (§3.9).
package compose

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the compose catalogue package.
var Package = &c.Package{ID: 201, Name: "compose", Docs: []c.DocRule{{
	Format:  "yaml",
	Match:   c.DocMatch{Prefixes: []string{"docker-compose", "compose"}, Exts: []string{".yml", ".yaml"}},
	Interp:  c.InterpShell,
	Entries: entries(),
	Source: "docs.docker.com/reference/compose-file/services (environment: a map or a list; a key with no value is " +
		"resolved from the environment compose runs in; env_file: a path, a list of paths or of items with path; " +
		"build.args; restart: no by default; stop_grace_period: 10s by default; depends_on: a list of services or a map " +
		"with condition; profiles; container_name; extends; include), /compose-file/deploy (replicas) and /compose-file/interpolation ($VAR, ${VAR}, $$)",
}}}

func entries() []c.DocEntry {
	service := []c.DocScope{{Depth: 1, Kind: model.DataScopeService}}
	at := func(segs ...string) []string { return append([]string{"services", "*"}, segs...) }
	both := func(at []string, cell model.CellKind) []c.DocEntry {
		return []c.DocEntry{
			{At: at, Form: c.FormMember, Role: model.KeySets, Bare: model.KeyPasses, Cell: cell, Scopes: service},
			{At: at, Form: c.FormElement, Role: model.KeySets, Bare: model.KeyPasses, Cell: cell, Scopes: service},
		}
	}
	return append(append(both(at("environment"), model.CellEnv), both(at("build", "args"), model.CellBuildArg)...),
		c.DocEntry{At: at("env_file"), Form: c.FormScalar, Role: model.KeyImportsAll, Cell: model.CellFile, Scopes: service},
		c.DocEntry{At: at("env_file", "[]", "path"), Form: c.FormScalar, Role: model.KeyImportsAll, Cell: model.CellFile, Scopes: service},
		run(model.KeyRunImage, "", at("image")),
		run(model.KeyRunBuild, "", at("build", "context")),
		c.DocEntry{At: at("build"), Form: c.FormValue, Role: model.KeyRunBuild, ScalarOnly: true, Scopes: service}, // the short form
		run(model.KeyRunBuildFile, "", at("build", "dockerfile")),
		run(model.KeyRunBuildStage, "", at("build", "target")),
		run(model.KeyRunDirectory, "", at("working_dir")),
		run(model.KeyRunUser, "", at("user")),
		run(model.KeyRunEntrypoint, "", at("entrypoint")),
		run(model.KeyRunCommand, "", at("command")),
		run(model.KeyRunCopies, "1", at("deploy", "replicas")),
		run(model.KeyRunCopies, "", at("scale")),
		run(model.KeyRunRestart, "", at("deploy", "restart_policy", "condition")),
		run(model.KeyRunRestart, "no", at("restart")),
		run(model.KeyRunStopTime, "10s", at("stop_grace_period")),
		run(model.KeyRunStopSignal, "", at("stop_signal")),
		run(model.KeyRunReady, "", at("healthcheck")),
		run(model.KeyRunPort, "", at("ports")),
		run(model.KeyRunMemory, "", at("mem_limit")),
		run(model.KeyRunMount, "", at("volumes")),
		run(model.KeyRunMount, "", at("tmpfs")),
		run(model.KeyRunMemory, "", at("deploy", "resources", "limits", "memory")),
		run(model.KeyRunProfile, "", at("profiles")),
		run(model.KeyRunName, "", at("container_name")),
		run(model.KeyRunFrom, "", at("extends")),
		c.DocEntry{At: []string{"include"}, Form: c.FormValue, Role: model.KeyRunFrom},
		c.DocEntry{At: at("depends_on"), Form: c.FormNames, Role: model.KeyRunAfter, ValueField: "condition", Scopes: service})
}

// run is the entry form of a property of how a service is run, with the value compose documents for one not stated.
func run(role model.KeyRole, unsaid string, at []string) c.DocEntry {
	return c.DocEntry{At: at, Form: c.FormValue, Role: role, Default: unsaid, Scopes: []c.DocScope{{Depth: 1, Kind: model.DataScopeService}}}
}
