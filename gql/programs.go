package gql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// programs answers what the repository's configuration data files run and how (query.Reader Programs). Like failures it
// is read from stored rows that are no nodes: the list is no answer of the session (no id, no groups, no within).
func (e *Engine) programs(ctx context.Context, a map[string]any) (any, error) {
	if e.cfg.CallRoles == nil { // what of a command is a secret is not known
		return nil, errNoCallRoles
	}
	return e.programList(ctx, a)
}

// programList is the list programs answers. Its rows show commands, so it is an answer only where what of one is a secret is known; its count is
// one anywhere.
func (e *Engine) programList(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the programs of the configuration files: %w", err)
	}
	in, rows := strArg(a, "in"), programsOf(ps, a)
	gaps := append(absentConfig(ps.Absent), outOfScope(ps.OutOfScope, in)...)
	if ps.NotRecorded {
		gaps = append(gaps, notRecorded("the generation does not record how the programs of its configuration files are run"))
	}
	if ps.StepsNotRecorded {
		gaps = append(gaps, notRecorded("the generation does not record what starts the steps of its workflows, on which condition and with which rights"))
	}
	return pagedList("ProgramList", rows, gaps, e.programRow), nil
}

// programsOf are the programs the arguments a of programs ask for.
func programsOf(ps *query.Programs, a map[string]any) []query.Program {
	in, named := strArg(a, "in"), strArg(a, "named")
	var rows []query.Program
	for _, p := range ps.Rows {
		if strings.HasPrefix(p.Path, in) && (named == "" || p.Name == named || strings.HasSuffix(p.Name, "/"+named) || p.Object == named) {
			rows = append(rows, p)
		}
	}
	return rows
}

// pageOf is the part of a list of n stored rows that arguments first and after ask for.
func pageOf(args map[string]any, n int) (from, to int, err error) {
	first, err := intArg(args, "first", 20)
	if err != nil {
		return 0, 0, err
	}
	if a, ok := args["after"].(string); ok && a != "" {
		if from, err = strconv.Atoi(a); err != nil || from < 0 {
			return 0, 0, refuse("after %q: give the number of rows already shown", a)
		}
	}
	from = min(from, n)
	return from, min(from+max(first, 0), n), nil
}

// pageRows are the rows of a list that is no answer of the session which arguments first and after ask for.
func pageRows[T any](args map[string]any, rows []T, row func(T) *obj) (any, error) {
	from, to, err := pageOf(args, len(rows))
	if err != nil {
		return nil, err
	}
	out := []*obj{}
	for _, r := range rows[from:to] {
		out = append(out, row(r))
	}
	return out, nil
}

// commands answers the commands of package scripts and make targets, as the generation stores them.
func (e *Engine) commands(ctx context.Context, a map[string]any) (any, error) {
	if e.cfg.CallRoles == nil { // what of a command is a secret is not known
		return nil, errNoCallRoles
	}
	return e.commandList(ctx, a)
}

// commandList is the list commands answers. Its rows show commands, so it is an answer only where what of one is a secret is known; its count is
// one anywhere.
func (e *Engine) commandList(ctx context.Context, a map[string]any) (any, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the commands of the scripts and make targets: %w", err)
	}
	in := strArg(a, "in")
	rows := slices.DeleteFunc(slices.Clone(ps.Commands), func(c query.StartedCommand) bool { return !strings.HasPrefix(c.Path, in) })
	gaps := append(absentConfig(ps.Absent), outOfScope(ps.OutOfScope, in)...)
	started, asked := a["started"].(bool)
	if asked {
		rows = slices.DeleteFunc(rows, func(c query.StartedCommand) bool { return len(c.RunBy) > 0 != started })
	}
	if ps.RunUnread != "" && ps.CommandsUnread == "" && (started || !asked) {
		gaps = append(gaps, notRecorded(ps.RunUnread))
	}
	if starting, ok := a["starting"].(bool); ok {
		before := len(rows)
		rows = slices.DeleteFunc(rows, func(c query.StartedCommand) bool { return startsSome(&c) != starting })
		if left := before - len(rows); starting && left > 0 {
			g := newObj("Gap")
			g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "not_stated", "Configuration", nil, nil
			g.vals["read"] = fmt.Sprintf("commands(starting: false): %d more, of which no function they start is known", left)
			gaps = append(gaps, g)
		}
	}
	if ps.CommandsUnread != "" {
		gaps = append(gaps, notRecorded(ps.CommandsUnread))
	}
	return pagedList("CommandList", rows, gaps, e.commandRow), nil
}

// startsSome reports a command that is known to start a function, or to have a test runner call one.
func startsSome(c *query.StartedCommand) bool {
	return len(c.Starts) > 0 || slices.ContainsFunc(c.Tests, func(t query.TestRun) bool { return len(t.Functions) > 0 })
}

func (e *Engine) commandRow(c query.StartedCommand) *obj {
	o := newObj("Command")
	place := fmt.Sprintf("%s:%d", c.Path, c.Line)
	o.vals["text"], o.vals["place"], o.vals["network"], o.vals["sends"], o.vals["networkGap"] = e.withoutKeys(c.Text), place, nilIfEmpty(e.withoutKeys(c.Network)), c.Sends, nil
	if len(c.Settings) > 0 {
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "not_stated", "Configuration", place, nil
		g.vals["read"] = "the network: the command names none, and " + strings.Join(c.Settings, ", then ") + " decides it"
		o.vals["networkGap"] = g
	}
	o.lazy["starts"] = func(ctx context.Context, asked call) (any, error) {
		return e.startsWithBuilds(ctx, asked, e.programStarts(c.Starts, c.Tests, c.StartGaps))
	}
	o.lazy["startedBy"] = func(ctx context.Context, asked call) (any, error) { return e.commandStartedBy(ctx, &c, asked) }
	o.lazy["chains"] = func(context.Context, call) (any, error) { return e.chainRows(chainsOf(ofCommand(&c), c.Chains)), nil }
	o.lazy["containers"] = func(context.Context, call) (any, error) {
		return e.containerRows(containersOf(ofCommand(&c), c.Containers)), nil
	}
	o.lazy["settingChanges"] = func(context.Context, call) (any, error) {
		return e.settingRows(settingsOf(ofCommand(&c), c.SettingChanges)), nil
	}
	o.lazy["runsWith"] = func(context.Context, call) (any, error) { return e.runRows(runsOf(ofCommand(&c), c.RunsWith)), nil }
	return o
}

// notRecorded is the gap of a question on what the index has recorded since a later version than the generation's.
func notRecorded(read string) *obj {
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "not_modelled", "NotBuilt", nil, nil, read
	return g
}

// madeSince are the plain lists of a Program's or a Command's row that say what a command does beside starting functions: an index made before they
// were recorded has none of any.
var madeSince = []string{"chains", "containers", "settingChanges", "runsWith"}

// withRowsUnread is the list of programs or of commands that answer gives for c, with a gap for the plain lists the document asks of its rows: one that
// is empty as the generation does not record what stands in it says nothing, and the list around it has to. A document that asks for none of them is
// answered whole.
func (e *Engine) withRowsUnread(ctx context.Context, c call, answer func(context.Context, map[string]any) (any, error)) (any, error) {
	list, err := answer(ctx, c.args)
	if err != nil {
		return nil, err
	}
	commands, does := false, false
	c.below(func(path string, _ map[string]any) {
		if field, is := strings.CutPrefix(path, "rows."); is {
			commands = commands || field == "commands"
			does = does || slices.Contains(madeSince, strings.TrimPrefix(field, "commands."))
		}
	})
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: what the rows of the programs do not say: %w", err)
	}
	o := list.(*obj)
	switch {
	case ps.CommandsUnread != "" && o.typ == "ProgramList" && (commands || does): // a CommandList says it whatever is asked
		addGaps(o, []*obj{notRecorded(ps.CommandsUnread)})
	case ps.CallsUnread != "" && does:
		addGaps(o, []*obj{notRecorded(ps.CallsUnread)})
	}
	if o.typ == "ProgramList" {
		addProperties(o, c, "rows.", programsOf(ps, c.args))
	}
	return o, nil
}

// serviceKinds are the kinds of property (RunPropertyKind) an index older than them states of no program (query.Program PropertiesUnread).
var serviceKinds = []string{"Name", "Profile", "From"}

// addProperties gives list o a gap where the document asks the Program rows under path for properties the generation does not record of one of ps.
func addProperties(o *obj, c call, path string, ps []query.Program) {
	asked := false
	c.below(func(at string, args map[string]any) {
		of := listArg(args, "of")
		asked = asked || at == path+"properties" && (len(of) == 0 || slices.ContainsFunc(of, func(k string) bool { return slices.Contains(serviceKinds, k) }))
	})
	i := slices.IndexFunc(ps, func(p query.Program) bool { return p.PropertiesUnread != "" })
	if asked && i >= 0 {
		addGaps(o, []*obj{notRecorded(ps[i].PropertiesUnread)})
	}
}

// startsWithBuilds is the answer o of a starts field, with a gap where the document asks its rows for the build and the generation records none.
func (e *Engine) startsWithBuilds(ctx context.Context, c call, o *obj) (any, error) {
	asked := false
	c.below(func(at string, _ map[string]any) { asked = asked || at == "rows.build" })
	if !asked || o.vals["total"] == 0 {
		return o, nil
	}
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: which builds made the programs started: %w", err)
	}
	if ps.BuildsUnread != "" {
		addGaps(o, []*obj{notRecorded(ps.BuildsUnread)})
	}
	return o, nil
}

// notFollowed are the gaps of a list of what commands do, asked for places that begin with in: the lines and the scripts nothing is known of, and
// the lines of images the list has no row for, each with what is untold of it.
func notFollowed(ps *query.Programs, in string, images []query.StartAside, untold string) []*obj {
	gaps := append(absentConfig(ps.Absent), outOfScope(ps.OutOfScope, in)...)
	if ps.CommandsUnread != "" {
		return append(gaps, notRecorded(ps.CommandsUnread))
	}
	if ps.CallsUnread != "" {
		return append(gaps, notRecorded(ps.CallsUnread))
	}
	add := func(all []query.StartAside, reason, one, several string) {
		var at []string
		for _, a := range all {
			if !strings.HasPrefix(a.Path, in) {
				continue
			}
			if a.Line > 0 {
				at = append(at, fmt.Sprintf("%s:%d", a.Path, a.Line))
			} else {
				at = append(at, a.Path)
			}
		}
		if len(at) == 0 {
			return
		}
		read := one
		if len(at) > 1 {
			read = fmt.Sprintf(several, len(at))
		}
		g := buildGap(reason, "", read+": "+someOf(at))
		g.vals["place"] = nil
		gaps = append(gaps, g)
	}
	add(ps.Unnamed, "UnexpandedMacro", "of 1 line it is not known what program it runs", "of %d lines it is not known what program they run")
	add(ps.Unrun, "NotBuilt", "1 script that nothing in the repository runs, as far as is read, is not followed", "%d scripts that nothing in the repository runs, as far as is read, are not followed")
	for _, l := range images {
		switch {
		case !strings.HasPrefix(l.Path, in):
		case l.Line == 0:
			gaps = append(gaps, buildGap("NotBuilt", l.Path, "what make runs while it reads this file: "+untold))
		default:
			gaps = append(gaps, buildGap("NotBuilt", fmt.Sprintf("%s:%d", l.Path, l.Line), "what this line does: "+untold))
		}
	}
	if ps.PrintsUnread != "" && untold != "" {
		gaps = append(gaps, notRecorded(ps.PrintsUnread))
	}
	return gaps
}

func (e *Engine) programRow(p query.Program) *obj {
	o := newObj("Program")
	o.vals["name"], o.vals["part"], o.vals["place"], o.vals["final"] = p.Name, p.Part, fmt.Sprintf("%s:%d", p.Path, p.Line), p.Final
	o.lazy["starts"] = func(ctx context.Context, asked call) (any, error) {
		return e.startsWithBuilds(ctx, asked, e.programStarts(p.Starts, p.Tests, p.StartGaps))
	}
	o.lazy["commands"] = func(context.Context, call) (any, error) {
		out := []*obj{}
		for _, c := range p.Commands {
			out = append(out, e.commandRow(c))
		}
		return out, nil
	}
	o.lazy["chains"] = func(context.Context, call) (any, error) { return e.chainRows(chainsOfProgram(&p)), nil }
	o.lazy["containers"] = func(context.Context, call) (any, error) { return e.containerRows(containersOfProgram(&p)), nil }
	o.lazy["uses"] = func(context.Context, call) (any, error) { return e.programUses(&p), nil }
	o.lazy["publishes"] = func(context.Context, call) (any, error) { return e.programPublishes(&p), nil }
	o.lazy["settingChanges"] = func(context.Context, call) (any, error) { return e.settingRows(settingsOfProgram(&p)), nil }
	o.lazy["runsWith"] = func(context.Context, call) (any, error) { return e.runRows(runsOfProgram(&p)), nil }
	o.lazy["env"] = func(context.Context, call) (any, error) { return e.programEnv(&p), nil }
	o.lazy["properties"] = func(_ context.Context, c call) (any, error) {
		of := map[string]bool{}
		for _, n := range listArg(c.args, "of") {
			of[n] = true
		}
		out := []*obj{}
		for _, r := range e.withoutListed(p.Properties) {
			if len(of) > 0 && !of[r.Property] {
				continue
			}
			out = append(out, e.propertyRow(r))
		}
		return out, nil
	}
	return o
}

// withoutListed are properties ps with the marks for the secrets of a command that is given as the list of its words: those of Command follow the
// Entrypoint's.
func (e *Engine) withoutListed(ps []query.RunProperty) []query.RunProperty {
	texts, entrypoint := make([]listed, len(ps)), []string(nil)
	for i, r := range ps {
		switch r.Property {
		case "Entrypoint":
			entrypoint = append(entrypoint, r.Value)
			fallthrough
		case "Command", "Ready", "Alive":
			texts[i] = listed{r.Property + "\n" + r.Path + "\n" + r.Scope, r.Key, r.Value}
		}
	}
	out := slices.Clone(ps)
	for i, text := range e.wordsIn(texts, func(t listed) []string {
		if strings.HasPrefix(t.scope, "Command\n") {
			return entrypoint
		}
		return nil
	}) {
		if texts[i].key != "" {
			out[i].Value = text
		}
	}
	return out
}

// propertyRow is property r of a program.
func (e *Engine) propertyRow(r query.RunProperty) *obj {
	x := newObj("RunProperty")
	x.vals["property"], x.vals["key"], x.vals["literal"], x.vals["isDefault"] = r.Property, r.Key, r.Literal, r.Default
	x.vals["value"] = nil
	if r.Stated {
		var shown string
		switch r.Property {
		case "Command", "Entrypoint", "Ready", "Alive": // RunPropertyKind: those that may be a command
			shown = e.withoutKeys(r.Value)
		case "Condition": // an expression, which may compare with a key
			shown = marked(withheld.Text(e.withoutKeys(r.Value)))
		case "Uses", "Image":
			shown = marked(withheld.Text(r.Value))
		case "Input", "Varies": // the file gives the value a name of its own choice
			left := e.commandIn(r.Key, r.Value)
			if shown = withoutAddressKeys(left); secretSetting(r.Key, left) && (r.Key != "secrets" || r.Value != "inherit") { // all of the caller's, by no name
				shown = withheldWord
			}
		default:
			shown = withoutAddressKeys(r.Value)
		}
		x.vals["value"], x.vals["literal"] = shown, r.Literal && shown == r.Value
	}
	x.vals["refersTo"] = e.references(r.Refers)
	x.vals["place"], x.vals["scope"] = fmt.Sprintf("%s:%d", r.Path, r.Line), nilIfEmpty(r.Scope)
	return x
}

// programUses is the code from outside program p runs, with the secrets it is handed and the rights of its run's token.
func (e *Engine) programUses(p *query.Program) *obj {
	o := newObj("UseList")
	rows, gaps := []*obj{}, e.startGaps(p.UseGaps)
	if p.UsesUnread != "" {
		gaps = append(gaps, notRecorded(p.UsesUnread))
	}
	for i := range p.Uses {
		u, r, s := &p.Uses[i], newObj("Use"), newObj("HandedSecretList")
		secrets, unknown := []*obj{}, e.startGaps(u.SecretGaps)
		for _, h := range u.Secrets {
			x := newObj("HandedSecret")
			x.vals["name"], x.vals["key"], x.vals["place"], x.vals["scope"] = h.Name, h.Key, nil, nil
			if h.By != nil {
				x.vals["place"], x.vals["scope"] = fmt.Sprintf("%s:%d", h.By.Path, h.By.Line), nilIfEmpty(h.By.Scope)
			}
			secrets = append(secrets, x)
		}
		s.vals["complete"], s.vals["gaps"], s.vals["rows"] = len(unknown) == 0, unknown, secrets
		r.vals["reference"], r.vals["by"], r.vals["place"], r.vals["secrets"] = marked(u.Reference), u.By, fmt.Sprintf("%s:%d", u.Path, u.Line), s
		rows = append(rows, r)
	}
	var rights any
	var stated []*obj
	for _, r := range p.Properties {
		if r.Property == "Right" {
			stated = append(stated, e.propertyRow(r))
		}
	}
	if len(stated) > 0 {
		rights = stated
	}
	o.vals["complete"], o.vals["gaps"], o.vals["rows"], o.vals["rights"] = len(gaps) == 0, gaps, rows, rights
	return o
}

// programPublishes is what program p sends out of the repository.
func (e *Engine) programPublishes(p *query.Program) *obj {
	o := newObj("PublishList")
	rows, unread := []*obj{}, []*obj{}
	if p.UsesUnread != "" {
		unread = append(unread, notRecorded(p.UsesUnread))
	}
	for i := range p.Publishes {
		u, r := &p.Publishes[i], newObj("Publish")
		to, by := newObj("PublishPlace"), newObj("CredentialList")
		gaps := e.startGaps(u.PlaceGaps)
		to.vals["complete"], to.vals["gaps"], to.vals["name"], to.vals["place"] = len(gaps) == 0, gaps, nilIfEmpty(e.withoutKeys(u.Place)), nilIfEmpty(u.PlaceAt)
		gaps, with := e.startGaps(u.CredentialGaps), []*obj{}
		for _, c := range u.Credentials {
			x := newObj("Credential")
			x.vals["kind"], x.vals["name"], x.vals["place"] = c.Kind, nilIfEmpty(marked(c.Name)), c.At
			with = append(with, x)
		}
		by.vals["complete"], by.vals["gaps"], by.vals["rows"] = len(gaps) == 0, gaps, with
		r.vals["what"], r.vals["place"], r.vals["command"], r.vals["environment"] = u.What, u.At, nilIfEmpty(e.withoutKeys(u.Command)), nilIfEmpty(withoutAddressKeys(u.Environment))
		r.vals["to"], r.vals["credentials"] = to, by
		rows = append(rows, r)
	}
	o.vals["gaps"], o.vals["rows"] = unread, rows
	return o
}

// programEnv are the variables the files set for program p.
func (e *Engine) programEnv(p *query.Program) *obj {
	o := newObj("ProgramEnv")
	rows, gaps := []*obj{}, e.startGaps(p.EnvGaps)
	for i := range p.Env {
		v, r := &p.Env[i], newObj("ProgramVariable")
		r.vals["name"], r.vals["value"], r.vals["literal"], r.vals["refersTo"] = v.Name, nil, v.Literal, e.references(v.Refers)
		if v.Stated { // it is stored as the file has it
			left := e.commandIn(v.Name, v.Value)
			shown := withoutAddressKeys(left)
			if secretSetting(v.Name, left) {
				shown = withheldWord
			}
			r.vals["value"], r.vals["literal"] = shown, v.Literal && shown == v.Value
		}
		r.vals["place"], r.vals["scope"] = fmt.Sprintf("%s:%d", v.Path, v.Line), nilIfEmpty(v.Scope)
		rows = append(rows, r)
	}
	o.vals["complete"], o.vals["gaps"], o.vals["rows"] = len(gaps) == 0, gaps, rows
	return o
}

// programStarts are the functions a program or a command starts, with why they are not all, as the generation stores them.
func (e *Engine) programStarts(starts []query.ProgramStart, tests []query.TestRun, open []query.StartGap) *obj {
	o := newObj("ProgramStarts")
	rows, gaps := []*obj{}, e.startGaps(open)
	for i := range starts {
		r := newObj("ProgramStart")
		r.vals["function"], r.vals["through"] = e.functionRow(&starts[i].Function, nil), starts[i].Through
		r.vals["build"] = e.programBuild(starts[i].Build)
		rows = append(rows, r)
	}
	runs := []*obj{}
	for i := range tests {
		runs = append(runs, e.testRunRow(&tests[i]))
	}
	o.vals["total"], o.vals["complete"], o.vals["gaps"], o.vals["rows"], o.vals["tests"] = len(rows), len(gaps) == 0, gaps, rows, runs
	return o
}

func (e *Engine) testRunRow(t *query.TestRun) *obj {
	o := newObj("TestRun")
	o.vals["packages"], o.vals["through"], o.vals["total"] = append([]string{}, t.Packages...), t.Through, len(t.Functions)
	o.vals["names"], o.vals["skips"], o.vals["benchmarks"] = nilIfEmpty(e.withoutKeys(t.Names)), nilIfEmpty(e.withoutKeys(t.Skips)), nilIfEmpty(e.withoutKeys(t.Benchmarks))
	o.vals["tags"] = append([]string{}, t.Tags...)
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) {
		return pageRows(c.args, t.Functions, func(n *query.Node) *obj { return e.functionRow(n, nil) })
	}
	return o
}

// programBuild is the build that made a program, null where none is known.
func (e *Engine) programBuild(b *query.ProgramBuild) any {
	if b == nil {
		return (*obj)(nil)
	}
	o, gaps := newObj("ProgramBuild"), e.startGaps(b.Gaps)
	o.vals["place"], o.vals["workspace"], o.vals["package"], o.vals["profile"] = b.Place, b.Workspace, b.Package, b.Profile
	o.vals["checks"], o.vals["decidedBy"], o.vals["isDefault"] = "Unknown", nil, false
	if b.Overflow != nil {
		row := overflowBuildRow(*b.Overflow)
		o.vals["checks"], o.vals["decidedBy"], o.vals["isDefault"] = row.vals["checks"], row.vals["place"], row.vals["isDefault"]
	}
	o.vals["features"], o.vals["mayFeatures"] = nil, orEmpty(b.MayFeatures)
	if b.FeaturesKnown {
		o.vals["features"] = orEmpty(b.Features)
	}
	o.vals["complete"], o.vals["gaps"] = len(gaps) == 0, gaps
	return o
}

// startGaps are the gaps of an answer the reader joined from the configuration files' rows.
func (e *Engine) startGaps(from []query.StartGap) []*obj {
	gaps := []*obj{}
	for _, s := range from {
		g, kind := newObj("Gap"), "not_stated" // the files do not say it
		switch s.Reason {
		case "NotBuilt":
			kind = "not_modelled"
		case "InternalFailure":
			kind = "absent" // the part of the index holding it failed
		}
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = kind, s.Reason, nilIfEmpty(s.Place), nil, e.withoutKeys(s.Read)
		gaps = append(gaps, g)
	}
	return gaps
}

// someOf names the first of several places, and says how many there are beside them.
func someOf(at []string) string {
	const named = 5
	if more := len(at) - named; more > 0 {
		return strings.Join(at[:named], ", ") + fmt.Sprintf(" and %d more", more)
	}
	return strings.Join(at, ", ")
}

// outOfScope are the gaps of a list read from the configuration files whose path begins with in: one for each entry of the
// scope that kept such files from being read.
func outOfScope(all []query.OutOfScope, in string) []*obj {
	var gaps []*obj
	for _, o := range all {
		at := slices.DeleteFunc(slices.Clone(o.Paths), func(p string) bool { return !strings.HasPrefix(p, in) })
		if len(at) == 0 {
			continue
		}
		g := buildGap("NotBuilt", "", "the configuration files of "+o.Entry+", which the scope the index was given calls not code: "+someOf(at))
		g.vals["kind"], g.vals["place"] = "absent", nil
		gaps = append(gaps, g)
	}
	return gaps
}

// absentConfig are the gaps of an answer read from the configuration data files: one at each file whose unit failed, and one at
// each line that was skipped.
func absentConfig(absent []query.ConfigAbsent) []*obj {
	gaps := make([]*obj, len(absent))
	for i, a := range absent {
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"] = "absent", a.Reason
		g.vals["place"], g.vals["at"] = a.Path+":0", nil
		g.vals["read"] = "the entries of " + a.Path + ", a configuration file whose unit failed"
		if a.Line > 0 {
			g.vals["place"] = fmt.Sprintf("%s:%d", a.Path, a.Line)
			g.vals["read"] = fmt.Sprintf("line %d of %s: the program the file is for cannot read it and goes on without it", a.Line, a.Path)
		}
		gaps[i] = g
	}
	return gaps
}
