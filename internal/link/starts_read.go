package link

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// startPlace is a line of a file.
type startPlace struct {
	path string
	line uint32
}

// startWord is a word of a command, and whether it is exactly what is run.
type startWord struct {
	text  string
	exact bool
	at    startPlace
}

// startCommand is a command as a file states it. stated is false where the file states none; words is empty where a
// shell decides what the line runs.
type startCommand struct {
	stated bool
	list   bool // its words are stated one by one: no shell or tool splits a line
	at     startPlace
	words  []startWord
	sets   []string // the variables the line sets for the command alone, NAME=value
	dir    string   // the directory the line changes to first: "" for none, below the one it starts in where it is not absolute, unsaid where the line does not say it
}

// startStep is one step of a build stage that makes or brings a path (model.KeyMakes, KeyBrings): open where the file
// does not say from what; from is the stage or image a path is brought from ("" with hasFrom false: the build directory).
type startStep struct {
	makes, open bool
	perhaps     bool // a command that may write key, or not
	adds        bool // a command that makes key only where there is nothing
	key, value  string
	hasFrom     bool
	from        string
	at          startPlace
	run         *startRun            // the command runs targets of a makefile, in the directory key: what they do takes the step's place
	via         []startPlace         // the places between the step and what it does: a recipe's line
	compiled    []startOutput        // a compiler's: the files it writes, by the directories its configuration names
	omits       map[string]bool      // the sources a compiler's configuration leaves out
	made        map[string]startMade // of a build: the programs it writes, by their paths
	except      []string             // the paths below its source it does not bring
	copy        bool                 // it puts the file value at key, or in the directory there
	packages    *startPackages       // of a build: the packages whose programs it writes in directory key
	argument    bool                 // value has a build argument's default in it
	said        string               // of a step that may write any file: what is not known, "" for whether it writes the one asked for
}

// startOutput is what a compiler writes, as one row of its configuration says (model.Outputs): a file of directory source
// with the ending sourceExt becomes the file of the same path below dir with the ending ext.
type startOutput struct{ dir, source, ext, sourceExt string }

// startScript is one script of a package's manifest: the line a shell runs, and where it stands.
type startScript struct {
	text string
	at   startPlace
}

// startManifest is a package's manifest: its scripts by name. open says that not all of it could be read.
type startManifest struct {
	name    string // the package's
	scripts map[string]startScript
	open    bool
}

// startRun is a call of make by a step: the makefile named ("" for the one make looks for), the words given in order,
// targets and NAME=value, the variables set for the command alone, and those the instructions before it set.
type startRun struct {
	file       string
	args, sets []string
	env        map[string]string
	words      []catalog.CommandWord // of another tool that runs something else, or is told for more than that: its command
	into       []catalog.CommandWord // the file that takes what it prints
	given      map[string]startGiven // the values who builds may change, of those env does not say
	perhaps    bool                  // a shell decides whether it runs
}

// startScope is a scope of a data file a program may be stated in, with what the file says of how it is run.
type startScope struct {
	path           string
	row            uint32
	kind           model.ScopeKind
	name           string
	last           bool
	at             startPlace
	entry, command startCommand
	said           map[model.KeyRole]startWord // the scope's image, build directory, build file, build stage and directory
	searched       *startWord                  // the PATH the scope sets
	steps          []startStep
	mounts         startMounts
	imports        []startImport         // the files of variables it takes whole
	env            map[string]string     // the variables its steps run with, as far as the file says them; unsaid for one it does not
	given          map[string]startGiven // of those: the values whoever builds may change
	needs          []startWord           // the services it needs, by their names
	profiles       []startWord           // the profiles one of which has it started
	taken          []startWord           // the places more of what is stated of it is taken from, not followed
	ports          startPorts
	home           string // the directory its paths are read from, "" for that of its file
	docker         bool   // Docker starts it: a service of a compose file, or a container of a docker command
}

// dir is the directory of the checkout the paths the scope states are read from.
func (sc *startScope) dir() string { return cmp.Or(sc.home, path.Dir(sc.path)) }

// startFiles are the programs of the generation's configuration files, by file, and the build files' stages.
type startFiles struct {
	scopes   []*startScope
	jobs     []*startJob
	acts     map[string]*startAction  // per file of an action made of steps
	stages   map[string][]*startScope // per build file: its stages in order
	services map[string][]*startScope // per file of services: they, in order
	taken    map[string][]startWord   // per file: the files more of what it states is taken from, not followed
	makes    map[string]*makeFile     // the makefiles, by path
	// manifests are the packages' manifests and outputs the rows of each compiler's configuration, by path.
	manifests    map[string]*startManifest
	modules      *startModules
	arguments    map[string]map[string]string // per build file: the defaults of the arguments stated before its first stage
	outputs      map[string][]startOutput
	sets         map[string]map[string]string                 // per file of variables: those it sets, unsaid for a value it does not say
	followed     int                                          // the commands followed and the steps looked at for a path: what following them cost
	settings     map[string]map[string]string                 // per file a package manager reads: what it says of the scripts run, by the setting's name, "" for one read to its end
	settingLines map[[2]string]uint32                         // where a file states a setting, by both
	byName       map[[2]string]*startJob                      // the jobs by the workflow's path and their name (jobNamed)
	byPath       map[string][]*startJob                       // and by the path alone (jobsAt)
	installers   map[string][]string                          // the manifests that state one of some scripts (installing)
	shells       map[string]*startShell                       // the shell scripts, by path
	ran          map[startPlace][]startRunner                 // the lines of scripts and recipes a program of the generation runs, by which
	builds       map[startPlace][]startRunner                 // and those the build of an image runs, by which stage: each build is read once, however often the programs are followed
	by           func() startRunner                           // the program that is followed; nil: what is followed is run by none
	again        bool                                         // what is followed was already, for a program: what is not known of it was told then
	unnamed      map[startPlace]bool                          // the lines met of which it is not known what program they run
	apart        map[model.UnfollowedKind]map[startPlace]bool // the lines of images that no list tells, by what they do
	read         int                                          // the configuration files read
}

// notNamed records that it is not known what program the line at runs.
func (x *startFiles) notNamed(at startPlace) {
	if x.again {
		return
	}
	if x.unnamed == nil {
		x.unnamed = map[startPlace]bool{}
	}
	x.unnamed[at] = true
}

// inImages records that the line at does what kind says while an image is built, in one, or run by make for what it prints, where no list tells it.
// A line of 0 is the file: make runs it while it reads that.
func (x *startFiles) inImages(kind model.UnfollowedKind, at startPlace) {
	if x.again {
		return
	}
	if x.apart == nil {
		x.apart = map[model.UnfollowedKind]map[startPlace]bool{}
	}
	if x.apart[kind] == nil {
		x.apart[kind] = map[startPlace]bool{}
	}
	x.apart[kind][at] = true
}

// readStarts reads the programs and build steps the generation's configuration files state.
func readStarts(ctx context.Context, g *store.Generation, cut startCut) (*startFiles, error) {
	out := &startFiles{stages: map[string][]*startScope{}, services: map[string][]*startScope{}, taken: map[string][]startWord{}, acts: map[string]*startAction{}, makes: map[string]*makeFile{}, manifests: map[string]*startManifest{},
		outputs: map[string][]startOutput{}, settings: map[string]map[string]string{}, settingLines: map[[2]string]uint32{}, sets: map[string]map[string]string{}, shells: map[string]*startShell{}, ran: map[startPlace][]startRunner{}}
	out.addModules(&g.Manifest, cut)
	out.modules, out.arguments = readStartModules(&g.Manifest), map[string]map[string]string{}
	ft := &g.Manifest.Files
	for r := range ft.Path {
		if ft.Unit[r] == model.NoIndex || ft.Class[r] != model.CodeClassConfig {
			continue
		}
		p := ft.Strings.At(ft.Path[r])
		f, err := g.Fragment(ctx, store.FileRow{Path: p, Unit: ft.Unit[r], Part: ft.Part[r], Key: ft.File[r]})
		if err != nil {
			return nil, fmt.Errorf("the data entries of %s: %w", p, err)
		}
		out.read++
		out.add(cut.rows(f), p)
	}
	slices.SortStableFunc(out.jobs, func(a, b *startJob) int {
		return cmp.Or(strings.Compare(a.path, b.path), cmp.Compare(a.job.row, b.job.row))
	})
	slices.SortStableFunc(out.scopes, func(a, b *startScope) int { return cmp.Or(strings.Compare(a.path, b.path), cmp.Compare(a.row, b.row)) })
	return out, nil
}

// Followed reports a kind of program whose commands are followed to what they start: a part run by one command, or the step of a
// workflow, whose commands are followed one after another with those of the steps before it (addJobs).
func Followed(k model.ScopeKind) bool { return byOneCommand(k) || k == model.DataScopeJob }

// byOneCommand reports a part of a file that is run by one command.
func byOneCommand(k model.ScopeKind) bool {
	return k == model.DataScopeStage || k == model.DataScopeService || k == model.DataScopeContainer || k == model.DataScopeProcess
}

// add reads data file f, at path p.
func (x *startFiles) add(f *startRows, p string) {
	d, s := &f.Data, &f.Scopes
	at := func(site model.Site) startPlace {
		n := sort.Search(len(f.LineStarts), func(i int) bool { return f.LineStarts[i] > site.Start })
		return startPlace{path: p, line: uint32(n)}
	}
	steps := x.addJobs(f.FileFragment, p, at)
	inOrder := slices.SortedFunc(maps.Values(steps), func(a, b *startPart) int { return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.row, b.row)) })
	of := map[uint32]*startScope{}
	for i, k := range s.Kind {
		if k == model.DataScopeScript {
			sh := &startShell{part: slices.Contains(f.Opaques.Kind, model.OpaqueSyntaxGap)}
			if s.Name[i] != model.NoStr {
				sh.shell = f.Strings.At(s.Name[i])
			}
			x.shells[p] = sh
		}
		if !byOneCommand(k) {
			continue
		}
		sc := &startScope{path: p, row: uint32(i), kind: k, last: s.Flags[i]&model.ScopeLast != 0, at: at(s.Site[i]), said: map[model.KeyRole]startWord{}}
		if s.Name[i] != model.NoStr {
			sc.name = f.Strings.At(s.Name[i])
		}
		sc.docker = k == model.DataScopeService && slices.Contains([]string{".yml", ".yaml"}, path.Ext(p)) // the other services are units of systemd
		of[uint32(i)] = sc
		x.scopes = append(x.scopes, sc)
		if by := map[model.ScopeKind]map[string][]*startScope{model.DataScopeStage: x.stages, model.DataScopeService: x.services}[k]; by != nil {
			by[p] = append(by[p], sc)
		}
	}
	for i, role := range d.Role {
		if role == model.KeyData && steps != nil && d.Key[i] != model.NoStr && d.Lit[i] != model.NoLit {
			addID(inOrder, d.Site[i].Start, f.Strings.At(d.Key[i]), f.text[i])
		}
		if st := steps[d.Scope[i]]; st != nil {
			st.add(f, i, at(d.Site[i]))
			continue
		}
		sc := of[d.Scope[i]]
		if sc == nil && s.Kind[d.Scope[i]] == model.DataScopeScript {
			if d.Role[i] == model.KeyRecipe && d.Lit[i] != model.NoLit {
				x.shells[p].add(f.text[i], at(d.Site[i]).line)
			}
			continue
		}
		if sc == nil && role == model.KeyRunFrom {
			x.taken[p] = append(x.taken[p], startWord{text: f.text[i], exact: d.Value[i] == model.ValueLiteral, at: at(d.Site[i])})
			continue
		}
		if sc == nil && !ofMake(f.FileFragment, i) {
			if role == model.KeySets && d.Cell[i] == model.CellEnv && s.Kind[d.Scope[i]] == model.DataScopeFile {
				x.addVariable(f, p, i)
			} else if role == model.KeySets && d.Cell[i] == model.CellBuildArg && d.Value[i] == model.ValueLiteral {
				if x.arguments[p] == nil {
					x.arguments[p] = map[string]string{}
				}
				x.arguments[p][f.Strings.At(d.Key[i])] = f.text[i]
			}
			continue
		}
		key, text := "", f.text[i]
		if d.Key[i] != model.NoStr {
			key = f.Strings.At(d.Key[i])
		}
		w := startWord{text: text, exact: d.Value[i] == model.ValueLiteral, at: at(d.Site[i])}
		if sc == nil {
			x.makeRow(f, p, i, key, w)
			continue
		}
		switch role {
		case model.KeyRunEntrypoint:
			sc.entry.add(key, w)
		case model.KeyRunCommand:
			sc.command.add(key, w)
		case model.KeyRunImage, model.KeyRunBuild, model.KeyRunBuildFile, model.KeyRunBuildStage, model.KeyRunDirectory, model.KeyRunName:
			sc.said[role] = w
		case model.KeyRunAfter:
			sc.needs = append(sc.needs, startWord{text: key, exact: true, at: w.at})
		case model.KeyRunProfile:
			sc.profiles = append(sc.profiles, w)
		case model.KeyRunFrom:
			sc.taken = append(sc.taken, w)
		case model.KeyRunPort:
			sc.ports.add(key, w)
		case model.KeySets:
			switch {
			case d.Cell[i] == model.CellEnv && key == "PATH":
				sc.searched = &w
			case !w.exact, d.Cell[i] == model.CellBuildArg: // who builds may give another value
				given := sc.gives(f.FileFragment, i, key, text, x.arguments[p])
				sc.sets(key, unsaid)
				if given != nil {
					if sc.given == nil {
						sc.given = map[string]startGiven{}
					}
					sc.given[key] = *given
				}
			default:
				sc.sets(key, text)
			}
		case model.KeyPasses:
			sc.sets(key, unsaid)
		case model.KeyRunsTarget:
			run := &startRun{file: text, env: maps.Clone(sc.env), given: maps.Clone(sc.given), perhaps: !w.exact}
			for r := d.Refs[i].Off; r < d.Refs[i].Off+d.Refs[i].N; r++ {
				word := f.Strings.At(f.DataRefs.Name[r])
				cell := f.DataRefs.Cell[r]
				if cell == model.CellEnv {
					run.sets = append(run.sets, word)
					continue
				}
				if cell == model.CellCommand {
					run.words = append(run.words, buildstep.WordOf(word))
					continue
				}
				if cell == model.CellFile {
					run.into = append(run.into, buildstep.WordOf(word))
					continue
				}
				run.args = append(run.args, word)
			}
			f.runWords(run)
			sc.steps = append(sc.steps, startStep{key: key, at: w.at, run: run})
		case model.KeyRunMount:
			sc.mounts.add(key, w)
		case model.KeyMakes, model.KeyMayMake, model.KeyBrings:
			st := startStep{makes: role == model.KeyMakes, perhaps: role == model.KeyMayMake, adds: role == model.KeyMayMake && d.Value[i] == model.ValueNone, open: !w.exact, key: key, value: text, at: w.at}
			if st.makes && d.Refs[i].N > 0 { // a copy
				st.copy = true
				if shellline.Varies(st.value) {
					if v, argument, ok := expanded(st.value, sc.env, sc.given); ok {
						st.value, st.argument = v, argument
					}
				}
			}
			for r := d.Refs[i].Off; !st.makes && r < d.Refs[i].Off+d.Refs[i].N; r++ {
				if name := f.Strings.At(f.DataRefs.Name[r]); f.DataRefs.Cell[r] == model.CellFile {
					st.except = append(st.except, name)
				} else {
					st.hasFrom, st.from = true, name
				}
			}
			sc.steps = append(sc.steps, st)
		case model.KeyImportsAll:
			im := startImport{at: w.at}
			if d.Refs[i].N > 0 && f.DataRefs.Cell[d.Refs[i].Off] == model.CellFile {
				im.name = f.Strings.At(f.DataRefs.Name[d.Refs[i].Off])
			}
			sc.imports = append(sc.imports, im)
		case model.KeyData, model.KeyDocuments, model.KeyMentions, model.KeyNames, model.KeyTarget, model.KeyNeeds, model.KeyRecipe,
			model.KeyRunAlive, model.KeyRunAttempts, model.KeyRunCopies, model.KeyRunCopiesMax, model.KeyRunCopiesMin, model.KeyRunKind,
			model.KeyRunMemory, model.KeyRunOverlap, model.KeyRunReady, model.KeyRunReplace, model.KeyRunRestart,
			model.KeyRunRestartWait, model.KeyRunStartsMax, model.KeyRunStartsWindow, model.KeyRunLimit,
			model.KeyRunEvent, model.KeyRunCondition, model.KeyRunShell, model.KeyRunUses, model.KeyRunInput, model.KeyRunRight, model.KeyRunApproval, model.KeyRunVaries,
			model.KeyRunSchedule, model.KeyRunStopSignal, model.KeyRunStopTime, model.KeyRunTimeLimit, model.KeyRunUser,
			model.KeyDeployedListed, model.KeyDeployedUnread, model.KeyDeployedScript, model.KeyDeployedCommit, model.KeyDeployedTime, model.KeyDeployedArgument, model.KeyDeployedSender,
			model.KeyDeployedTransaction, model.KeyDeployedOutcome, model.KeyDeployedAddress, model.KeyDeployedOwner, model.KeyDeployedAdmin,
			model.KeyDeployedImplementation, model.KeyDeployedGrant, model.KeyDeployedRevoke:
			// how the program is run, or what else the file states: nothing that says which function it starts
		}
	}
}

// add adds the word at key of the command: an element of its list (command[0]), or the line itself (command).
func (c *startCommand) add(key string, w startWord) {
	if !c.stated {
		c.stated, c.at = true, w.at
	}
	if _, _, element := strings.Cut(key, "["); element {
		c.list = true
		c.words = append(c.words, w)
		return
	}
	if !w.exact {
		return
	}
	// The line is read as run in a directory of a name no line says, so that one it changes to is told from it.
	const from = "/a/b/c/d"
	cs, _, all := shellline.Commands(w.text, from)
	cs = slices.DeleteFunc(cs, func(c shellline.Command) bool { return c.Within }) // they give the program its words
	if !all || len(cs) != 1 || len(cs[0].Words) == 0 {
		return
	}
	switch rel, in := below(cs[0].Dir, from); {
	case in:
		c.dir = rel
	case cs[0].Dir == "", !path.IsAbs(cs[0].Dir), strings.HasPrefix(cs[0].Dir+"/", path.Dir(path.Dir(path.Dir(from)))+"/"):
		c.dir = unsaid
	default:
		c.dir = cs[0].Dir
	}
	for _, s := range cs[0].Sets {
		name, value, _ := strings.Cut(s.Text, "=")
		if !s.Exact {
			value = unsaid
		}
		c.sets = append(c.sets, name+"="+value)
	}
	words := cs[0].Words
	if len(words) > 1 && words[0].Exact && words[0].Text == "exec" { // the shell becomes the program
		words = words[1:]
	}
	for _, x := range words {
		c.words = append(c.words, startWord{text: x.Text, exact: x.Exact, at: w.at})
	}
}

// sets records that the steps of the scope run with variable name set to value.
func (sc *startScope) sets(name, value string) {
	if sc.env == nil {
		sc.env = map[string]string{}
	}
	sc.env[name] = value
	delete(sc.given, name)
}

// gives is the value row i of data file f, which sets the variable key to one whoever builds may change, has unless they do:
// an argument's own default, or the one stated before the first stage, or what a value made of such holds; nil where there is
// none, and for an argument of the name of a variable set before, which counts.
func (sc *startScope) gives(f *model.FileFragment, i int, key, text string, first map[string]string) *startGiven {
	d := &f.Data
	if d.Cell[i] == model.CellBuildArg {
		_, set := sc.env[key]
		_, given := sc.given[key]
		if set && !given {
			return nil
		}
		if d.Value[i] == model.ValueLiteral {
			return &startGiven{value: text}
		}
		if v, ok := first[key]; ok && d.Value[i] == model.ValueNone {
			return &startGiven{value: v}
		}
	}
	if d.Value[i] == model.ValueRef && d.Refs[i].N == 1 {
		text = "$" + f.Strings.At(f.DataRefs.Name[d.Refs[i].Off])
	} else if d.Value[i] != model.ValueInterpolated {
		return nil
	}
	v, _, ok := expanded(text, sc.env, sc.given)
	if !ok {
		return nil
	}
	return &startGiven{value: v, kept: d.Cell[i] == model.CellEnv}
}

// ofMake reports that row i of data file f is a makefile's own.
func ofMake(f *model.FileFragment, i int) bool {
	d := &f.Data
	return d.Role[i].OfMake() || d.Cell[i] == model.CellMake || d.Role[i] == model.KeyImportsAll && f.DataRefs.Cell[d.Refs[i].Off] == model.CellMake
}

// makeRow reads row i of data file f, at path p, a makefile's: w is its value.
func (x *startFiles) makeRow(f *startRows, p string, i int, key string, w startWord) {
	d := &f.Data
	m := x.makes[p]
	if m == nil {
		m = &makeFile{scopes: map[uint32]int{}}
		x.makes[p] = m
	}
	scope := d.Scope[i]
	switch role := d.Role[i]; {
	case role == model.KeyImportsAll:
		word, names, _ := strings.Cut(strings.ReplaceAll(w.text, "\t", " "), " ")
		optional, includes := makeIncludes[word]
		if !includes || d.Value[i] == model.ValueOpen { // below a conditional
			m.unread = append(m.unread, w.at)
			return
		}
		m.includes = append(m.includes, makeInclude{names: names, optional: optional, at: w.at})
	case role == model.KeyTarget:
		m.scopes[scope] = len(m.targets)
		m.targets = append(m.targets, makeTarget{name: key, when: d.Value[i] == model.ValueOpen, at: w.at,
			double: f.Strings.At(d.Path[i]) != key})
	case role == model.KeyNeeds:
		t := &m.targets[m.scopes[scope]]
		t.needs = append(t.needs, key)
	case role == model.KeyRecipe:
		t := &m.targets[m.scopes[scope]]
		t.recipe = append(t.recipe, makeLine{text: w.text, when: !w.exact, at: w.at})
	case role == model.KeySets && scope != 0:
		op, as, _ := strings.Cut(strings.TrimPrefix(f.Strings.At(d.Path[i]), key+" "), " ")
		t := &m.targets[m.scopes[scope]]
		t.variables, t.own = true, append(t.own, makeVariable{name: key, op: op, as: as, value: w.text, when: !w.exact || t.when, at: w.at})
	case role == model.KeySets:
		op, as, _ := strings.Cut(strings.TrimPrefix(f.Strings.At(d.Path[i]), key+" "), " ")
		switch op {
		case "prefix":
			m.prefix = true
			return
		case "if":
			m.conditions = append(m.conditions, makeLine{text: w.text, at: w.at})
			return
		case "export", "unexport":
			m.exports = append(m.exports, makeExport{name: key, not: op != "export", when: !w.exact})
			return
		}
		m.variables = append(m.variables, makeVariable{name: key, op: op, as: as, value: w.text, when: !w.exact, at: w.at})
	}
}

// startImport is a file of variables a scope takes whole: its path as written, "" for something that is no file.
type startImport struct {
	name string
	at   startPlace
}

// addVariable reads row i of data file f, at path p, a variable the file sets.
func (x *startFiles) addVariable(f *startRows, p string, i int) {
	d := &f.Data
	if x.sets[p] == nil {
		x.sets[p] = map[string]string{}
	}
	value := unsaid
	if d.Value[i] == model.ValueLiteral {
		value = f.text[i]
	}
	x.sets[p][f.Strings.At(d.Key[i])] = value
}

// addModules reads the scripts of the packages' manifests, what their configurations compile where and what their package
// managers are told.
func (x *startFiles) addModules(m *store.ManifestRecord, cut startCut) {
	str := func(ix model.StrIx) string {
		if ix == model.NoStr {
			return ""
		}
		return m.Strings.At(ix)
	}
	for i, k := range m.Modules.Kind {
		if p := str(m.Modules.Manifest[i]); k == model.ModuleRepository && p != "" {
			x.manifests[p] = &startManifest{name: str(m.Modules.Name[i]), scripts: map[string]startScript{}, open: m.Modules.Compl[i] == model.CompletenessOpen}
		}
	}
	s, o := &m.Scripts, &m.Outputs
	for i, row := range s.Module {
		p := str(m.Modules.Manifest[row])
		x.manifests[p].scripts[str(s.Name[i])] = startScript{text: cut.command(str(s.Text[i])), at: startPlace{path: p, line: s.Line[i]}}
	}
	for i, file := range m.Settings.File {
		p, name := str(file), str(m.Settings.Name[i])
		if x.settings[p] == nil {
			x.settings[p] = map[string]string{}
		}
		x.settings[p][name] = str(m.Settings.Value[i])
		x.settingLines[[2]string{p, name}] = m.Settings.Line[i]
	}
	for i := range o.Config {
		c := str(o.Config[i])
		x.outputs[c] = append(x.outputs[c], startOutput{dir: str(o.Dir[i]), source: str(o.Source[i]), ext: str(o.Ext[i]), sourceExt: str(o.SourceExt[i])})
	}
}
