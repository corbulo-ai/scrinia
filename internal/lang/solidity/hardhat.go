package solidity

import (
	"encoding/json"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// How a Hardhat project is compiled, by the rules of hardhat v2.26.3
// (packages/hardhat-core/src/internal/core/config/config-resolution.ts, builtin-tasks/compile.ts), as far as its
// hardhat.config states it as a constant (script_config.go). A plugin may change a configuration when it loads.

// hardhatProject is a directory with a hardhat.config.
type hardhatProject struct {
	root, file string
	sets       []hardhatSet     // the compilers it lists, then its overrides by path; nil: they are not a constant
	compilers  int              // how many of sets are compilers
	sources    string           // the directory of the sources, from the root; "" when it is not a constant
	tests      string           // the directory of the tests, from the root; "" when it is not a constant
	testsAt    uint32           // the line that states it, 0 for the default
	networks   []networkSetting // what it states of the networks it names
	major      string           // the major version of hardhat the nearest package.json asks for, "" when none states one
}

func (h *hardhatProject) label() string {
	if h.root == "" {
		return "."
	}
	return h.root
}

// hardhatSet is one compiler of the configuration: its version, and its settings (open ones included). name is "" for
// the only one, the version for one of several, the file for an override.
type hardhatSet struct {
	name     string
	version  stated
	number   version
	read     bool // version is a constant and a release
	settings literal
}

// The defaults of hardhat v2.26.3: the compiler of a configuration that names none, the source directory, and the
// machine version it asks of a compiler from pushVersion on.
const (
	hardhatCompiler = "0.7.3"
	hardhatSources  = "contracts"
	hardhatTests    = "test"
	hardhatTarget   = "paris"
)

var pushVersion = version{0, 8, 20}

// foundryPlugin takes the source directory and the remappings from foundry.toml instead.
const foundryPlugin = "@nomicfoundation/hardhat-foundry"

// readHardhats finds the Hardhat projects of the checkout's Solidity files, outside dependencies, and reads what their
// configurations state.
func (p *plan) readHardhats() {
	dirs := map[string]bool{}
	for i, f := range p.files[:p.nReal] {
		if p.headers[i] == nil {
			continue
		}
		for d := dirOf(f.Path); !dirs[d]; d = dirOf(d) {
			dirs[d] = true
			if d == "" {
				break
			}
		}
	}
	order := make([]string, 0, len(dirs))
	for d := range dirs {
		order = append(order, d)
	}
	slices.Sort(order)
	for _, d := range order {
		if p.insideDependency(d) {
			continue
		}
		for _, name := range hardhatConfigs {
			if raw, ok := p.readManifest(joinPath(d, name)); ok {
				h := readHardhat(d, joinPath(d, name), string(raw))
				h.major = p.hardhatMajor(d)
				p.hardhats = append(p.hardhats, h)
				break
			}
		}
	}
}

func readHardhat(root, file, src string) *hardhatProject {
	h := &hardhatProject{root: root, file: file}
	c, imports := readScriptConfig(src)
	if c.kind != litObject {
		return h
	}
	h.tests, h.testsAt = hardhatTestsOf(c)
	h.networks = hardhatNetworks(c)
	if _, later := c.field("plugins"); later {
		return h // a configuration of hardhat 3, whose rules are others, or one with parts that are open
	}
	h.sources = hardhatSources
	if paths, ok := c.field("paths"); ok {
		for _, k := range []string{"root", "sources"} {
			v, ok := paths.field(k)
			if ok && (k == "root" || v.kind != litText) {
				h.sources = ""
			} else if ok && h.sources != "" {
				h.sources = path.Clean(v.text)
			}
		}
	}
	if imports[foundryPlugin] {
		h.sources = ""
	}
	x, ok := c.field("solidity")
	if !ok {
		h.sets, h.compilers = []hardhatSet{hardhatSetOf("", file, literal{kind: litText, text: hardhatCompiler}, literal{kind: litObject})}, 1
		return h
	}
	if x.kind == litText {
		h.sets, h.compilers = []hardhatSet{hardhatSetOf("", file, x, literal{kind: litObject})}, 1
		return h
	}
	one := func(name string, v literal) hardhatSet {
		number, _ := v.field("version")
		if number.line == 0 {
			number.line = v.line
		}
		settings, ok := v.field("settings")
		if !ok {
			settings = literal{kind: litObject}
		}
		return hardhatSetOf(name, file, number, settings)
	}
	if x.kind != litObject || x.rest {
		return h
	}
	if _, ok := x.field("version"); ok {
		h.sets, h.compilers = []hardhatSet{one("", x)}, 1
		return h
	}
	list, _ := x.field("compilers")
	over, overridden := x.field("overrides")
	if list.kind != litList || len(list.list) == 0 || overridden && (over.kind != litObject || over.rest) {
		return h
	}
	for _, v := range list.list {
		s := one("", v)
		if len(list.list) > 1 {
			s.name, _ = s.version.v.(string)
		}
		h.sets = append(h.sets, s)
	}
	h.compilers = len(h.sets)
	names := make([]string, 0, len(over.fields))
	for n := range over.fields {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		h.sets = append(h.sets, one(n, over.fields[n]))
	}
	return h
}

// hardhatTestsOf is the directory configuration c states its tests are in, by the rules of both versions: paths.tests, one text for
// every runner of version 3, from paths.root.
func hardhatTestsOf(c literal) (dir string, line uint32) {
	paths, ok := c.field("paths")
	if !ok {
		if c.rest {
			return "", 0
		}
		return hardhatTests, 0
	}
	if _, moved := paths.field("root"); moved || paths.kind != litObject {
		return "", 0
	}
	switch v, ok := paths.field("tests"); {
	case ok && v.kind == litText:
		return path.Clean(v.text), v.line
	case ok || paths.rest || c.rest:
		return "", 0
	}
	return hardhatTests, 0
}

// hardhatMajor is the major version of hardhat the nearest package.json at or above directory d that names it asks for.
func (p *plan) hardhatMajor(d string) string {
	for ; ; d = dirOf(d) {
		if raw, ok := p.readManifest(joinPath(d, "package.json")); ok {
			var m struct{ Dependencies, DevDependencies map[string]string }
			if json.Unmarshal(raw, &m) != nil {
				return ""
			}
			for _, of := range []map[string]string{m.Dependencies, m.DevDependencies} {
				if asked := strings.TrimLeft(of["hardhat"], "^~=v "); asked != "" {
					major, _, _ := strings.Cut(asked, ".")
					if _, err := strconv.Atoi(major); err != nil {
						return "" // a tag, a file, a range of several
					}
					return major
				}
			}
		}
		if d == "" {
			return ""
		}
	}
}

// hardhatRun writes what a call of hardhat asks of project h: where its tests are, and the version.
func hardhatRun(f *model.ModuleFacts, str func(string) model.StrIx, h *hardhatProject) {
	s := &f.Settings
	row := func(name, value string, line uint32) {
		if value == "" {
			return
		}
		s.File, s.Name = append(s.File, str(h.file)), append(s.Name, str(name))
		s.Value, s.Line = append(s.Value, str(value)), append(s.Line, line)
	}
	row("paths.tests", h.tests, h.testsAt)
	row("hardhat", h.major, 0)
	networkRows(f, str, h.file, h.networks)
}

func hardhatSetOf(name, file string, v, settings literal) hardhatSet {
	s := hardhatSet{name: name, version: stated{file: file, line: v.line}, settings: settings}
	if v.kind == litText {
		s.version.v = v.text
		n, ok := parseVersion(v.text)
		s.number, s.read = version(n.n), ok && n.pre == ""
	}
	return s
}

// hardhatRows writes how project h, module row from, is compiled.
func (p *plan) hardhatRows(f *model.ModuleFacts, str func(string) model.StrIx, from uint32, h *hardhatProject, im *importFold) {
	profile := str("default")
	w := settingWriter{b: &f.Build, str: str, module: from, profile: profile, further: model.NoStr}
	c := compiledWriter{c: &f.Compiled, str: str, module: from, profile: profile, as: model.NoStr}
	if h.sets == nil {
		for _, s := range compilerSettings {
			w.row(s, "", model.NoStr, 0, false, model.ReasonConfiguration)
		}
	}
	why := model.ReasonInvalid
	for _, s := range h.sets {
		w.further = str(s.name)
		target, ok := w.hardhat(s, h.file)
		if !ok {
			why = model.ReasonConfiguration
		}
		c.sets = append(c.sets, compiledSet{s.name, target})
	}
	var inputs []int
	dir := h.sources
	if dir == "" {
		dir = hardhatSources
	}
	for _, i := range p.sources() {
		if p.headers[i].ABI == nil && p.hardhatOf(p.files[i].Path) == h && under(p.files[i].Path, joinPath(h.root, dir)) {
			inputs = append(inputs, i)
		}
	}
	if h.sets == nil || h.sources == "" {
		c.unknown(p, inputs)
		return
	}
	c.write(p, inputs, func(input int) (compilation, model.Reason) {
		k, open := h.choose(p, input, &im.units[p.unitOf[input]])
		return k, firstReason(open, why)
	})
}

// compilerSettings are the settings that decide how code is generated.
var compilerSettings = []model.BuildSetting{model.BuildSettingCompiler, model.BuildSettingPipeline, model.BuildSettingTarget,
	model.BuildSettingOptimizer, model.BuildSettingOptimizerRuns}

// hardhat writes the settings of one compiler. target is its machine version where the file states one; ok false: one
// of what decides it is not a constant, or has the wrong shape.
func (w *settingWriter) hardhat(s hardhatSet, file string) (target int, ok bool) {
	ok = s.read
	text, _ := s.version.v.(string)
	if s.version.line == 0 && s.read {
		w.row(model.BuildSettingCompiler, text, model.NoStr, 0, true, model.ReasonInvalid)
	} else {
		w.at(model.BuildSettingCompiler, s.version, text, s.read)
	}
	put := func(set model.BuildSetting, in literal, key, def string, text func(literal) (string, bool)) {
		v, has := in.field(key)
		if !has {
			w.row(set, def, model.NoStr, 0, true, model.ReasonInvalid)
			return
		}
		x, read := text(v)
		w.at(set, stated{file: file, line: v.line}, x, read)
		ok = ok && read
	}
	flag := func(yes, no string) func(literal) (string, bool) {
		return func(v literal) (string, bool) {
			if v.yes {
				return yes, v.kind == litBool
			}
			return no, v.kind == litBool
		}
	}
	put(model.BuildSettingPipeline, s.settings, "viaIR", "legacy", flag("ir", "legacy"))
	def := "" // the compiler's own
	if s.read && !s.number.less(pushVersion) {
		def = hardhatTarget
	}
	target = -1
	put(model.BuildSettingTarget, s.settings, "evmVersion", def, func(v literal) (string, bool) {
		target = machineVersion(v.text)
		return v.text, v.kind == litText && target >= 0
	})
	optimizer, has := s.settings.field("optimizer")
	if !has {
		optimizer = literal{kind: litObject}
	}
	put(model.BuildSettingOptimizer, optimizer, "enabled", "false", flag("true", "false"))
	put(model.BuildSettingOptimizerRuns, optimizer, "runs", strconv.Itoa(defaultOptimizerRuns), func(v literal) (string, bool) {
		return strconv.FormatInt(v.number, 10), v.kind == litNumber
	})
	// What the compiler is handed and the index does not model, of a setting it does.
	if v, has := optimizer.fields["details"]; has && (v.kind != litObject || len(v.fields) > 0 || v.rest) {
		w.altered(model.BuildSettingOptimizer, "optimizer.details", file, v.line)
	}
	if v, has := s.settings.fields["viaSSACFG"]; has && (v.kind != litBool || v.yes) {
		w.altered(model.BuildSettingPipeline, "viaSSACFG", file, v.line)
	}
	return target, ok
}

// hardhatOf is the Hardhat project a file is of: the nearest at or above it.
func (p *plan) hardhatOf(fp string) *hardhatProject {
	var out *hardhatProject
	for _, h := range p.hardhats {
		if (h.root == "" || strings.HasPrefix(fp, h.root+"/")) && (out == nil || len(h.root) > len(out.root)) {
			out = h
		}
	}
	return out
}

// choose is how hardhat compiles a source with everything it imports: by the override of its own path, or by the
// newest compiler listed that all their pragmas admit; none does: the build stops.
func (h *hardhatProject) choose(p *plan, input int, at *importFacts) (compilation, model.Reason) {
	set := at.admit
	if at.unread || len(set) == 0 {
		return compilation{}, model.ReasonConfiguration
	}
	best := -1
	for i, s := range h.sets {
		if i >= h.compilers {
			if s.name == relTo(p.files[input].Path, h.root) {
				best = i
				if s.read && !admits(set, s.number) {
					return compilation{set: i}, model.ReasonConfiguration
				}
			}
			continue
		}
		if !s.read {
			return compilation{}, model.ReasonConfiguration // it may be the one taken
		}
		if admits(set, s.number) && (best < 0 || h.sets[best].number.less(s.number)) {
			best = i
		}
	}
	if best < 0 {
		return compilation{}, model.ReasonConfiguration
	}
	open := model.ReasonInvalid
	switch {
	case !h.sets[best].read:
		open = model.ReasonConfiguration
	case best < h.compilers && h.compilers > 1 && at.lacks:
		open = model.ReasonMissingDependency // its pragma may admit another of the compilers
	case at.otherwise && p.nearestProject(dirOf(p.files[input].Path)) != nil:
		// followed by a rule of another tool's configuration beside Hardhat's: where Hardhat finds it is not known
		open = model.ReasonConfiguration
	}
	return compilation{best, h.sets[best].number, h.sets[best].read}, open
}
