package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Programs are the programs the generation's configuration data files run (query.Reader Programs).
func (r *reader) Programs(ctx context.Context) (*query.Programs, error) {
	held, err := r.gr.dataRows(ctx)
	if err != nil {
		return nil, err
	}
	prints := ""
	if held.makes && r.gr.g.Pointer.Model < printsSince {
		prints = printsUnread
	}
	return &query.Programs{PrintsUnread: prints, Rows: held.programs, Commands: held.commands, CommandsUnread: held.commandsUnread, RunUnread: held.runUnread, CallsUnread: held.callsUnread, BuildsUnread: held.buildsUnread, Unnamed: held.unnamed, Unrun: held.unrun, ImageChains: held.imageChains, ImageContainers: held.imageContainers, ImageSettings: held.imageSettings,
		Absent: r.gr.configAbsent(held), OutOfScope: r.gr.configOutOfScope(),
		StepsNotRecorded: held.stepsOpen || held.steps && r.gr.g.Pointer.Model < workflowsSince, NotRecorded: held.runsOpen || r.gr.g.Pointer.Model < programsSince}, nil
}

// programsSince is the first model version whose data entries say how a program is run (the roles model.KeyRole.OfRun).
// A generation of it may hold a file an older version stored (its key does not hold the version), so both are asked.
const programsSince = 248

// workflowsSince is the first model version whose data entries say when, on which condition and with which rights a step of a
// workflow runs (the roles model.KeyRunEvent to model.KeyRunVaries).
const workflowsSince = 260

// servicesSince is the first model version whose data entries say of a compose service under which profile it is started, what its container is
// named and what it takes from another file (the roles model.KeyRunProfile to model.KeyRunFrom).
const servicesSince = 261

// printsSince is the first model version whose record of what is not followed holds the commands make runs for what they print.
const printsSince = 266

const printsUnread = "the generation does not record what the commands do that make runs for what they print ($(shell …))"

const servicesUnread = "the generation does not record under which profile its compose services are started, the names of their containers, nor what they take from other files"

// replaced reports a property of which what an inner part states takes the place of all an outer one states: the directory
// and the shell of a step, the rights of a job.
func replaced(r model.KeyRole) bool {
	return r == model.KeyRunDirectory || r == model.KeyRunShell || r == model.KeyRunRight
}

// addPrograms files the programs data file f, at path p, states: each innermost part of a deployment (a container, a
// compose service, a build stage, a job's step) of which, or of a part enclosing it, the file says how it is run, with
// the properties of both: a container that states nothing of its own has its object's copies all the same. A part that
// only changes one another document declares (an autoscaler's target, the service of a timer or a drop-in) is kept apart:
// joinChanges gives its properties to that part's programs.
func (e *envRows) addPrograms(f *model.FileFragment, p string) {
	d, s := &f.Data, &f.Scopes
	if f.Stamp.Model < programsSince {
		e.runsOpen = true
	}
	own := make([][]query.RunProperty, len(s.Kind))
	states := make([]map[string]bool, len(s.Kind)) // by scope, the properties of replaced it states
	env := make([][]query.ProgramVariable, len(s.Kind))
	envGaps := make([][]query.StartGap, len(s.Kind))
	for i, role := range d.Role {
		at := d.Scope[i]
		switch {
		case role.OfRun():
			own[at] = append(own[at], runProperty(f, p, i))
			if replaced(role) {
				if states[at] == nil {
					states[at] = map[string]bool{}
				}
				states[at][runName(role)] = true
			}
		case (role == model.KeySets || role == model.KeyPasses) && d.Cell[i] == model.CellEnv:
			env[at] = append(env[at], variable(f, p, i))
		case role == model.KeyImportsAll:
			for r := d.Refs[i].Off; r < d.Refs[i].Off+d.Refs[i].N; r++ {
				if c := f.DataRefs.Cell[r]; c == model.CellObjectKey || c == model.CellFile {
					envGaps[at] = append(envGaps[at], query.StartGap{Reason: model.ReasonConfiguration.String(), Place: fmt.Sprintf("%s:%d", p, lineOf(f.LineStarts, d.Site[i].Start)),
						Read: "every variable of " + f.Strings.At(f.DataRefs.Name[r])})
				}
			}
		}
	}
	e.makes = e.makes || slices.Contains(s.Kind, model.DataScopeTarget)
	enclosing := make([]bool, len(s.Kind)) // a part with parts of its own: they are what runs in it
	for _, at := range s.Parent {
		if at != model.NoIndex {
			enclosing[at] = true
		}
	}
	for i := range own {
		if enclosing[i] || s.Kind[i] == model.DataScopeFile || s.Kind[i] == model.DataScopeDocument {
			continue
		}
		pr := query.Program{Name: dataScopeName(f, uint32(i)), Part: s.Kind[i].String(), Path: p, Scope: uint32(i), Line: lineOf(f.LineStarts, s.Site[i].Start), Followed: link.Followed(s.Kind[i]),
			Final: s.Kind[i] != model.DataScopeStage || s.Flags[i]&model.ScopeLast != 0}
		if up := s.Parent[i]; s.Kind[i] == model.DataScopeJob && up != model.NoIndex && s.Kind[up] != model.DataScopeJob {
			pr.CallsWorkflow = slices.ContainsFunc(own[i], func(o query.RunProperty) bool { return o.Property == runName(model.KeyRunUses) })
		}
		if s.Kind[i] == model.DataScopeService && (f.Stamp.Model < servicesSince || e.model < servicesSince) {
			pr.PropertiesUnread = servicesUnread
		}
		var chain []uint32
		for at := uint32(i); at != model.NoIndex; at = s.Parent[at] {
			chain = append(chain, at)
			if s.Kind[at] == model.DataScopeObject && s.Name[at] != model.NoStr {
				pr.Object = f.Strings.At(s.Name[at])
			}
		}
		slices.Reverse(chain)
		scales := pr.Object != ""
		if s.Kind[i] == model.DataScopeJob {
			e.steps, e.stepsOpen = true, e.stepsOpen || f.Stamp.Model < workflowsSince
		}
		inner := func(from int, sets func(at uint32) bool) bool { return slices.ContainsFunc(chain[from+1:], sets) }
		for n, at := range chain {
			for _, v := range env[at] {
				if !inner(n, func(in uint32) bool {
					return slices.ContainsFunc(env[in], func(o query.ProgramVariable) bool { return o.Name == v.Name })
				}) {
					pr.Env = append(pr.Env, v)
				}
			}
			pr.EnvGaps = append(pr.EnvGaps, envGaps[at]...)
			for _, prop := range own[at] {
				if inner(n, func(in uint32) bool { return states[in][prop.Property] }) {
					continue
				}
				scales = scales && (prop.Property == runName(model.KeyRunCopiesMin) || prop.Property == runName(model.KeyRunCopiesMax))
				pr.Properties = append(pr.Properties, prop)
			}
		}
		if len(pr.Properties) == 0 {
			continue // no file says how it is run: an object that runs nothing (a ConfigMap)
		}
		if scales || s.Flags[i].Has(model.ScopeChanges) {
			e.changes = append(e.changes, pr)
			continue
		}
		e.programs = append(e.programs, pr)
	}
}

// joinChanges gives what a file states of a part another file declares (the copies of an autoscaler, the time of a timer, the
// settings of a drop-in) to every program of a part of that name, and orders the programs by place. A name is unique in one
// namespace of a cluster, or on one host, only, and which files are applied together is not in them: each property names
// its place, and none is picked. A default is what the files state nowhere, so one goes where a change states the property.
// A change of a part no file declares is a row of its own.
func (e *envRows) joinChanges() {
	of := map[string][]int{}
	for i := range e.programs {
		if k := declared(&e.programs[i]); k != "" {
			of[k] = append(of[k], i)
		}
	}
	var alone []query.Program
	stated := map[string]map[string]bool{} // by the part changed, the properties a change of it states
	for i := range e.changes {
		k := declared(&e.changes[i])
		if len(of[k]) == 0 {
			alone = append(alone, e.changes[i])
			continue
		}
		if stated[k] == nil {
			stated[k] = map[string]bool{}
		}
		for _, c := range e.changes[i].Properties {
			stated[k][c.Property] = true
		}
	}
	for k, said := range stated {
		for _, i := range of[k] {
			p := &e.programs[i]
			p.Properties = slices.DeleteFunc(p.Properties, func(r query.RunProperty) bool {
				e.compared++
				return r.Default && said[r.Property]
			})
		}
	}
	for i := range e.changes {
		for _, at := range of[declared(&e.changes[i])] {
			e.programs[at].Properties = append(e.programs[at].Properties, e.changes[i].Properties...)
			e.programs[at].Env = append(e.programs[at].Env, e.changes[i].Env...)
			e.programs[at].EnvGaps = append(e.programs[at].EnvGaps, e.changes[i].EnvGaps...)
		}
	}
	e.programs, e.changes = append(e.programs, alone...), nil
	e.dropDefaults()
	slices.SortStableFunc(e.programs, func(a, b query.Program) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
}

// declared names the part program p is of, where another file may change it: an object or a service; "" for a build stage or a
// job's step.
func declared(p *query.Program) string {
	switch {
	case p.Object != "":
		return "object " + p.Object
	case p.Part == model.DataScopeService.String():
		return "service " + p.Name
	}
	return ""
}

// dropDefaults takes the documented defaults from the programs several files declare: an object or a compose service of one
// name in two files may be one program, one file a change of the other (a Kustomize patch, a compose override), and what a
// change does not state is what the other file says. Which files are applied together is not in them, so what is not
// stated is not known there. A part of such a file that stated nothing itself is no program of its own.
func (e *envRows) dropDefaults() {
	in := map[string]string{}
	several := map[string]bool{}
	for i := range e.programs {
		k := declared(&e.programs[i])
		if at, seen := in[k]; seen && at != e.programs[i].Path {
			several[k] = true
		}
		in[k] = e.programs[i].Path
	}
	e.programs = slices.DeleteFunc(e.programs, func(p query.Program) bool {
		if k := declared(&p); k == "" || !several[k] {
			return false
		}
		return !slices.ContainsFunc(p.Properties, func(r query.RunProperty) bool { return !r.Default })
	})
	for i := range e.programs {
		if k := declared(&e.programs[i]); k != "" && several[k] {
			e.programs[i].Properties = slices.DeleteFunc(e.programs[i].Properties, func(r query.RunProperty) bool { return r.Default })
		}
	}
}

// runName is the property a role of a run is, as the reader names it: Copies for KeyRunCopies.
func runName(r model.KeyRole) string { return strings.TrimPrefix(r.String(), "Run") }

// runProperty is entry i of data file f, at path p, a property of a run.
func runProperty(f *model.FileFragment, p string, i int) query.RunProperty {
	d := &f.Data
	out := query.RunProperty{Property: runName(d.Role[i]), Key: f.Strings.At(d.Key[i]), Path: p, Line: lineOf(f.LineStarts, d.Site[i].Start),
		Scope: dataScopeName(f, d.Scope[i]), Literal: d.Value[i] == model.ValueLiteral || d.Value[i] == model.ValueDefault,
		Default: d.Value[i] == model.ValueDefault}
	if l := d.Lit[i]; l != model.NoLit {
		out.Value, out.Stated = f.Strings.At(f.Lits.Text[l]), true
	}
	for r := d.Refs[i].Off; r < d.Refs[i].Off+d.Refs[i].N; r++ {
		out.Refers = append(out.Refers, f.Strings.At(f.DataRefs.Name[r]))
	}
	return out
}

// variable is entry i of data file f, at path p, a variable set for the programs of its scope.
func variable(f *model.FileFragment, p string, i int) query.ProgramVariable {
	r := runProperty(f, p, i)
	return query.ProgramVariable{Name: r.Key, Value: r.Value, Stated: r.Stated, Literal: r.Literal, Refers: r.Refers, Path: p, Line: r.Line, Scope: r.Scope}
}
