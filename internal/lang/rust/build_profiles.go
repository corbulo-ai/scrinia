package rust

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// What a workspace's files state of how cargo builds it, by the rules of cargo 1.101: the profiles of
// its root manifest and of the .cargo/config.toml files a command run in the root's directory reads, and the compiler
// flags those name. A member's own [profile] is not among them: cargo ignores it. The command line, the CARGO_ and
// RUSTFLAGS variables and a config of the user's home may each say otherwise.

// The keys of a profile that are read.
const (
	keyOverflow = "overflow-checks"
	keyAsserts  = "debug-assertions"
	keyOpt      = "opt-level"
	keyPanic    = "panic"
	keyInherits = "inherits"
	keyFlags    = "rustflags"
	hostSet     = "build-override" // the override of what runs while building: build scripts, procedural macros
	everyDep    = "*"              // the override of every package but the workspace's members
)

// stated is a value a file gives a key, with its place.
type stated struct {
	v    any
	file string
	line uint32
}

// text is the value as a profile's row has it; "" for none.
func (s stated) text() string {
	if s.v == nil {
		return ""
	}
	return fmt.Sprint(s.v)
}

// buildDoc is a manifest or a cargo configuration file, decoded, with where its values are written.
type buildDoc struct {
	path  string
	doc   map[string]any
	lines *lang.TOMLLines
	bad   bool // it does not read: cargo refuses to run
}

func readBuildDoc(p string, raw []byte) *buildDoc {
	d := &buildDoc{path: p}
	if _, err := toml.Decode(string(raw), &d.doc); err != nil {
		d.bad = true
		return d
	}
	d.lines = lang.ReadTOMLLines(raw)
	return d
}

func (d *buildDoc) at(v any, key ...string) stated {
	return stated{v: v, file: d.path, line: d.lines.Keys[strings.Join(key, ".")]}
}

// workspaceBuild is a workspace, or a package of none, whose profiles are read.
type workspaceBuild struct {
	root     *manifest
	build    []buildRow
	packages []packageRow // what they make of each package it builds
}

// buildRow is a row of BuildSettings before it is written.
type buildRow struct {
	profile, further string
	setting          model.BuildSetting
	at               stated // its value and place; no place for cargo's default
	unstated         bool   // no file states it: cargo's default, or what the flag at the place makes of it
	why              model.Reason
}

// readProfiles reads how each workspace of the checkout, and each package that is in none, is built.
func (p *plan) readProfiles() error {
	configs := map[string]*buildDoc{}
	p.configs = configs
	members := map[*manifest][]string{}
	for _, pk := range p.pkgs {
		root := pk.ws
		switch {
		case pk.m.err != "": // which workspace it is in is not known either: one above it states the profiles
			if p.belowWorkspace(pk.m.dir) {
				continue
			}
			root = pk.m
		case root == nil:
			root = pk.m
		}
		members[root] = append(members[root], pk.m.dir)
	}
	for _, m := range p.manifests {
		if members[m] == nil && (m.err != "" || m.file.Workspace == nil) {
			continue // a member: its workspace's root states the profiles
		}
		w := &workspaceBuild{root: m}
		p.workspaces = append(p.workspaces, w)
		own := readBuildDoc(m.path, m.raw)
		if own.bad || m.err != "" {
			w.build = refusedBuild()
			continue
		}
		here, err := p.configsAt(m.dir, configs)
		if err != nil {
			return err
		}
		rows, ok := buildRows(own, here)
		if !ok {
			w.build = refusedBuild()
			continue
		}
		w.build = rows
		seen := map[string]bool{}
		for _, dir := range members[m] {
			there, err := p.configsAt(dir, configs)
			if err != nil {
				return err
			}
			nearest := own // a member beside the root's directory may read none
			if len(there) > 0 {
				nearest = there[0]
			}
			if slices.Equal(there, here) || seen[nearest.path] {
				continue
			}
			seen[nearest.path] = true
			w.build = append(w.build, changedIn(dir, nearest, own, there, rows)...)
		}
		sortBuildRows(w.build)
	}
	for _, w := range p.workspaces {
		w.packages = p.packageRows(w, members[w.root])
	}
	return nil
}

// belowWorkspace reports whether a manifest at or above dir states a workspace.
func (p *plan) belowWorkspace(dir string) bool {
	for _, m := range p.manifests {
		if m.err == "" && m.file.Workspace != nil && under(dir, m.dir) {
			return true
		}
	}
	return false
}

// configsAt are the configuration files cargo reads when run in dir, the nearest first. read holds those read so far.
func (p *plan) configsAt(dir string, read map[string]*buildDoc) ([]*buildDoc, error) {
	var out []*buildDoc
	for ; ; dir = dirOf(dir) {
		d, ok := read[dir]
		if !ok {
			var err error
			if d, err = p.readConfig(dir); err != nil {
				return nil, err
			}
			read[dir] = d
		}
		if d != nil {
			out = append(out, d)
		}
		if dir == "" {
			return out, nil
		}
	}
}

// readConfig is the cargo configuration of directory dir, nil when it has none. Of two, cargo reads the one with no
// extension.
func (p *plan) readConfig(dir string) (*buildDoc, error) {
	for _, name := range []string{".cargo/config", ".cargo/config.toml"} {
		at, _ := join(dir, name)
		raw, err := p.src.Read(at)
		switch {
		case err == nil:
			return readBuildDoc(at, raw), nil
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, lang.ErrDirectory):
		default:
			return nil, &run.ToolError{Err: fmt.Errorf("reading %s: %w", at, err)}
		}
	}
	return nil, nil
}

// profileSettings are the settings every profile has a row of.
var profileSettings = []model.BuildSetting{model.BuildSettingOverflowChecks, model.BuildSettingDebugAssertions, model.BuildSettingPanic}

// refusedBuild are the rows of a workspace whose files cargo refuses.
func refusedBuild() []buildRow {
	return append(refusedProfile("dev"), refusedProfile("release")...)
}

func refusedProfile(name string) (out []buildRow) {
	for _, s := range profileSettings {
		out = append(out, buildRow{profile: name, setting: s, why: model.ReasonConfiguration})
	}
	return out
}

// builtin are cargo's own profiles in the order their rows have, each with the one it takes its values from.
var builtin = []struct{ name, inherits string }{{"dev", ""}, {"test", "dev"}, {"release", ""}, {"bench", "release"}}

// profile is what the files state of one profile, those it takes values from included.
type profile struct {
	name      string
	optimized bool // it comes from release, not from dev: which defaults it has
	values    map[string]stated
	overrides map[string]map[string]stated // by package as written, "*" or build-override
	checked   bool                         // it is cargo's own, or the root's manifest states it: cargo checks it whatever it builds
	refused   bool                         // cargo refuses a build with it
}

// buildRows are the rows of a workspace whose root manifest is own, for a command that reads configs (the nearest
// first). ok false: cargo refuses one of the files.
func buildRows(own *buildDoc, configs []*buildDoc) (rows []buildRow, ok bool) {
	docs := []*buildDoc{own}
	for _, c := range slices.Backward(configs) {
		if c.bad {
			return nil, false
		}
		docs = append(docs, c)
	}
	profiles, ok := readProfileTables(docs)
	if !ok {
		return nil, false
	}
	flags := readFlags(docs[1:])
	for _, pr := range profiles {
		if pr.refused {
			rows = append(rows, refusedProfile(pr.name)...)
			continue
		}
		w := profileRows{pr: pr, flags: flags}
		w.write()
		rows = append(rows, w.rows...)
	}
	return rows, true
}

// readProfileTables reads the profiles docs state, each over the one before.
func readProfileTables(docs []*buildDoc) (out []*profile, ok bool) {
	own := map[string]*profile{}
	for _, b := range builtin {
		own[b.name] = &profile{name: b.name, checked: true, values: map[string]stated{}, overrides: map[string]map[string]stated{}}
	}
	for i, d := range docs {
		tables, isTable := d.doc["profile"].(map[string]any)
		if !isTable && d.doc["profile"] != nil {
			return nil, false
		}
		for _, name := range sortedNames(tables) {
			if own[name] == nil {
				own[name] = &profile{name: name, values: map[string]stated{}, overrides: map[string]map[string]stated{}}
			}
			t, isTable := tables[name].(map[string]any)
			good := isTable && own[name].read(d, t)
			own[name].checked = own[name].checked || i == 0
			own[name].refused = own[name].refused || !good
		}
	}
	names := make([]string, 0, len(own))
	for _, b := range builtin {
		names = append(names, b.name)
	}
	for _, n := range sortedNames(own) {
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		pr, ok := resolvedProfile(own, n)
		switch {
		case ok:
		case own[n].checked: // cargo refuses the workspace whatever it is asked to build
			return nil, false
		default: // a profile of a configuration alone is read when it is asked for
			pr = &profile{name: n, refused: true}
		}
		out = append(out, pr)
	}
	return out, true
}

// read lays table t, the profile's in d, over what is read of it. false: cargo refuses a value.
func (pr *profile) read(d *buildDoc, t map[string]any) bool {
	at := []string{"profile", pr.name}
	if !readValues(pr.values, d, t, at) {
		return false
	}
	override := func(name string, v any, at []string) bool {
		t, isTable := v.(map[string]any)
		if !isTable || t[keyPanic] != nil {
			return false
		}
		if pr.overrides[name] == nil {
			pr.overrides[name] = map[string]stated{}
		}
		return readValues(pr.overrides[name], d, t, at)
	}
	if v, has := t[hostSet]; has && !override(hostSet, v, append(at, hostSet)) {
		return false
	}
	packages, isTable := t["package"].(map[string]any)
	if !isTable && t["package"] != nil {
		return false
	}
	for _, name := range sortedNames(packages) {
		if !override(name, packages[name], append(slices.Clone(at), "package", name)) {
			return false
		}
	}
	return true
}

// readValues lays the values of table t, written at key at of d, over those of to. false: cargo refuses one.
func readValues(to map[string]stated, d *buildDoc, t map[string]any, at []string) bool {
	for _, k := range []string{keyOverflow, keyAsserts, keyOpt, keyPanic, keyInherits, keyFlags} {
		v, has := t[k]
		if !has {
			continue
		}
		good := true
		switch k {
		case keyOverflow, keyAsserts:
			_, good = v.(bool)
		case keyOpt:
			_, isInt := v.(int64) // cargo takes any: the compiler refuses one it does not know
			good = isInt || v == "s" || v == "z"
		case keyPanic:
			good = v == "unwind" || v == "abort" || v == "immediate-abort"
		case keyInherits:
			_, good = v.(string)
		}
		if !good {
			return false
		}
		to[k] = d.at(v, append(slices.Clone(at), k)...)
	}
	return true
}

// resolvedProfile is profile name with the values of those it takes from. ok false: cargo refuses the profile, and with it
// the workspace where the root's manifest states it: a value does not read, it names none to take from, one that is not
// there, or itself through others, or two of its overrides are of one package.
func resolvedProfile(own map[string]*profile, name string) (*profile, bool) {
	var chain []*profile
	for at := name; at != ""; {
		pr := own[at]
		if pr == nil || pr.refused || slices.Contains(chain, pr) {
			return nil, false
		}
		chain = append(chain, pr)
		from, says := pr.values[keyInherits]
		next, _ := from.v.(string)
		isBuiltin := false
		for _, b := range builtin {
			if b.name != at {
				continue
			}
			isBuiltin = true
			if b.inherits == "" && says {
				return nil, false
			}
			if !says {
				next = b.inherits
			}
		}
		if next == "" && (!isBuiltin || says) {
			return nil, false
		}
		at = next
	}
	out := &profile{name: name, optimized: chain[len(chain)-1].name == "release", values: map[string]stated{}, overrides: map[string]map[string]stated{}}
	for _, pr := range slices.Backward(chain) {
		for k, v := range pr.values {
			out.values[k] = v
		}
		for n, vs := range pr.overrides {
			if out.overrides[n] == nil {
				out.overrides[n] = map[string]stated{}
			}
			for k, v := range vs {
				out.overrides[n][k] = v
			}
		}
	}
	versions := map[string][]string{}
	for spec := range out.overrides {
		name, version, _ := strings.Cut(spec, "@")
		versions[name] = append(versions[name], version)
	}
	for _, vs := range versions {
		if len(vs) > 1 && slices.Contains(vs, "") { // the name alone is every version's
			return nil, false
		}
	}
	return out, true
}

// compilerFlags are what the configuration's compiler flags say of the settings: the value rustc takes, "" for none.
// rustc is given them after what cargo makes of the profile, and takes the last.
type compilerFlags struct {
	overflow, asserts, opt, panics string
	at                             stated
	// unread are the keys whose flags may say otherwise: of one target, of a file, or of a configuration included.
	unread []stated
}

// concern reports whether the flags say anything of the settings.
func (f *compilerFlags) concern() bool { return f.overflow+f.asserts+f.opt+f.panics != "" }

// readFlags reads build.rustflags of configs, the nearest last: two lists are one, of anything else the nearest stands.
func readFlags(configs []*buildDoc) compilerFlags {
	var f compilerFlags
	var words []string
	for _, d := range configs {
		if v, has := d.doc["include"]; has {
			s := d.at(v, "include")
			s.v = "include"
			f.unread = append(f.unread, s)
		}
		b, _ := d.doc["build"].(map[string]any)
		v, has := b[keyFlags]
		if !has {
			continue
		}
		words = flagWords(words, v)
		f.at = d.at(nil, "build", keyFlags)
	}
	fromFile := f.read(words)
	for _, d := range configs {
		targets, _ := d.doc["target"].(map[string]any)
		for _, name := range sortedNames(targets) {
			t, _ := targets[name].(map[string]any)
			v, has := t[keyFlags]
			if !has {
				continue
			}
			var own compilerFlags
			// where the target is the one built for, its flags take the place of build.rustflags
			if own.read(flagWords(nil, v)) || own.concern() || f.concern() {
				s := d.at(v, "target", name, keyFlags)
				s.v = "target." + name + "." + keyFlags
				f.unread = append(f.unread, s)
			}
		}
	}
	if fromFile {
		s := f.at
		s.v = "build." + keyFlags
		f.unread = append(f.unread, s)
	}
	return f
}

// flagWords are the arguments of value v of a rustflags key over those of the files before it: a list goes on where
// one before it ended, a text takes its place.
func flagWords(before []string, v any) []string {
	switch v := v.(type) {
	case string:
		return strings.Fields(v)
	case []any:
		for _, x := range v {
			before = append(before, fmt.Sprint(x))
		}
	}
	return before
}

// read takes the settings from a list of rustc arguments. fromFile: one names a file with more.
func (f *compilerFlags) read(words []string) (fromFile bool) {
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case strings.HasPrefix(w, "@"):
			fromFile = true
			continue
		case w == "-O":
			f.opt = "3"
			continue
		case (w == "-C" || w == "--codegen") && i+1 < len(words):
			i++
			w = words[i]
		case strings.HasPrefix(w, "--codegen="):
			w = strings.TrimPrefix(w, "--codegen=")
		case strings.HasPrefix(w, "-C"):
			w = strings.TrimPrefix(w, "-C")
		default:
			continue
		}
		key, v, _ := strings.Cut(w, "=")
		switch strings.ReplaceAll(key, "_", "-") {
		case keyOverflow:
			f.overflow = flagValue(v)
		case keyAsserts:
			f.asserts = flagValue(v)
		case keyOpt:
			f.opt = v
		case keyPanic:
			f.panics = v
		}
	}
	return fromFile
}

// flagValue is a rustc switch as a profile writes it: one given no value is on.
func flagValue(v string) string {
	return strconv.FormatBool(v != "n" && v != "no" && v != "off" && v != "false")
}

// profileRows writes the rows of one profile.
type profileRows struct {
	pr    *profile
	flags compilerFlags
	rows  []buildRow
}

func (w *profileRows) row(further string, s model.BuildSetting, at stated, unstated bool, why model.Reason) {
	w.rows = append(w.rows, buildRow{profile: w.pr.name, further: further, setting: s, at: at, unstated: unstated, why: why})
}

func (w *profileRows) write() {
	overflow, asserts := w.checks(w.pr.values)
	w.row("", model.BuildSettingOverflowChecks, overflow.at, overflow.unstated, model.ReasonInvalid)
	w.row("", model.BuildSettingDebugAssertions, asserts.at, asserts.unstated, model.ReasonInvalid)
	switch v, has := w.pr.values[keyPanic]; {
	case w.flags.panics != "":
		w.row("", model.BuildSettingPanic, stated{w.flags.panics, w.flags.at.file, w.flags.at.line}, false, model.ReasonInvalid)
	case has && w.pr.name != "test" && w.pr.name != "bench": // cargo builds tests and benchmarks to unwind whatever is stated
		w.row("", model.BuildSettingPanic, v, false, model.ReasonInvalid)
	default:
		w.row("", model.BuildSettingPanic, stated{v: "unwind"}, true, model.ReasonInvalid)
	}
	for _, s := range w.flags.unread {
		for _, setting := range profileSettings {
			w.row("", setting, s, false, model.ReasonNotBuilt)
		}
	}
	if v, has := w.pr.values[keyFlags]; has {
		v.v = "profile." + w.pr.name + "." + keyFlags
		w.row("", model.BuildSettingOverflowChecks, v, false, model.ReasonNotBuilt)
		w.row("", model.BuildSettingDebugAssertions, v, false, model.ReasonNotBuilt)
	}
	names := sortedNames(w.pr.overrides)
	if w.flags.concern() && w.pr.overrides[hostSet] == nil { // the flags may make something else of what is built unoptimized
		names = append(names, hostSet)
	}
	for _, n := range names {
		own := w.pr.overrides[n]
		values := map[string]stated{}
		if n == hostSet {
			values[keyOpt] = stated{v: int64(0)}
		}
		for k, v := range w.pr.values {
			if n != hostSet || k != keyOpt {
				values[k] = v
			}
		}
		for k, v := range own {
			values[k] = v
		}
		o, a := w.checks(values)
		_, says := own[keyOverflow]
		if says || w.flags.concern() && o.at.text() != overflow.at.text() {
			w.row(n, model.BuildSettingOverflowChecks, o.at, o.unstated, model.ReasonInvalid)
		}
		_, says = own[keyAsserts]
		if says || w.flags.concern() && a.at.text() != asserts.at.text() {
			w.row(n, model.BuildSettingDebugAssertions, a.at, a.unstated, model.ReasonInvalid)
		}
		if v, has := own[keyFlags]; has {
			v.v = keyFlags
			w.row(n, model.BuildSettingOverflowChecks, v, false, model.ReasonNotBuilt)
		}
		// with flags, what a package takes from the override of every dependency decides what they make of it
		if every := w.pr.overrides[everyDep]; w.flags.concern() && n != everyDep && len(every) > 0 {
			for _, k := range sortedNames(every) {
				v := every[k]
				v.v = "package." + everyDep + "." + k
				w.row(n, model.BuildSettingOverflowChecks, v, false, model.ReasonNotBuilt)
				break
			}
		}
	}
}

// decided is the value of a setting and what decides it.
type decided struct {
	at       stated
	unstated bool
}

// checks are whether code compiled with values checks overflow, and whether it holds debug assertions. cargo passes
// rustc what differs from what rustc makes of the rest: the assertions where they are not those of the optimization
// level (on at 0, else off), the overflow checks where they are not as the assertions. What it does not pass, a flag
// for the other setting changes too.
func (w *profileRows) checks(values map[string]stated) (overflow, asserts decided) {
	def := func(key string, v any) decided {
		if s, has := values[key]; has {
			return decided{at: s}
		}
		return decided{at: stated{v: v}, unstated: true}
	}
	overflow, asserts = def(keyOverflow, !w.pr.optimized), def(keyAsserts, !w.pr.optimized)
	opt := int64(0)
	if w.pr.optimized {
		opt = 3
	}
	plain := def(keyOpt, opt).at.text() == "0"
	by := func(v string, own bool) decided {
		return decided{at: stated{v == "true", w.flags.at.file, w.flags.at.line}, unstated: !own}
	}
	passed, given := asserts.at.text(), asserts
	switch f := w.flags; {
	case f.asserts != "":
		asserts = by(f.asserts, true)
	case (passed == "true") == plain && f.opt != "":
		asserts = by(strconv.FormatBool(f.opt == "0"), false)
	}
	switch f := w.flags; {
	case f.overflow != "":
		overflow = by(f.overflow, true)
	case overflow.at.text() == given.at.text() && asserts.at.text() != given.at.text():
		overflow = by(asserts.at.text(), false)
	}
	return overflow, asserts
}

// changedIn are the rows that say a command run in directory dir, which reads configs there, is built otherwise than
// rows say: for each setting it changes, the place that does.
func changedIn(dir string, nearest, own *buildDoc, there []*buildDoc, rows []buildRow) []buildRow {
	key := "a command run in " + dir
	type of struct {
		profile, further string
		setting          model.BuildSetting
	}
	here := map[of]string{}
	for _, r := range rows {
		if r.why == model.ReasonInvalid {
			here[of{r.profile, r.further, r.setting}] = r.at.text()
		}
	}
	changed, ok := buildRows(own, there)
	var out []buildRow
	if !ok {
		for _, r := range rows {
			if r.why == model.ReasonInvalid {
				out = append(out, buildRow{profile: r.profile, further: r.further, setting: r.setting, at: stated{key, nearest.path, 1}, why: model.ReasonNotBuilt})
			}
		}
		return out
	}
	for _, r := range changed { // a profile stated there alone has these rows and no others
		if r.why == model.ReasonInvalid && here[of{r.profile, r.further, r.setting}] == r.at.text() {
			continue
		}
		if r.why != model.ReasonInvalid && slices.ContainsFunc(rows, func(x buildRow) bool { return x == r }) {
			continue
		}
		at := stated{key, nearest.path, 1}
		if r.at.file != "" {
			at.file, at.line = r.at.file, r.at.line
		}
		out = append(out, buildRow{profile: r.profile, further: r.further, setting: r.setting, at: at, why: model.ReasonNotBuilt})
	}
	return out
}

// sortBuildRows keeps the rows of a profile together, those of its main set first.
func sortBuildRows(rows []buildRow) {
	order := map[string]int{}
	for _, r := range rows {
		if _, ok := order[r.profile]; !ok {
			order[r.profile] = len(order)
		}
	}
	slices.SortStableFunc(rows, func(a, b buildRow) int {
		if a.profile != b.profile {
			return order[a.profile] - order[b.profile]
		}
		if (a.further == "") != (b.further == "") {
			if a.further == "" {
				return -1
			}
			return 1
		}
		return 0
	})
}

// builds writes the rows of the workspaces' profiles. A root manifest that states no package is a module too, with no
// name.
func (b *moduleRows) builds(p *plan) {
	s := &b.f.Build
	for _, w := range p.workspaces {
		module, ok := b.repo[w.root.dir]
		if !ok {
			module = b.add(model.ModuleRepository, "", "", w.root.path, "", "", model.ModulePrivate, model.CompletenessExact, model.ReasonInvalid)
			b.repo[w.root.dir] = module
		}
		for _, r := range w.build {
			compl, unstated := model.CompletenessExact, uint8(0)
			if r.why != model.ReasonInvalid {
				compl = model.CompletenessOpen
			}
			if r.unstated {
				unstated = 1
			}
			s.Module, s.Profile, s.Additional = append(s.Module, module), append(s.Profile, b.str(r.profile)), append(s.Additional, b.str(r.further))
			s.Setting, s.Value, s.Default = append(s.Setting, r.setting), append(s.Value, b.str(r.at.text())), append(s.Default, unstated)
			s.File, s.Line = append(s.File, b.str(r.at.file)), append(s.Line, r.at.line)
			s.Compl, s.Reason = append(s.Compl, compl), append(s.Reason, r.why)
		}
	}
}
