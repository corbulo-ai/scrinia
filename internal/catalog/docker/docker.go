// Package docker is the catalogue of container build files (format dockerfile): the environment a built image's
// processes start with and the arguments of its build, per stage, how its image is run (§3.9), and which
// files its steps make and bring (§3.11).
package docker

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the docker catalogue package.
var Package = &c.Package{ID: 204, Name: "docker", Docs: []c.DocRule{{
	Format: "dockerfile",
	Match: c.DocMatch{Names: []string{"Dockerfile", "dockerfile", "Containerfile"}, Prefixes: []string{"Dockerfile.", "Dockerfile-", "Containerfile.", "Containerfile-"},
		Suffixes: []string{".Dockerfile", ".dockerfile", ".Containerfile", ".containerfile"}},
	Interp: c.InterpDocker,
	Entries: []c.DocEntry{
		args("ARG", "[]"),
		{At: []string{"stages", "*", "ENV", "[]"}, Form: c.FormMember, Role: model.KeySets, Cell: model.CellEnv, Scopes: stage},
		args("stages", "*", "ARG", "[]"),
		run(model.KeyRunImage, "FROM"),
		run(model.KeyRunEntrypoint, "ENTRYPOINT"),
		run(model.KeyRunCommand, "CMD"),
		run(model.KeyRunDirectory, "WORKDIR"),
		run(model.KeyRunUser, "USER"),
		run(model.KeyRunStopSignal, "STOPSIGNAL"),
		run(model.KeyRunReady, "HEALTHCHECK"),
		run(model.KeyRunPort, "EXPOSE"),
		{At: []string{"stages", "*", "RUN", "[]"}, Form: c.FormCommand, Role: model.KeyMakes, Commands: commands, Scopes: stage},
		{At: []string{"stages", "*", "COPY", "[]"}, Form: c.FormBrings, Role: model.KeyBrings, Scopes: stage},
	},
	Source: "docs.docker.com/reference/dockerfile (ENV, ARG, FROM … AS, ENTRYPOINT, CMD, WORKDIR, USER, STOPSIGNAL, HEALTHCHECK, EXPOSE, RUN, COPY, ADD, environment replacement: an ENV variable always " +
		"overrides an ARG of its name, an instruction uses the values before it); github.com/moby/buildkit frontend/dockerfile",
}}}

// stage is the scope of a build stage; the last one is the image's.
var stage = []c.DocScope{{Depth: 1, Kind: model.DataScopeStage, Last: true}}

// run is the entry form of an instruction saying how the stage's image is run. One not stated has no documented value: the
// image the stage starts from may state it.
func run(role model.KeyRole, instruction string) c.DocEntry {
	return c.DocEntry{At: []string{"stages", "*", instruction}, Form: c.FormValue, Role: role, Scopes: stage}
}

// args is the entry form of ARG instructions: a default sets the argument, a name alone is passed by who builds.
func args(at ...string) c.DocEntry {
	e := c.DocEntry{At: at, Form: c.FormMember, Role: model.KeySets, Bare: model.KeyPasses, Cell: model.CellBuildArg}
	if at[0] == "stages" {
		e.Scopes = stage
	}
	return e
}
