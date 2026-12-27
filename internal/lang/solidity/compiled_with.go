package solidity

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// buildRows writes what project pr's files state of how it is compiled and tested, per profile: the settings, and
// which compiler and set of settings each source file is compiled with. from is its module row.
func (p *plan) buildRows(f *model.ModuleFacts, str func(string) model.StrIx, from uint32, pr *project, im *importFold) {
	first := map[string]string{} // what decides how a profile's files are compiled → the first profile it is of
	for _, bp := range pr.build {
		w := settingWriter{b: &f.Build, str: str, module: from, profile: str(bp.name), further: model.NoStr}
		if bp.bad {
			for _, s := range foundrySettings {
				w.row(s, "", model.NoStr, 0, false, model.ReasonConfiguration)
			}
		} else {
			w.settings(bp)
		}
		p.compiledRows(&f.Compiled, str, from, pr, bp, im, first)
	}
}

// foundrySettings are the settings a profile of foundry.toml has.
var foundrySettings = []model.BuildSetting{model.BuildSettingCompiler, model.BuildSettingTarget, model.BuildSettingPipeline,
	model.BuildSettingOptimizer, model.BuildSettingOptimizerRuns, model.BuildSettingRunsCommands, model.BuildSettingFuzzRuns,
	model.BuildSettingInvariantRuns, model.BuildSettingInvariantDepth}

// settingWriter writes the rows of BuildSettings of one profile.
type settingWriter struct {
	b                *model.BuildSettings
	str              func(string) model.StrIx
	module           uint32
	profile, further model.StrIx
}

func (w *settingWriter) row(s model.BuildSetting, value string, file model.StrIx, line uint32, unstated bool, why model.Reason) {
	b := w.b
	compl := model.CompletenessExact
	if why != model.ReasonInvalid {
		compl = model.CompletenessOpen
	}
	b.Module, b.Profile, b.Additional = append(b.Module, w.module), append(b.Profile, w.profile), append(b.Additional, w.further)
	b.Setting, b.Value, b.Default = append(b.Setting, s), append(b.Value, w.str(value)), append(b.Default, uint8(boolInt(unstated)))
	b.File, b.Line = append(b.File, file), append(b.Line, line)
	b.Compl, b.Reason = append(b.Compl, compl), append(b.Reason, why)
}

// at writes the row of setting s from the value v states, whose text is value; read false: it has the wrong shape.
func (w *settingWriter) at(s model.BuildSetting, v stated, value string, read bool) {
	if !read {
		w.row(s, "", w.str(v.file), v.line, false, model.ReasonConfiguration)
		return
	}
	w.row(s, value, w.str(v.file), v.line, false, model.ReasonInvalid)
}

// altered writes the row that says key, stated at that line and not modelled, changes what setting s means: what its
// other row says does not settle it.
func (w *settingWriter) altered(s model.BuildSetting, key, file string, line uint32) {
	w.row(s, key, w.str(file), line, false, model.ReasonNotBuilt)
}

// derived writes the row of setting s, which no file states, from the value v states of another.
func (w *settingWriter) derived(s model.BuildSetting, v stated, value string) {
	w.row(s, value, w.str(v.file), v.line, true, model.ReasonInvalid)
}

// settings writes the profile's settings, each stated or forge's default, then those its further sets change.
func (w *settingWriter) settings(bp *buildProfile) {
	w.further = model.NoStr
	compiler, exact, has := bp.pinned()
	switch v := bp.values["solc"]; {
	case !has: // each file's pragmas choose
		w.row(model.BuildSettingCompiler, "", model.NoStr, 0, true, model.ReasonInvalid)
	case exact:
		w.at(model.BuildSettingCompiler, v, versionText(compiler), true)
	default:
		s, ok := v.v.(string)
		why := model.ReasonHostDependent // a program of the machine: which version it is, the files do not say
		if !ok {
			why = model.ReasonConfiguration
		}
		w.row(model.BuildSettingCompiler, s, w.str(v.file), v.line, false, why)
	}
	w.generated(bp.values, !exact || !compiler.less(irSetting), bp.lowered)
	for _, s := range []struct {
		setting model.BuildSetting
		key     string
		def     int
	}{{model.BuildSettingFuzzRuns, "fuzz.runs", defaultFuzzRuns}, {model.BuildSettingInvariantRuns, "invariant.runs", defaultInvariantRuns},
		{model.BuildSettingInvariantDepth, "invariant.depth", defaultInvariantDepth}} {
		if v, has := bp.values[s.key]; has {
			n, ok := count(v.v)
			w.at(s.setting, v, strconv.Itoa(n), ok && (n > 0 || s.setting != model.BuildSettingFuzzRuns)) // forge refuses 0 fuzz runs
		} else {
			w.row(s.setting, strconv.Itoa(s.def), model.NoStr, 0, true, model.ReasonInvalid)
		}
	}
	if v, has := bp.values["ffi"]; has {
		b, ok := v.v.(bool)
		w.at(model.BuildSettingRunsCommands, v, strconv.FormatBool(b), ok)
	} else {
		w.row(model.BuildSettingRunsCommands, "false", model.NoStr, 0, true, model.ReasonInvalid)
	}
	for _, k := range alteringKeys {
		if v, has := bp.values[k.key]; has && k.alters(v.v) {
			w.altered(k.setting, k.key, v.file, v.line)
		}
	}
	for _, x := range bp.further {
		w.further = w.str(x.name)
		w.generated(x.values, !exact || !compiler.less(irSetting), func(t int) int { return t })
	}
}

// generated writes the settings that decide how code is generated: of the main set (further NoStr) every one, stated
// or default; of a further set those it states. takesIR false: the compiler is older than the setting, which forge
// then leaves out; lowered is the machine version forge takes for the one stated.
func (w *settingWriter) generated(values map[string]stated, takesIR bool, lowered func(int) int) {
	main := w.further == model.NoStr
	pipeline := func(ir bool) string {
		if ir && takesIR {
			return "ir"
		}
		return "legacy"
	}
	ir, hasIR := values["via_ir"]
	ssa, hasSSA := values["via_ssa_cfg"]
	on, ok := ir.v.(bool)
	switch through, isBool := ssa.v.(bool); {
	case main && hasSSA && (through || !isBool): // it takes the code through the representation whatever via_ir says
		w.at(model.BuildSettingPipeline, ssa, pipeline(through), isBool)
	case hasIR:
		w.at(model.BuildSettingPipeline, ir, pipeline(on), ok)
	case main:
		w.row(model.BuildSettingPipeline, "legacy", model.NoStr, 0, true, model.ReasonInvalid)
	}
	if v, has := values["evm_version"]; has {
		s, _ := v.v.(string)
		m := machineVersion(s)
		if main {
			m = mainMachine(s)
		}
		if m >= 0 {
			s = machineVersions[lowered(m)].name
		}
		w.at(model.BuildSettingTarget, v, s, m >= 0)
	} else if main {
		w.row(model.BuildSettingTarget, machineVersions[lowered(machineVersion(defaultTarget))].name, model.NoStr, 0, true, model.ReasonInvalid)
	}
	runs, hasRuns := values["optimizer_runs"]
	n, counted := count(runs.v)
	switch v, has := values["optimizer"]; {
	case has:
		b, ok := v.v.(bool)
		w.at(model.BuildSettingOptimizer, v, strconv.FormatBool(b), ok)
	case hasRuns && !counted:
		w.at(model.BuildSettingOptimizer, runs, "", false)
	case hasRuns && (main || n > 0): // the number of runs alone decides it
		w.derived(model.BuildSettingOptimizer, runs, strconv.FormatBool(n > 0))
	case main:
		w.row(model.BuildSettingOptimizer, "false", model.NoStr, 0, true, model.ReasonInvalid)
	}
	if hasRuns {
		w.at(model.BuildSettingOptimizerRuns, runs, strconv.Itoa(n), counted)
	} else if main {
		w.row(model.BuildSettingOptimizerRuns, strconv.Itoa(defaultOptimizerRuns), model.NoStr, 0, true, model.ReasonInvalid)
	}
}

// inputDirs are the directories whose Solidity files profile bp compiles for themselves: its sources, tests and
// scripts. The other files are compiled where one of these imports them. ok false: one is of the wrong shape.
func (p *plan) inputDirs(pr *project, bp *buildProfile) (dirs []string, ok bool) {
	src := "src"
	if !p.hasFilesUnder(joinPath(pr.root, "src")) && p.hasFilesUnder(joinPath(pr.root, "contracts")) {
		src = "contracts"
	}
	dirs = []string{src, "test", "script"}
	for i, key := range []string{"src", "test", "script"} {
		if v, has := bp.values[key]; has {
			s, is := v.v.(string)
			if !is {
				return dirs, false
			}
			dirs[i] = path.Clean(s)
		}
	}
	return dirs, true
}

// inputs are the files of project pr below dirs, by path.
func (p *plan) inputs(im *importFold, pr *project, dirs []string) []int {
	var out []int
	for _, i := range im.files[pr] {
		for _, d := range dirs {
			if d == "." || under(p.files[i].Path, joinPath(pr.root, d)) {
				out = append(out, i)
				break
			}
		}
	}
	return out
}

// compiledRows writes the files profile bp compiles, each with the compiler and the sets of settings it is compiled
// with. forge compiles an input by the first set (the main one, then the further ones by name) that keeps the
// restrictions of it and of everything it imports, with a compiler all their pragmas admit. A profile that states
// nothing else of this than one of first has one row that names it.
func (p *plan) compiledRows(c *model.CompiledWith, str func(string) model.StrIx, from uint32, pr *project, bp *buildProfile, im *importFold, first map[string]string) {
	w := compiledWriter{c: c, str: str, module: from, profile: str(bp.name), as: model.NoStr}
	dirs, ok := p.inputDirs(pr, bp)
	if !ok || bp.bad {
		w.unknown(p, p.inputs(im, pr, dirs))
		return
	}
	mainSet, mainOK := bp.generation()
	sets := []generation{mainSet}
	w.sets = []compiledSet{{target: mainSet.target}}
	why := model.ReasonInvalid
	if !mainOK || bp.name != "default" && bp.importsOtherwise(pr.build[0]) {
		why = model.ReasonConfiguration // a setting of the wrong shape, or imports that lead elsewhere than the index follows them
	}
	for _, x := range bp.further {
		g := mainSet
		g.apply(x.values, true) // it reads: readFurther
		sets, w.sets = append(sets, g), append(w.sets, compiledSet{x.name, g.target})
	}
	searched := bp.searches()
	key := fmt.Sprintf("%q %v %v %v %q %v", dirs, mainSet.target, bp.values["solc"].v, why, bp.values["skip"].v, searched)
	if len(bp.limits) > 0 { // which set a file has: without restrictions it is the main one, whatever else the sets state
		key += fmt.Sprintf(" %v %q %q", sets, w.sets, bp.limited)
	}
	if as, ok := first[key]; ok {
		w.as = str(as)
		w.row("", "", "", "", model.ReasonInvalid)
		return
	}
	first[key] = bp.name
	own := im
	if len(bp.limits) > 0 {
		own = p.restricted(im, pr, bp, sets)
	}
	inputs := p.inputs(im, pr, dirs)
	all, stops, taken := importFacts{admit: []span{everything}}, false, inputs[:0:0]
	for _, i := range inputs {
		stops = stops || own.units[p.unitOf[i]].stops // a file left out too
		rel := relTo(p.files[i].Path, pr.root)
		if !slices.ContainsFunc(bp.skip, func(f filePattern) bool { return f.matches(rel) }) {
			taken = append(taken, i)
			all.join(&own.units[p.unitOf[i]])
		}
	}
	if stops { // forge compiles nothing
		w.unknown(p, inputs)
		return
	}
	w.write(p, taken, func(input int) (compilation, model.Reason) {
		at := &own.units[p.unitOf[input]]
		set, open := 0, model.ReasonInvalid
		if len(bp.limits) > 0 {
			set, open = chooseSet(at.keeps)
			if open == model.ReasonInvalid && at.lacks {
				open = model.ReasonMissingDependency // the file missing may be restricted
			}
		}
		if open == model.ReasonInvalid && at.lacks && searched {
			open = model.ReasonConfiguration // the compiler may find the file missing, and compile it too
		}
		v, known, vwhy := bp.compilerOf(at, &all)
		return compilation{set, v, known}, firstReason(open, vwhy, why)
	})
}

// importFold is what a file is compiled by of everything it imports, per component of the import graph: each
// component's own files with what the components it imports have, in one pass (plan.units is in dependency order).
type importFold struct {
	units []importFacts
	files map[*project][]int // each project's own source files, by path
}

// importFacts are of a component's files and everything they import.
type importFacts struct {
	admit     []span // the compiler versions their pragmas (and restrictions) admit
	unread    bool   // a pragma does not read
	partly    bool   // forge does not read all that a file's pragmas ask: more than one, alternatives (||), a range a - b
	stops     bool   // a restriction of them stops the build
	lacks     bool   // an import leads to no file of the checkout
	otherwise bool   // an import was followed by a rule of a configuration (a remapping, a library directory)
	keeps     []kept // per set of settings, whether it keeps their restrictions; nil: they have none
}

// kept is whether a set of settings keeps restrictions; ordered, the greater one holds of several together.
type kept uint8

const (
	keptYes     kept = iota
	keptUnknown      // they ask for a machine version, and no file states the set's: its default is the installed release's
	keptNo
)

func (a *importFacts) join(b *importFacts) {
	a.admit = intersect(a.admit, b.admit)
	a.unread, a.partly, a.stops = a.unread || b.unread, a.partly || b.partly, a.stops || b.stops
	a.lacks, a.otherwise = a.lacks || b.lacks, a.otherwise || b.otherwise
	a.keep(b.keeps)
}

func (a *importFacts) keep(b []kept) {
	if a.keeps == nil {
		a.keeps = slices.Clone(b)
		return
	}
	for i, k := range b {
		a.keeps[i] = max(a.keeps[i], k)
	}
}

// admitted narrows the versions to those range r admits.
func (a *importFacts) admitted(r string) {
	alts, err := parseRange(r)
	if err != nil {
		a.unread = true
		return
	}
	a.admit = intersect(a.admit, alts)
}

// foldImports folds, over the import graph, what own adds of each file to what from has of its component (nil: nothing).
func (p *plan) foldImports(from []importFacts, own func(file int, to *importFacts)) []importFacts {
	out := make([]importFacts, len(p.units))
	for i, u := range p.units {
		at := &out[i]
		at.admit = []span{everything}
		if from != nil {
			*at = from[i]
		}
		for _, f := range u.files {
			own(f, at)
		}
		for _, d := range u.deps {
			at.join(&out[d])
		}
	}
	return out
}

// importFacts are the facts every project's rows are made from.
func (p *plan) importFacts() *importFold {
	im := &importFold{files: map[*project][]int{}}
	for _, i := range p.sources() {
		if p.headers[i].ABI == nil {
			pr := p.nearestProject(dirOf(p.files[i].Path))
			im.files[pr] = append(im.files[pr], i)
		}
	}
	im.units = p.foldImports(nil, func(f int, to *importFacts) {
		for _, g := range append([]int{f}, p.outside([]int{f})...) { // a held library's file is compiled with it
			if p.stubOf[g] != nil && p.stubOf[g].from == nil || p.headers[g] == nil {
				continue // a stub states no pragma: its importer lacks the file (below)
			}
			read := false
			for _, pg := range p.headers[g].Pragmas {
				if pg.Key == "solidity" {
					to.admitted(pg.Value)
					to.partly = to.partly || read || strings.Contains(pg.Value, "||") || strings.Contains(pg.Value, " - ")
					read = true
				}
			}
			for _, o := range p.outcomes[g] {
				to.lacks = to.lacks || o.file < 0 || p.stubOf[o.file] != nil && p.stubOf[o.file].from == nil || p.headers[o.file] == nil
				to.otherwise = to.otherwise || o.via != viaRelative && o.via != viaNodeModules
			}
		}
	})
	return im
}

// restricted are the facts of im with what profile bp's restrictions add: the versions they admit, and which of sets
// keep them.
func (p *plan) restricted(im *importFold, pr *project, bp *buildProfile, sets []generation) *importFold {
	of := bp.restrictions()
	return &importFold{units: p.foldImports(im.units, func(f int, to *importFacts) {
		r := of(relTo(p.files[f].Path, pr.root))
		if r == nil {
			return
		}
		to.stops = to.stops || r.stops
		if r.versions != "" {
			to.admitted(r.versions)
		}
		keeps := make([]kept, len(sets))
		for i, g := range sets {
			if yes, known := r.satisfies(g); !known {
				keeps[i] = keptUnknown
			} else if !yes {
				keeps[i] = keptNo
			}
		}
		to.keep(keeps)
	})}
}

func firstReason(rs ...model.Reason) model.Reason {
	for _, r := range rs {
		if r != model.ReasonInvalid {
			return r
		}
	}
	return model.ReasonInvalid
}

// compiledSet is a set of settings: its name ("" for the main one) and its machine version, -1 when no file states one.
type compiledSet struct {
	name   string
	target int
}

// compiledWriter writes the rows of CompiledWith of one profile.
type compiledWriter struct {
	c       *model.CompiledWith
	str     func(string) model.StrIx
	module  uint32
	profile model.StrIx
	as      model.StrIx // CompiledWith.As
	sets    []compiledSet
}

func (w *compiledWriter) row(file, further, version, target string, why model.Reason) {
	c, compl := w.c, model.CompletenessExact
	if why != model.ReasonInvalid {
		compl = model.CompletenessOpen
	}
	c.Module, c.Profile, c.File = append(c.Module, w.module), append(c.Profile, w.profile), append(c.File, w.str(file))
	c.Additional, c.Version, c.Target = append(c.Additional, w.str(further)), append(c.Version, w.str(version)), append(c.Target, w.str(target))
	c.As, c.Compl, c.Reason = append(c.As, w.as), append(c.Compl, compl), append(c.Reason, why)
}

// unknown writes the files of inputs as compiled in a way the configuration does not let be known.
func (w *compiledWriter) unknown(p *plan, inputs []int) {
	for _, i := range inputs {
		w.row(p.files[i].Path, "", "", "", model.ReasonConfiguration)
	}
}

// write writes the files the inputs lead to by their imports. An input is compiled with everything it imports, as
// choose says: a file two inputs import may be compiled twice. A way that is not certain is a row beside the certain
// one it may turn out to be, as it may be another. The ways a component is compiled pass to those it
// imports, from the importers on (plan.units is in dependency order).
func (w *compiledWriter) write(p *plan, inputs []int, choose func(input int) (compilation, model.Reason)) {
	ways := make([]map[way]bool, len(p.units)) // component → how it is compiled
	add := func(u int, k way) {
		if ways[u] == nil {
			ways[u] = map[way]bool{}
		}
		ways[u][k] = true
	}
	for _, i := range inputs {
		k, open := choose(i)
		add(p.unitOf[i], way{k, open})
	}
	var files []int
	for u := len(p.units) - 1; u >= 0; u-- {
		if ways[u] == nil {
			continue
		}
		files = append(files, p.units[u].files...)
		for _, d := range p.units[u].deps {
			for k := range ways[u] {
				add(d, k)
			}
		}
	}
	slices.SortFunc(files, func(a, b int) int { return strings.Compare(p.files[a].Path, p.files[b].Path) })
	for _, i := range files {
		by := ways[p.unitOf[i]]
		ks := make([]way, 0, len(by))
		for k := range by {
			ks = append(ks, k)
		}
		slices.SortFunc(ks, way.compare)
		for _, k := range ks {
			version, target, t := "", "", w.sets[k.set].target
			if k.known {
				version = versionText(k.version)
				if t >= 0 {
					t = supported(t, k.version)
				}
			}
			if t >= 0 {
				target = machineVersions[t].name
			}
			w.row(p.files[i].Path, w.sets[k.set].name, version, target, k.open)
		}
	}
}

// compilation is how one input, and everything it imports, is compiled: the position of its set of settings, and the
// compiler's version where the files fix it.
type compilation struct {
	set     int
	version version
	known   bool
}

// way is a compilation with why it is not certain.
type way struct {
	compilation
	open model.Reason
}

func (a way) compare(b way) int {
	return cmp.Or(a.set-b.set, slices.Compare(a.version[:], b.version[:]), int(a.open)-int(b.open))
}

// chooseSet is the first set that keeps every restriction; keeps nil: there is none to keep. None does: forge stops
// the build (Configuration), and the main set is named. Whether one does may depend on a default of the installed forge.
func chooseSet(keeps []kept) (int, model.Reason) {
	for s, k := range keeps {
		switch k {
		case keptYes:
			return s, model.ReasonInvalid
		case keptUnknown:
			return s, model.ReasonHostDependent
		case keptNo:
		}
	}
	if keeps == nil {
		return 0, model.ReasonInvalid
	}
	return 0, model.ReasonConfiguration
}

// compilerOf is the version of the compiler an input is compiled with, at being of it and everything it imports: the
// one solc names, which every pragma among them must admit (forge stops otherwise). With none named, the one version the
// pragmas and restrictions of all the profile's files admit together, which forge takes for every file, or the one
// at's admit when it is a single one: of several it takes the newest the machine has.
func (bp *buildProfile) compilerOf(at, all *importFacts) (v version, known bool, why model.Reason) {
	if at.unread || len(at.admit) == 0 {
		return v, false, model.ReasonConfiguration
	}
	if named, exact, has := bp.pinned(); has {
		if !exact {
			return v, false, model.ReasonHostDependent
		}
		if !admits(at.admit, named) {
			return v, false, model.ReasonConfiguration
		}
		return named, true, model.ReasonInvalid
	}
	if at.partly { // it takes the newest that what it reads admits, and the compiler may then refuse the file
		return v, false, model.ReasonHostDependent
	}
	if one, ok := single(all.admit); ok && !all.unread && !all.partly {
		return one, true, model.ReasonInvalid
	}
	if one, ok := single(at.admit); ok {
		return one, true, model.ReasonInvalid
	}
	return v, false, model.ReasonUnpinned
}

// single is the only version of set.
func single(set []span) (version, bool) {
	if len(set) != 1 || set[0].open || set[0].hi != bump(set[0].lo, 3) {
		return version{}, false
	}
	return set[0].lo, true
}

func admits(set []span, v version) bool {
	return len(intersect(set, []span{{lo: v, hi: bump(v, 3)}})) > 0
}

// importsOtherwise reports that the profile states where imports lead otherwise than the default profile, by which
// the index follows them (readFoundry).
func (bp *buildProfile) importsOtherwise(def *buildProfile) bool {
	for _, k := range []string{"libs", "remappings", "auto_detect_remappings"} {
		a, inOwn := bp.values[k]
		b, inDefault := def.values[k]
		if inOwn != inDefault || fmt.Sprint(a.v) != fmt.Sprint(b.v) {
			return true
		}
	}
	return false
}
