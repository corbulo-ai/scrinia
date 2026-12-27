package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// programAt names a program: its data file and its scope's row there, or, with no file, a command's row of the record.
type programAt struct {
	path  string
	scope uint32
}

// addStarts gives each program followed when the generation was published the functions it starts and the gaps of that
// (model.StartRecord). A generation without the record, or one whose run failed, says so of every program.
func (gr *Graph) addStarts(ctx context.Context, e *envRows) error {
	code, err := link.StartCode()
	if err != nil {
		return err
	}
	r, ok, err := gr.g.Starts(ctx, code)
	if err != nil {
		return err
	}
	unread := ""
	switch {
	case !ok:
		unread = "the generation does not record which functions its programs start"
	case r.Head.Absent != model.ReasonInvalid:
		unread = "which functions the programs start: that part of the index failed (" + r.Head.Absent.String() + ")"
	}
	if unread != "" {
		e.commandsUnread = unread
		for i := range e.programs {
			e.programs[i].StartGaps = []query.StartGap{{Reason: model.ReasonNotBuilt.String(), Read: unread}}
			e.programs[i].UsesUnread = unread
		}
		return nil
	}
	if !gr.stores("ChainCalls", "ContainerCalls", "SettingChanges", "SettingReads", "StartUnfollowed") {
		e.callsUnread = "the generation does not record what the commands of its scripts, targets and steps open, build and change, nor which of them could not be followed"
	}
	if !gr.stores("CommandRuns", "CommandRunPlaces") {
		e.runUnread = "the generation lists no command of a package script or a make target that a program runs, only those none was found to run"
	}
	if !gr.stores("StartBuilds", "StartBuildGaps", "FeatureSets") {
		e.buildsUnread = "which command built the programs it starts: the generation does not record it"
	}
	usesUnread := ""
	if !gr.stores("Uses", "UseSecrets", "HeldSecrets", "Publishes", "PublishCredentials", "PublishGaps") {
		usesUnread = "the generation does not record what the steps of its workflows use and publish"
	}
	var testsUnread []query.StartGap // no gap of the record says it: the version that made it took a run of tests for a command that starts nothing
	if !gr.stores("TestRuns", "TestPackages") {
		testsUnread = []query.StartGap{{Reason: model.ReasonNotBuilt.String(), Read: "whether it runs tests, and which: the generation does not record it"}}
	}
	str := func(ix model.StrIx) string {
		if ix == model.NoStr {
			return ""
		}
		return r.Strings.At(ix)
	}
	runBy := commandRuns(r, str)
	starts, gaps := map[programAt][]query.ProgramStart{}, map[programAt][]query.StartGap{}
	tests := map[programAt][]query.TestRun{}
	through := make([][]string, len(r.Starts.Path))
	for i, s := range r.Places.Start {
		through[s] = append(through[s], fmt.Sprintf("%s:%d", str(r.Places.Path[i]), r.Places.Line[i]))
	}
	builds, err := gr.programBuilds(r)
	if err != nil {
		return err
	}
	buildRow, sets, seen := map[uint32]int{}, readFeatureSets(r), map[string]bool{}
	for i, start := range r.Builds.Start {
		buildRow[start] = i
	}
	runs := make(map[uint32]uint32, len(r.Tests.Start))
	for i, row := range r.Tests.Start {
		runs[row] = uint32(i)
	}
	ofTests := &testFunctions{gr: gr, r: r, str: str, dirs: map[string][]testFunction{}, packages: make([][]string, len(r.Tests.Start))}
	for i, run := range r.TestDirs.Run {
		ofTests.packages[run] = append(ofTests.packages[run], str(r.TestDirs.Dir[i]))
	}
	for i, p := range r.Starts.Path {
		if run, is := runs[uint32(i)]; is {
			at := programAt{str(p), r.Starts.Scope[i]}
			x, open, err := ofTests.of(ctx, run, through[i])
			if err != nil {
				return err
			}
			tests[at], gaps[at] = append(tests[at], x), append(gaps[at], open...)
			continue
		}
		found := false
		for _, c := range gr.byKey[r.Starts.Callable[i]] {
			if gr.cl.Nodes.Unit[c] != r.Starts.Unit[i] {
				continue
			}
			nd, err := gr.place(ctx, c)
			if err != nil {
				return err
			}
			at := programAt{str(p), r.Starts.Scope[i]}
			starts[at] = append(starts[at], query.ProgramStart{Function: nd, Through: through[i], Build: builds[uint32(i)]})
			found = true
			b, ok := buildRow[uint32(i)]
			t := &r.Builds
			if !ok || at.path == "" && len(runBy[at.scope]) > 0 { // the program that runs the command built it, with what it gives the command
				continue
			}
			key := fmt.Sprint(c, t.Path[b], t.Line[b], t.Module[b], t.Root[b], t.Profile[b], t.Set[b])
			if seen[key] { // the one build, started by another program's command
				continue
			}
			seen[key] = true
			x := builtProgram{start: nd, unit: r.Starts.Unit[i], module: t.Module[b], build: builds[uint32(i)]}
			if t.Set[b] != model.NoIndex {
				x.features = sets[t.Set[b]]
			}
			e.built = append(e.built, x)
		}
		if !found {
			at := programAt{str(p), r.Starts.Scope[i]}
			gaps[at] = append(gaps[at], query.StartGap{Reason: model.ReasonInternalFailure.String(), Place: through[i][0],
				Read: "a function it starts: the part of the index holding it failed"})
		}
	}
	for i, p := range r.Gaps.Path {
		at := programAt{str(p), r.Gaps.Scope[i]}
		gaps[at] = append(gaps[at], query.StartGap{Reason: r.Gaps.Reason[i].String(), Place: fmt.Sprintf("%s:%d", str(r.Gaps.At[i]), r.Gaps.Line[i]), Read: str(r.Gaps.Read[i])})
	}
	chains, containers := chainCalls(r, str), e.containerCalls(r, str)
	changes, reads := settingRows(r, str)
	for i, what := range r.Unfollowed.What {
		at := query.StartAside{Path: str(r.Unfollowed.At[i]), Line: r.Unfollowed.Line[i]}
		switch what {
		case model.UnfollowedProgram:
			e.unnamed = append(e.unnamed, at)
		case model.UnfollowedScript:
			e.unrun = append(e.unrun, at)
		case model.UnfollowedChain:
			e.imageChains = append(e.imageChains, at)
		case model.UnfollowedContainer:
			e.imageContainers = append(e.imageContainers, at)
		case model.UnfollowedSetting:
			e.imageSettings = append(e.imageSettings, at)
		case model.UnfollowedInvalid:
		}
	}
	ofStep := map[programAt][]query.StartedCommand{}
	c := &r.Commands
	for i, p := range c.Path {
		at := programAt{scope: uint32(i)}
		x := query.StartedCommand{Text: str(c.Text[i]), Path: str(p), Line: c.Line[i], Network: str(c.Network[i]), Sends: c.Sends[i].String(), Starts: starts[at], Tests: tests[at], StartGaps: slices.Concat(gaps[at], testsUnread), Chains: chains[at], Containers: containers[at], SettingChanges: changes[at], RunsWith: reads[at], RunBy: runBy[uint32(i)]}
		if s := str(c.Settings[i]); s != "" {
			x.Settings = strings.Split(s, ",")
		}
		if s := c.Scope[i]; s != model.NoIndex { // a step's: what it starts, the step does
			step := programAt{str(c.In[i]), s}
			x.RunBy = []query.CommandRun{{Path: step.path, Scope: step.scope}}
			ofStep[step] = append(ofStep[step], x)
			continue
		}
		e.commands = append(e.commands, x)
	}
	e.addUses(r, str)
	e.addPublishes(r, str)
	for i := range e.programs {
		p := &e.programs[i]
		p.UsesUnread = usesUnread
		at := programAt{p.Path, p.Scope}
		p.Starts, p.StartGaps, p.Commands, p.Chains, p.Containers = starts[at], gaps[at], ofStep[at], chains[at], containers[at]
		p.SettingChanges, p.RunsWith, p.Tests = changes[at], reads[at], tests[at]
		for _, c := range p.Commands {
			p.Tests = append(p.Tests, c.Tests...)
			for _, s := range c.Starts {
				if !slices.ContainsFunc(p.Starts, func(o query.ProgramStart) bool { return o.Function.ID == s.Function.ID }) {
					p.Starts = append(p.Starts, s)
				}
			}
			for _, g := range c.StartGaps {
				if !slices.Contains(p.StartGaps, g) {
					p.StartGaps = append(p.StartGaps, g)
				}
			}
		}
		if p.Part == model.DataScopeAction.String() {
			p.StartGaps = []query.StartGap{{Reason: model.ReasonConfiguration.String(), Place: fmt.Sprintf("%s:%d", p.Path, p.Line),
				Read: "what hands it its inputs and files: it is a part of each step that uses the action, and what it starts there that step's answer says"}}
			continue
		}
		followed := p.Followed && (p.Part != model.DataScopeJob.String() || gr.g.Pointer.Model >= workflowsSince)
		if !followed && len(p.Starts)+len(p.Tests)+len(p.StartGaps) == 0 { // else it runs nothing of the repository
			p.StartGaps = []query.StartGap{{Reason: model.ReasonNotBuilt.String(), Place: fmt.Sprintf("%s:%d", p.Path, p.Line), Read: "the functions it starts: the commands of a " + p.Part + " are not followed"}}
		}
		for _, g := range testsUnread {
			if !slices.Contains(p.StartGaps, g) { // one of its commands' own
				p.StartGaps = append(p.StartGaps, g)
			}
		}
	}
	return nil
}

// commandRuns are the programs that run each command of record r, by its row. str gives the record's texts.
func commandRuns(r *model.StartRecord, str func(model.StrIx) string) map[uint32][]query.CommandRun {
	t, out := &r.RunBy, map[uint32][]query.CommandRun{}
	through := make([][]string, len(t.Command))
	for i, run := range r.RunPlaces.Run {
		through[run] = append(through[run], fmt.Sprintf("%s:%d", str(r.RunPlaces.Path[i]), r.RunPlaces.Line[i]))
	}
	for i, c := range t.Command {
		out[c] = append(out[c], query.CommandRun{Path: str(t.Path[i]), Scope: t.Scope[i], Through: through[i], Perhaps: t.Perhaps[i] != 0})
	}
	return out
}

// addUses gives the programs the references of r to code from outside they run, with the secrets each is handed: by the step, then by the
// variables of the parts around it, but for one the step itself hands on. str gives the record's texts.
func (e *envRows) addUses(r *model.StartRecord, str func(model.StrIx) string) {
	u, h, held := &r.Uses, &r.Handed, heldOf(r)
	ofStep, handed := map[programAt][]int{}, make([][]int, len(u.In))
	for i, p := range u.In {
		at := programAt{str(p), u.Scope[i]}
		ofStep[at] = append(ofStep[at], i)
	}
	for i, of := range h.Use {
		handed[of] = append(handed[of], i)
	}
	gap := func(path string, line uint32, read string) query.StartGap {
		return query.StartGap{Reason: model.ReasonConfiguration.String(), Place: fmt.Sprintf("%s:%d", path, line), Read: read}
	}
	for n := range e.programs {
		p := &e.programs[n]
		for _, i := range ofStep[programAt{p.Path, p.Scope}] {
			use := query.Use{Reference: str(u.Reference[i]), By: u.By[i].String(), Path: str(u.Path[i]), Line: u.Line[i]}
			if u.By[i] == model.UsedUnknown {
				p.UseGaps = append(p.UseGaps, gap(use.Path, use.Line, "which code from outside "+use.Reference+" runs: an expression decides it, or the file it names is not read"))
			}
			hands := func(name model.StrIx, key string, by *query.ProgramVariable) {
				switch {
				case name == model.NoStr && by == nil:
					use.SecretGaps = append(use.SecretGaps, gap(use.Path, use.Line, "what it hands on as "+key))
				case name == model.NoStr:
					use.SecretGaps = append(use.SecretGaps, gap(by.Path, by.Line, "what it hands on as "+key))
				case str(name) != "": // else a variable that holds none, in place of an enclosing part's
					use.Secrets = append(use.Secrets, query.HandedSecret{Name: str(name), Key: key, By: by})
				}
			}
			own := map[string]bool{}
			for _, s := range handed[i] {
				own[str(h.Key[s])] = true
				hands(h.Name[s], str(h.Key[s]), nil)
			}
			for k := range p.Env {
				v := &p.Env[k]
				if key := "env." + v.Name; !own[key] && !p.CallsWorkflow {
					for _, name := range held[variableAt{v.Path, key, v.Line}] {
						hands(name, key, v)
					}
				}
			}
			p.Uses = append(p.Uses, use)
		}
	}
}

// variableAt names a variable a part of a workflow sets: its key and where.
type variableAt struct {
	path, key string
	line      uint32
}

// heldOf are the secrets the variables of workflows' files and jobs hold, NoStr for what is not known.
func heldOf(r *model.StartRecord) map[variableAt][]model.StrIx {
	h := &r.Held
	out := map[variableAt][]model.StrIx{}
	for i, p := range h.Path {
		at := variableAt{r.Strings.At(p), r.Strings.At(h.Key[i]), h.Line[i]}
		out[at] = append(out[at], h.Name[i])
	}
	return out
}

// An answer names three stored values otherwise than their constants are named: by what is found, and not by what it may mean. A constant's name is part of
// the model's shape (model.ShapeHash), so that changing it there makes another model version.

// sentAs is the name an answer has for what a publish sends.
func sentAs(v model.PublishedAs) string {
	if v == model.PublishedContract {
		return "Transactions"
	}
	return v.String()
}

// withChain is the name an answer has for what a call does with a chain.
func withChain(v model.ChainDoes) string {
	if v == model.ChainDoesHolds {
		return "NoSend"
	}
	return v.String()
}

// signsWith is the name an answer has for whose the keys of a call are.
func signsWith(v model.ChainAccounts) string {
	if v == model.AccountsPrivate {
		return "NotInRepository"
	}
	return v.String()
}

// addPublishes gives the programs what they send out of the repository, by r, whose texts str gives.
func (e *envRows) addPublishes(r *model.StartRecord, str func(model.StrIx) string) {
	t, c, g := &r.Publish, &r.With, &r.Open
	ofStep := map[programAt][]int{}
	rows := make([]query.Publish, len(t.In))
	place := func(path model.StrIx, line uint32) string {
		if path == model.NoStr {
			return ""
		}
		return fmt.Sprintf("%s:%d", str(path), line)
	}
	for i, p := range t.In {
		at := programAt{str(p), t.Scope[i]}
		ofStep[at] = append(ofStep[at], i)
		rows[i] = query.Publish{What: sentAs(t.What[i]), At: place(t.Path[i], t.Line[i]), Place: str(t.Place[i]), PlaceAt: place(t.PlacePath[i], t.PlaceLine[i]), Why: str(t.Why[i]), Environment: str(t.Environment[i])}
		if t.Command[i] != model.NoIndex {
			rows[i].Command = str(r.Commands.Text[t.Command[i]])
		}
		if o := t.Outsiders[i]; o != model.OutsiderNone {
			rows[i].Outsiders = o.String()
		}
		if by := str(t.RunsFor[i]); by != "" {
			rows[i].RunsFor = strings.Split(by, ",")
		}
	}
	for i, of := range c.Publish {
		rows[of].Credentials = append(rows[of].Credentials, query.Credential{Kind: c.Kind[i].String(), Name: str(c.Name[i]), At: place(c.Path[i], c.Line[i])})
	}
	for i, of := range g.Publish {
		w := query.StartGap{Reason: g.Reason[i].String(), Place: place(g.Path[i], g.Line[i]), Read: str(g.Read[i])}
		if g.Of[i] == model.PublishOfPlace {
			rows[of].PlaceGaps = append(rows[of].PlaceGaps, w)
		} else {
			rows[of].CredentialGaps = append(rows[of].CredentialGaps, w)
		}
	}
	for n := range e.programs {
		p := &e.programs[n]
		for _, i := range ofStep[programAt{p.Path, p.Scope}] {
			p.Publishes = append(p.Publishes, rows[i])
		}
	}
}

// chainCalls are the calls of r that open a chain or talk to one, by the program or the command whose they are.
func chainCalls(r *model.StartRecord, str func(model.StrIx) string) map[programAt][]query.ChainCall {
	t, g := &r.Chains, &r.ChainOpen
	gaps := make([][]query.ChainGap, len(t.Path))
	for i, call := range g.Call {
		gaps[call] = append(gaps[call], query.ChainGap{Of: g.Of[i].String(),
			StartGap: query.StartGap{Reason: g.Reason[i].String(), Place: fmt.Sprintf("%s:%d", str(g.At[i]), g.Line[i]), Read: str(g.Read[i])}})
	}
	out := map[programAt][]query.ChainCall{}
	for i, p := range t.Path {
		c := query.ChainCall{Path: str(t.At[i]), Line: t.Line[i], Does: withChain(t.Does[i]), Address: str(t.Address[i]), Chain: str(t.Chain[i]),
			Fork: str(t.Fork[i]), Block: str(t.Block[i]), Gaps: gaps[i]}
		if w := t.Place[i]; w != model.ChainPlaceInvalid {
			c.Where = w.String()
		}
		if a := t.Accounts[i]; a != model.AccountsInvalid {
			c.Accounts = signsWith(a)
		}
		if by := t.Opened[i]; by != model.NoIndex {
			c.Opened = fmt.Sprintf("%s:%d", str(t.At[by]), t.Line[by])
		}
		at := programAt{str(p), t.Scope[i]}
		out[at] = append(out[at], c)
	}
	return out
}

// containerCalls are the calls of r that build an image or start a container, by the program or the command whose they are.
func (e *envRows) containerCalls(r *model.StartRecord, str func(model.StrIx) string) map[programAt][]query.ContainerCall {
	t := &r.Containers
	calls := make([]query.ContainerCall, len(t.Path))
	declared := map[programAt]*query.Program{}
	for i := range e.programs {
		p := &e.programs[i]
		declared[programAt{p.Path, p.Scope}] = p
	}
	for i := range t.Path {
		c := &calls[i]
		c.Path, c.Line, c.Does, c.Image, c.Name = str(t.At[i]), t.Line[i], t.Does[i].String(), str(t.Image[i]), str(t.Name[i])
		if w := t.Runs[i]; w != model.ContainerRunsInvalid {
			c.Runs = w.String()
		}
		if by := t.For[i]; by != model.NoIndex {
			c.For = calls[by].Name
		}
		if file := t.OfFile[i]; file != model.NoStr {
			c.Declared = str(file)
			if p := declared[programAt{c.Declared, t.OfScope[i]}]; p != nil {
				c.Of, c.Declared = p.Name, fmt.Sprintf("%s:%d", p.Path, p.Line)
			}
		}
	}
	for i, call := range r.Reads.Call {
		calls[call].Files = append(calls[call].Files, query.ContainerFile{Path: str(r.Reads.Path[i]), Use: r.Reads.Use[i].String()})
	}
	for i, call := range r.Sets.Call {
		calls[call].Sets = append(calls[call].Sets, query.ContainerSet{Name: str(r.Sets.Name[i]), Value: str(r.Sets.Value[i]), Is: r.Sets.Is[i].String()})
	}
	for i, call := range r.Unread.Call {
		calls[call].Gaps = append(calls[call].Gaps, query.ContainerGap{Of: r.Unread.Of[i].String(),
			StartGap: query.StartGap{Reason: r.Unread.Reason[i].String(), Place: fmt.Sprintf("%s:%d", str(r.Unread.At[i]), r.Unread.Line[i]), Read: str(r.Unread.Read[i])}})
	}
	out := map[programAt][]query.ContainerCall{}
	for i, p := range t.Path {
		at := programAt{str(p), t.Scope[i]}
		out[at] = append(out[at], calls[i])
	}
	return out
}
