package link

import (
	"cmp"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/buildstep"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/featureset"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/shellline"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// startModules are the repository's modules and the programs they make, by row of the manifest's Modules.
type startModules struct {
	manifest []string // the module's manifest, "" for a dependency
	name     []string
	at       map[string]uint32            // the row of each manifest
	programs map[uint32][]madeOf          // the programs of a module
	roots    map[uint32][]uint32          // the roots whose configurations a module is built with
	built    map[uint32][]uint32          // per root: the modules in it
	other    map[otherwise][]startPlace   // the places that may change what a module's rows say
	links    *featureset.Links            // what turns their features on
	asked    map[string]*featureset.Build // the build a command asks for
	sets     map[string]*featureSet       // what programs are built from, by its rows
	setsOf   map[setOf]*featureSet
	settings map[string]map[string][]string // what a manifest or a file of settings states (model.ManagerSettings), by its path and the setting's name; "" for a file read to its end
}

// madeOf is one program of a module; file is "" where its source is not known.
type madeOf struct {
	name, file string
	features   []string
	example    bool
}

// otherwise names the builds of a module with a configuration of a root.
type otherwise struct {
	module, root uint32
	profile      string
}

// readStartModules reads them.
func readStartModules(m *store.ManifestRecord) *startModules {
	str := func(ix model.StrIx) string {
		if ix == model.NoStr {
			return ""
		}
		return m.Strings.At(ix)
	}
	x := &startModules{at: map[string]uint32{}, programs: map[uint32][]madeOf{}, roots: map[uint32][]uint32{}, built: map[uint32][]uint32{}, other: map[otherwise][]startPlace{},
		settings: map[string]map[string][]string{}, links: featureset.Read(&m.Features, str), asked: map[string]*featureset.Build{}, sets: map[string]*featureSet{}, setsOf: map[setOf]*featureSet{}}
	for i, k := range m.Modules.Kind {
		p := ""
		if k == model.ModuleRepository {
			if p = str(m.Modules.Manifest[i]); p != "" {
				x.at[p] = uint32(i)
			}
		}
		x.manifest, x.name = append(x.manifest, p), append(x.name, str(m.Modules.Name[i]))
	}
	for i, row := range m.Programs.Module {
		p := madeOf{name: str(m.Programs.Name[i]), file: str(m.Programs.File[i]), example: m.Programs.Example[i] != 0}
		if f := str(m.Programs.Features[i]); f != "" {
			p.features = strings.Split(f, ",")
		}
		x.programs[row] = append(x.programs[row], p)
	}
	for i, file := range m.Settings.File {
		p, name := str(file), str(m.Settings.Name[i])
		if x.settings[p] == nil {
			x.settings[p] = map[string][]string{}
		}
		x.settings[p][name] = append(x.settings[p][name], str(m.Settings.Value[i]))
	}
	t := &m.Packages
	for i, row := range t.Module {
		if !slices.Contains(x.roots[row], t.Root[i]) {
			x.roots[row] = append(x.roots[row], t.Root[i])
		}
		if t.Reason[i] == model.ReasonNotBuilt && t.Host[i] == 0 && t.Unit[i] == model.NoStr {
			k := otherwise{row, t.Root[i], str(t.Profile[i])}
			x.other[k] = append(x.other[k], startPlace{path: str(t.File[i]), line: t.Line[i]})
		}
	}
	for _, row := range slices.Sorted(maps.Keys(x.roots)) {
		if r, ok := x.root(row); ok {
			x.built[r] = append(x.built[r], row)
		}
	}
	return x
}

// root is the root a module is built in when its own directory is: the nearest at or above it, else the only one. A module
// others depend on has rows of their roots too.
func (x *startModules) root(module uint32) (root uint32, ok bool) {
	depth := -1
	for _, r := range x.roots[module] {
		dir := path.Dir(x.manifest[r])
		if _, in := below(path.Dir(x.manifest[module]), dir); (in || dir == ".") && len(dir) > depth {
			root, ok, depth = r, true, len(dir)
		}
	}
	if !ok && len(x.roots[module]) == 1 {
		return x.roots[module][0], true
	}
	return root, ok
}

// startBuild is the build that made a program: the command, the module, its root and the configuration. changed says that
// something states more of its settings than the module's rows hold; gaps are why it may be another.
type startBuild struct {
	at           startPlace
	module, root uint32
	profile      string
	changed      bool
	argument     bool        // a build argument's default says which configuration
	set          *featureSet // nil where it is not known
	gaps         []startGap
}

// startMade is a program a build writes: the path of its source there, and the build. With open what it is made of is not
// known: why.
type startMade struct {
	name   string
	source string
	build  *startBuild
	open   string
}

// startGiven are the values the files give variables that whoever builds may give others: a build argument's default, and what
// is set from one. kept says that the stages that start from this one have it too.
type startGiven struct {
	value string
	kept  bool
}

// word is w with its variables replaced; ok is false where the files do not say one, and where a run of the script
// it is in may be taken for one with another value (told). argument says that a default was taken.
func (r *scripter) word(w catalog.CommandWord) (text string, argument, ok bool) {
	if w.Exact {
		return w.Text, false, true
	}
	for name := range r.env {
		if refers(w.Text, name) && !r.told(name) {
			return "", false, false
		}
	}
	return expanded(w.Text, r.env, r.given)
}

// expanded is a text with the variables it names replaced: by the value set, else by the one given.
func expanded(text string, env map[string]string, given map[string]startGiven) (out string, argument, ok bool) {
	out, ok = shellline.Expand(text, func(name string) (string, bool, bool) {
		value, set := env[name]
		if set && !shellline.Varies(value) {
			return value, true, true
		}
		if g, is := given[name]; is {
			argument = true
			return g.value, true, true
		}
		argument = argument || !set // the image may set one the files do not
		return "", set, !set
	})
	return out, argument, ok
}

// builds follows call c of tool, started in directory dir, which builds programs of modules: what it writes is a step, and
// one it runs a load. It reports false where which files those are is not known.
func (r *scripter) builds(c *catalog.BuildCall, tool, dir string, perhaps bool, via []startPlace) bool {
	f, m := c.Form, r.files.modules
	at := r.place(via)
	if dir == "" || m == nil {
		return false
	}
	if c.From != "" { // the settings are read where the module is
		if dir = shellline.Join(dir, c.From); dir == "" || shellline.Varies(dir) {
			return false
		}
	}
	home, w := r.fileAbove(dir, f.File)
	if c.Manifest != "" {
		p := shellline.Join(dir, c.Manifest)
		home, w = path.Dir(p), r.find(p, false)
	}
	module, held := m.at[w.source]
	if !w.found || !w.file || !held {
		return false
	}
	root, single := module, false
	if len(m.roots[module]) > 0 {
		single = true
		var ok bool
		if root, ok = m.root(module); !ok {
			return false
		}
	}
	// The rows name files of the checkout; here each stands where it does relative to the manifest.
	from := path.Dir(w.source)
	here := func(p string) string {
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return ""
		}
		return path.Join(home, filepath.ToSlash(rel))
	}
	rootDir := here(path.Dir(m.manifest[root]))
	if root != module {
		if top := r.find(path.Join(rootDir, f.File), false); !top.found || top.source != m.manifest[root] {
			return false
		}
	}
	profile, argument, ok := r.word(c.Profile)
	if !ok || profile == "" {
		return false
	}
	base := startBuild{at: at, root: root, profile: profile, argument: argument}
	base.gaps = append(base.gaps, w.doubts...)
	gap := func(why model.Reason, read string) { base.gaps = append(base.gaps, startGap{why, at, read}) }
	if argument {
		gap(model.ReasonUnexpandedMacro, "the configuration: "+profile+" is what "+c.Profile.Text+" is unless who builds gives another")
	}
	r.settings(c, &base, gap)
	configs := r.configs(f, dir)
	var sources []string
	for _, s := range configs {
		switch {
		case s.source == "":
			gap(s.gap.why, "what the settings at "+s.path+" say: "+s.gap.read)
		case s.says == nil:
			base.changed = true
			gap(model.ReasonConfiguration, "what "+s.source+" says of the configuration "+profile+": it is not read")
		}
		sources = append(sources, s.source)
	}
	to := r.where(c, dir, rootDir, configs)
	if to.unsaid != "" && len(c.Work.From) == 0 && !c.Work.Runs {
		r.steps = append(r.steps, startStep{perhaps: true, open: true, key: buildstep.AnyFile, at: r.at, via: via, said: to.unsaid})
		return true
	}

	modules, sure := r.modulesOf(c, module, root, single)
	if !sure {
		return false
	}
	turned, whole := r.features(c, module, root, modules, gap)
	makes := map[string]startMade{}
	var only []startMade // what it runs, when that is one
	for _, row := range modules {
		b := base
		b.module, b.gaps = row, slices.Clone(base.gaps)
		for _, o := range m.other[otherwise{row, root, profile}] {
			if path.Base(o.path) == f.File || slices.Contains(sources, o.path) {
				b.changed = true
				b.gaps = append(b.gaps, startGap{model.ReasonConfiguration, at, "whether the setting at " + o.path + " changes what the configuration " + profile + " says"})
			}
		}
		for _, p := range m.programs[row] {
			is, known := asked(c, &p)
			if !known {
				return false
			}
			if !is {
				continue
			}
			own := b
			if whole {
				own.set = m.set(turned, row, p.example)
			}
			if miss := notOn(turned, &p, row); miss != "" {
				own.gaps = append(slices.Clone(b.gaps), startGap{model.ReasonConfiguration, at, "whether " + p.name + " is built: it asks for the feature " + miss})
			}
			made := startMade{name: p.name, build: &own}
			if p.file == "" {
				made.open = "what " + p.name + " is made from: the manifest names a file the index does not hold"
			} else {
				made.source = here(p.file)
			}
			only = append(only, made)
			var dirs []string
			if to.unsaid == "" {
				dirs = append(dirs, path.Join(to.into, c.DirOf(profile, to.machine)))
				if p.example {
					dirs[0] = path.Join(dirs[0], f.Samples)
				}
			}
			if len(c.Work.From) > 0 {
				for _, d := range r.installed(c, dir) {
					dirs = append(dirs, path.Join(d, f.Bin))
				}
			}
			for _, d := range dirs {
				key := path.Join(d, p.name)
				if was, twice := makes[key]; twice && was.source != made.source {
					makes[key] = startMade{build: &b, open: "which " + p.name + " is made: " + m.manifest[was.build.module] + " and " + m.manifest[row] + " each make one"}
					continue
				}
				makes[key] = made
			}
		}
	}
	if c.Work.Runs {
		var refused string
		if only, refused = r.programOf(c, tool, modules, only); refused != "" {
			r.gap(model.ReasonConfiguration, at, "which program it runs: "+refused)
			return true
		}
		if only[0].open != "" {
			r.gap(model.ReasonConfiguration, at, only[0].open)
			return true
		}
		way := r.find(only[0].source, false)
		if !way.found || !way.file {
			r.add(way.gap)
			return true
		}
		way.build = only[0].build
		r.loads = append(r.loads, startLoad{way: way, via: via, program: true})
		r.doubt(way.doubts)
	}
	if why := cmp.Or(to.unsaid, to.perhaps); why != "" { // before what it makes, so of a program that is not there
		r.steps = append(r.steps, startStep{perhaps: true, open: true, key: buildstep.AnyFile, at: r.at, via: via, said: why})
	}
	r.steps = append(r.steps, startStep{makes: true, perhaps: perhaps, key: to.into, at: r.at, via: via, made: makes})
	return true
}

// fileAbove is the nearest file of the name at or above directory dir, and the directory it is in.
func (r *scripter) fileAbove(dir, name string) (home string, w startWay) {
	w = startWay{none: true}
	for home = range upwards(dir) {
		if w = r.find(path.Join(home, name), false); !w.none {
			break
		}
	}
	return home, w
}

// firstOf is the value of the first of the variables names that is set; set is false where none is, and known where the files do
// not say its value.
func (r *scripter) firstOf(names []string) (value string, set, known bool) {
	for _, n := range names {
		v, is := r.env[n]
		if !is {
			continue
		}
		if shellline.Varies(v) {
			g, given := r.given[n]
			return g.value, true, given
		}
		if v != "" {
			return v, true, true
		}
	}
	return "", false, true
}

// buildSettings is a file of settings a build reads: its path in the image, and its source and what that says, nil where it
// was not read. With no source gap says why the file is not known.
type buildSettings struct {
	path, source string
	says         map[string][]string
	gap          startGap
}

// configs are the files of settings a tool of form f reads when it runs in directory dir, the one that wins first.
func (r *scripter) configs(f *catalog.BuildForm, dir string) (out []buildSettings) {
	seen := map[string]bool{}
	first := func(dir string, names []string) {
		for _, name := range names {
			p := path.Join(dir, name)
			w := r.find(p, true)
			if w.none || seen[p] {
				continue
			}
			seen[p] = true
			s := buildSettings{path: p, gap: w.gap}
			if w.found && w.file {
				s.source, s.says = w.source, r.files.modules.settings[w.source]
			}
			out = append(out, s)
			return
		}
	}
	for d := range upwards(dir) {
		first(d, f.Configs)
	}
	homes := f.Roots
	if home, set, known := r.firstOf(f.HomeEnv); set {
		if homes = nil; known {
			homes = []string{shellline.Join(dir, home)}
		}
	}
	for _, d := range homes {
		first(d, f.HomeConfigs)
	}
	return out
}

// buildPlace is the directory a build writes to and the machine it builds for, "" for the one it runs on. unsaid is why they are
// not known, and perhaps why they may be others.
type buildPlace struct{ into, machine, unsaid, perhaps string }

// where is the place call c writes to: what its flags say, else a variable, else the files of settings it reads.
func (r *scripter) where(c *catalog.BuildCall, dir, root string, configs []buildSettings) (to buildPlace) {
	f := c.Form
	const what = "where the command writes: "
	if len(c.Placed) > 0 {
		return buildPlace{unsaid: what + "its setting " + c.Placed[0].Text + " may say it"}
	}
	of := func(w catalog.CommandWord, names []string, setting string) (value, base string) {
		if w.Text != "" {
			text, _, known := r.word(w)
			if !known {
				to.unsaid = what + w.Text + " is not known"
			}
			return text, dir
		}
		value, set, known := r.firstOf(names)
		if !known {
			to.unsaid = what + "the value of " + strings.Join(names, " or ") + " is not known"
		}
		if set {
			return value, dir
		}
		at := ""
		for _, s := range configs {
			switch {
			case s.source == "":
				to.perhaps = what + s.path + ", which a command writes, may say it"
				continue
			case s.says == nil:
				to.unsaid = what + s.source + " may say it, and is not read"
				return "", ""
			}
			for _, v := range s.says[setting] {
				switch {
				case v == "":
					to.unsaid = what + s.source + " may say it, in a form that is not read"
				case value == "":
					value, base, at = v, path.Dir(path.Dir(s.path)), s.source
				case setting == f.MachineSetting && v != value: // lists are joined: a directory for each
					to.unsaid = what + at + " and " + s.source + " each name a machine"
				}
			}
		}
		return value, base
	}
	to.machine, _ = of(c.Machine, f.MachineEnv, f.MachineSetting)
	into, base := of(c.Into, f.IntoEnv, f.IntoSetting)
	if to.into = path.Join(root, f.Dir); into != "" {
		to.into = shellline.Join(base, into)
	}
	return to
}

// programOf is the one program call c runs of those that fit it, of the modules it builds; refused says why there is none.
func (r *scripter) programOf(c *catalog.BuildCall, tool string, modules []uint32, fit []startMade) (one []startMade, refused string) {
	m := r.files.modules
	names := func(of []startMade) string {
		var out []string
		for _, p := range of {
			out = append(out, p.name)
		}
		slices.Sort(out)
		return strings.Join(slices.Compact(out), ", ")
	}
	if len(fit) == 1 {
		return fit, ""
	}
	if len(fit) == 0 {
		return nil, "the packages the command builds have none it asks for"
	}
	choose := tool + " refuses to choose one of "
	if len(c.Programs)+len(c.Examples) > 0 {
		return nil, choose + names(fit) + ": more than one is of the name the command gives"
	}
	var stated []string
	for _, row := range modules {
		stated = append(stated, m.settings[m.manifest[row]][c.Form.ChosenSetting]...)
	}
	switch len(stated) {
	case 0:
		return nil, choose + names(fit) + ": the command names none, and no manifest states the one that is run then"
	case 1:
	default:
		return nil, choose + names(fit) + ": the command names none, and more than one manifest states the one that is run then"
	}
	for _, p := range fit {
		if p.name == stated[0] {
			one = append(one, p)
		}
	}
	switch len(one) {
	case 0:
		return nil, "a manifest states " + stated[0] + ", and no package the command builds makes it"
	case 1:
		return one, ""
	}
	return nil, choose + names(fit) + ": more than one package makes the " + stated[0] + " a manifest states"
}

// installed are the directories an install may put its programs below.
func (r *scripter) installed(c *catalog.BuildCall, dir string) []string {
	if c.Root.Text != "" {
		text, _, ok := r.word(c.Root)
		if at := shellline.Join(dir, text); ok && at != "" {
			return []string{at}
		}
		return nil
	}
	if value, set, known := r.firstOf(c.Form.RootEnv); set {
		if known {
			return []string{shellline.Join(dir, value)}
		}
		return nil
	}
	return c.Form.Roots
}

// settings records what the command and the variables it runs with state that may change what the rows of b's configuration
// say.
func (r *scripter) settings(c *catalog.BuildCall, b *startBuild, gap func(model.Reason, string)) {
	f := c.Form
	for _, w := range c.Changed {
		b.changed = true
		gap(model.ReasonConfiguration, "what the setting "+w.Text+" of the command changes of the configuration "+b.profile)
	}
	for _, name := range f.FlagsEnv {
		value, set := r.env[name]
		switch {
		case !set:
			continue
		case shellline.Varies(value):
			g, given := r.given[name]
			if value = g.value; given {
				gap(model.ReasonUnexpandedMacro, "whether the flags of "+name+" change what the configuration says: who builds may give others")
			} else {
				gap(model.ReasonUnexpandedMacro, "whether the flags of "+name+" change what the configuration says: they are not known")
			}
		}
		if f.May(value) {
			b.changed = true
			gap(model.ReasonConfiguration, "what the flags of "+name+" change of the configuration "+b.profile)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.env)) {
		if f.Sets(name, b.profile) {
			b.changed = true
			gap(model.ReasonConfiguration, "what the variable "+name+" changes of the configuration "+b.profile)
		}
	}
	if _, may := r.env[anySetName]; may {
		gap(model.ReasonUnexpandedMacro, "whether a variable the line sets before changes what the configuration says")
	}
}

// anySetName is the name envWith keeps for a command that may set any variable.
const anySetName = "$"

// modulesOf are the modules call c builds, of those of root: the ones it names, the one it runs in (own: the manifest found is a
// module's), those its root states for a command that names none, or all. known is false where a word that is not known may name one.
func (r *scripter) modulesOf(c *catalog.BuildCall, module, root uint32, own bool) (out []uint32, known bool) {
	m := r.files.modules
	names := func(ws []catalog.CommandWord) []catalog.CommandWord {
		out := make([]catalog.CommandWord, len(ws))
		for i, w := range ws {
			if text, _, ok := r.word(w); ok {
				w = catalog.CommandWord{Text: text, Exact: true}
			}
			w.Text, _, _ = strings.Cut(w.Text, "@") // its version
			out[i] = w
		}
		return out
	}
	in, not := names(c.Modules), names(c.Except)
	stated := m.settings[m.manifest[root]][c.Form.ModulesSetting]
	switch {
	case len(c.Work.From) > 0:
		return []uint32{module}, true
	case len(in) > 0 || c.All:
	case module == root && len(stated) > 0:
		for _, p := range stated {
			row, ok := m.at[p]
			if !ok {
				return nil, false
			}
			out = append(out, row)
		}
		return out, true
	case own:
		return []uint32{module}, true
	}
	for _, row := range m.built[root] {
		is, known := catalog.BuildNames(in, m.name[row])
		if !known {
			return nil, false
		}
		if len(in) == 0 {
			if is, known = catalog.BuildNames(not, m.name[row]); !known {
				return nil, false
			}
			is = !is
		}
		if is {
			out = append(out, row)
		}
	}
	return out, true
}

// asked reports that call c builds program p of a module it builds.
func asked(c *catalog.BuildCall, p *madeOf) (is, known bool) {
	named, every := c.Programs, c.Every
	if p.example {
		named, every = c.Examples, c.Shown
	}
	if is, known = catalog.BuildNames(named, p.name); is || !known {
		return is, known
	}
	none := len(c.Programs)+len(c.Examples) == 0 && !c.Every && !c.Shown && !c.Others
	return every || none && !p.example, true
}
