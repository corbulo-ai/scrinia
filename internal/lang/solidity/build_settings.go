package solidity

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/BurntSushi/toml"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What foundry.toml states of how a project is compiled and tested, by the rules of forge v1.8.5
// (crates/config, and the foundry-compilers it is built with). forge reads one profile at a time (FOUNDRY_PROFILE), so
// every fact here is of one profile, and it is what the files state: the command line, FOUNDRY_ and DAPP_ variables and
// a foundry.toml of the user's home may each say otherwise.

// stated is a value a configuration file gives a key, with its place.
type stated struct {
	v    any
	file string
	line uint32
	list string // of a list of tables: its hash (hashTables)
}

// buildDoc is one configuration file, decoded, with where its values are written.
type buildDoc struct {
	path  string
	doc   map[string]any
	lines *lang.TOMLLines
}

func readBuildDoc(fp string, raw []byte) (*buildDoc, error) {
	d := &buildDoc{path: fp}
	if _, err := toml.Decode(string(raw), &d.doc); err != nil {
		return nil, err
	}
	d.lines = lang.ReadTOMLLines(raw)
	return d, nil
}

// buildProfile is what the files state of one profile.
type buildProfile struct {
	name   string
	values map[string]stated // by key as forge reads it: "via_ir", "fuzz.runs"
	// further are the profile's additional_compiler_profiles by name, limits its compilation_restrictions, in order
	further []furtherSettings
	limits  []restriction
	skip    []filePattern // files left out of the build unless one that is not imports them
	limited string        // the hash of limits as written: two profiles of one hash restrict the same
	bad     bool          // a file it extends, or a value of those two lists, does not read: nothing is known of it
}

// furtherSettings is one of a profile's additional_compiler_profiles: the settings it changes.
type furtherSettings struct {
	name   string
	values map[string]stated
}

// restriction is one of a profile's compilation_restrictions: which files, and what they must be compiled with.
type restriction struct {
	filePattern
	versions string // a version requirement, "" for none
	ir       *bool
	hash     string
	runs     bounds
	target   bounds // positions of machineVersions
	stops    bool   // it asks for one value and for a least or greatest beside it: forge stops where it matches a file
}

// filePattern is a pattern of files as forge matches it.
type filePattern struct {
	paths *regexp.Regexp // nil: the pattern names one path (text)
	text  string         // the pattern as written: a file whose name holds it is matched too
}

func newFilePattern(glob string) (f filePattern, err error) {
	f.text = glob
	// a file's own name is searched for the pattern's text too, so one that is no path stays a pattern
	if strings.ContainsAny(glob, `*?[]{}\`) || !strings.Contains(glob, "/") {
		f.paths, err = globPattern(glob)
	}
	return f, err
}

// matches reports whether the file at rel, a path from the project's root, is one of the pattern's.
func (f *filePattern) matches(rel string) bool {
	if f.paths == nil {
		return rel == strings.TrimPrefix(f.text, "./")
	}
	return f.paths.MatchString(byteLetters(rel)) || strings.Contains(path.Base(rel), f.text)
}

// bounds are the least and the greatest value allowed, nil for none.
type bounds struct{ min, max *int }

func (b bounds) allows(v int) bool {
	return (b.min == nil || v >= *b.min) && (b.max == nil || v <= *b.max)
}
func (b bounds) none() bool { return b.min == nil && b.max == nil }

// merge is what both allow, false when nothing is.
func (b bounds) merge(o bounds) (bounds, bool) {
	if b.min == nil || o.min != nil && *o.min > *b.min {
		b.min = o.min
	}
	if b.max == nil || o.max != nil && *o.max < *b.max {
		b.max = o.max
	}
	return b, b.min == nil || b.max == nil || *b.min <= *b.max
}

// machineVersions are the machine versions forge names, oldest first, each with the first compiler that has it (those
// before byzantium: every compiler with the setting).
var machineVersions = []struct {
	name string
	from version
}{{"homestead", version{}}, {"tangerineWhistle", version{}}, {"spuriousDragon", version{}}, {"byzantium", version{0, 4, 21}},
	{"constantinople", version{0, 4, 22}}, {"petersburg", version{0, 5, 5}}, {"istanbul", version{0, 5, 14}},
	{"berlin", version{0, 8, 5}}, {"london", version{0, 8, 7}}, {"paris", version{0, 8, 18}}, {"shanghai", version{0, 8, 20}},
	{"cancun", version{0, 8, 24}}, {"prague", version{0, 8, 27}}, {"osaka", version{0, 8, 29}}, {"amsterdam", version{0, 8, 36}}}

// targetSetting is the first compiler with the setting: an older one is given none.
var targetSetting = version{0, 4, 21}

// irSetting is the first compiler that takes via_ir: forge leaves it out for an older one.
var irSetting = version{0, 7, 5}

// machineVersion is the position of the machine version named s, -1 for a name forge refuses.
func machineVersion(s string) int {
	for i, m := range machineVersions {
		if lower := strings.ToLower(m.name); s == m.name || s == lower {
			return i
		}
	}
	return -1
}

// mainMachine is machineVersion of a profile's own evm_version, which forge reads in any case; within a further set or a
// restriction only the name itself reads.
func mainMachine(s string) int { return machineVersion(strings.ToLower(s)) }

// furtherHashes are the metadata hashes as a further set or a restriction must name them (the variants of forge's type),
// by which main settings, read in any case, name them too.
var furtherHashes = map[string]string{"Ipfs": "ipfs", "None": "none", "Bzzr1": "bzzr1"}

// metadataHash is the metadata hash s names; ok false: forge refuses the file.
func metadataHash(v any, further bool) (hash string, ok bool) {
	s, _ := v.(string)
	if further {
		hash, ok = furtherHashes[s]
		return hash, ok
	}
	lower := strings.ToLower(s)
	for _, h := range furtherHashes {
		if lower == h {
			return h, true
		}
	}
	return "", false
}

// supported is the machine version compiler v compiles for when t is asked: t, or the newest it has. -1: v is older
// than the setting.
func supported(t int, v version) int {
	if v.less(targetSetting) {
		return -1
	}
	for t > 0 && v.less(machineVersions[t].from) {
		t--
	}
	return t
}

// The defaults of forge v1.8.5 for the settings no file states.
const (
	defaultTarget         = "osaka"
	defaultOptimizerRuns  = 200
	defaultFuzzRuns       = 256
	defaultInvariantRuns  = 256
	defaultInvariantDepth = 500
	defaultMetadataHash   = "ipfs"
)

// alteringKeys are the keys the index does not model that change what a setting it does model means: alters is whether
// a value of the key does. Each was tried with forge v1.8.5 against the same project without it.
var alteringKeys = []struct {
	key     string
	setting model.BuildSetting
	alters  func(v any) bool
}{
	// Which parts of the optimizer run, whether it is on or off.
	{"optimizer_details", model.BuildSettingOptimizer, func(v any) bool { t, ok := v.(map[string]any); return !ok || len(t) > 0 }},
	{"fuzz.run", model.BuildSettingFuzzRuns, always},                                                     // that one run alone
	{"fuzz.timeout", model.BuildSettingFuzzRuns, always},                                                 // the runs end with the time
	{"invariant.timeout", model.BuildSettingInvariantRuns, always},                                       // the time decides how many, not the number stated
	{"invariant.depth_mode", model.BuildSettingInvariantDepth, func(v any) bool { return v != "fixed" }}, // the depth is then the greatest
}

func always(any) bool { return true }

// searches is whether the profile names directories (include_paths) in which the compiler looks for an import that
// forge does not find; the index does not follow an import there.
func (bp *buildProfile) searches() bool {
	v, has := bp.values["include_paths"]
	list, ok := v.v.([]any)
	return has && (!ok || len(list) > 0)
}

// readBuild reads the profiles of project pr from its foundry.toml, whose content is raw, and the files they extend.
func (p *plan) readBuild(pr *project, raw []byte) {
	own, err := readBuildDoc(joinPath(pr.root, foundryName), raw)
	if err != nil {
		return // the project's configuration error (readFoundry decodes the same text)
	}
	names := []string{"default"}
	if t, ok := own.doc["profile"].(map[string]any); ok {
		for _, n := range sortedNames(t) {
			if _, ok := t[n].(map[string]any); ok && n != "default" {
				names = append(names, n)
			}
		}
	}
	def := profileTable([]*buildDoc{own}, false, "default")
	parsed := map[string]*parsedRestrictions{}
	for _, n := range names {
		pr.build = append(pr.build, p.buildProfile(pr, own, n, def, parsed))
	}
}

// buildProfile is profile name of the configuration own. forge reads, each over the one before: [profile.default]; the
// tables [fuzz] and [invariant] of no profile, the second taking from the first what it does not state; and
// [profile.<name>]. A [fuzz] table so wins over [profile.default.fuzz] for every profile but default itself.
// def is [profile.default] of own, and parsed the restrictions read so far: the profiles of a file share them.
func (p *plan) buildProfile(pr *project, own *buildDoc, name string, def map[string]stated, parsed map[string]*parsedRestrictions) *buildProfile {
	bp := &buildProfile{name: name, values: map[string]stated{}}
	docs, concat, ok := p.extended(pr, own, name)
	if !ok {
		bp.bad = true
		return bp
	}
	layer := func(m map[string]stated) {
		for k, v := range m {
			v.v = laidOver(bp.values[k].v, v.v, false)
			bp.values[k] = v
		}
	}
	switch {
	case name == "default":
	case len(docs) == 1:
		layer(def)
	default:
		layer(profileTable(docs, concat, "default"))
	}
	fuzz, invariant := plainTable(docs, "fuzz"), plainTable(docs, "invariant")
	for k, v := range fuzz {
		bp.values["fuzz."+k] = v
		if _, ok := invariant[k]; !ok {
			bp.values["invariant."+k] = v
		}
	}
	for k, v := range invariant {
		bp.values["invariant."+k] = v
	}
	layer(profileTable(docs, concat, name))
	bp.bad = !bp.readFurther() || !bp.readRestrictions(parsed) || !bp.readSkip()
	if v, has := bp.values["bytecode_hash"]; has && !bp.bad { // no row of its own would say so
		_, ok := metadataHash(v.v, false)
		bp.bad = !ok
	}
	return bp
}

// extended are the files profile name is read from, each over the one before: the file its own table extends, if it
// names one, and own. concat: a list both state is the two joined, not the second. forge looks for extends in the
// table of the profile it runs with alone: a file [profile.default] extends is not read for another profile.
func (p *plan) extended(pr *project, own *buildDoc, name string) (docs []*buildDoc, concat, ok bool) {
	t, _ := own.doc["profile"].(map[string]any)
	t, _ = t[name].(map[string]any)
	x, has := t["extends"]
	if !has {
		return []*buildDoc{own}, false, true
	}
	file, strategy := "", "extend-arrays"
	switch x := x.(type) {
	case string:
		file = x
	case map[string]any:
		file, _ = x["path"].(string)
		if s, ok := x["strategy"].(string); ok {
			strategy = s
		}
	}
	fp := path.Join(pr.root, file)
	if file == "" || path.IsAbs(file) || strings.HasPrefix(fp, "../") {
		return nil, false, false // a file outside the checkout
	}
	raw, found := p.readManifest(fp)
	if !found {
		return nil, false, false
	}
	base, err := readBuildDoc(fp, raw)
	if err != nil {
		return nil, false, false
	}
	bt, _ := base.doc["profile"].(map[string]any)
	bt, _ = bt[name].(map[string]any)
	for k := range bt {
		if _, both := t[k]; k == "extends" || both && strategy == "no-collision" {
			return nil, false, false // forge refuses a file extended that extends another, and what it was told to refuse
		}
	}
	return []*buildDoc{base, own}, strategy != "replace-arrays", true
}

// profileTable is [profile.<name>] of docs, each over the one before, by key as forge reads it: a key in any case
// convention is its snake_case, solc_version is solc where no solc is stated, and the keys of its fuzz and invariant
// tables are "fuzz.<key>" and "invariant.<key>".
func profileTable(docs []*buildDoc, concat bool, name string) map[string]stated {
	out := map[string]stated{}
	for _, d := range docs {
		t, _ := d.doc["profile"].(map[string]any)
		t, _ = t[name].(map[string]any)
		for _, k := range sortedNames(t) {
			at, key := "profile."+name+"."+k, snakeCase(k)
			if m, ok := t[k].(map[string]any); ok && (key == "fuzz" || key == "invariant") {
				for kk, v := range m {
					out[key+"."+kk] = stated{v: v, file: d.path, line: d.lines.Keys[at+"."+kk]}
				}
				continue
			}
			v := stated{v: t[k], file: d.path, line: d.lines.Keys[at]}
			if key == "additional_compiler_profiles" || key == "compilation_restrictions" {
				ts := tables(v, at, d)
				if before, ok := out[key].v.([]statedTable); ok && concat {
					ts = append(slices.Clone(before), ts...)
				}
				v.v, v.list = ts, hashTables(ts)
			} else {
				v.v = laidOver(out[key].v, t[k], concat)
			}
			out[key] = v
		}
	}
	if v, ok := out["solc_version"]; ok {
		if _, both := out["solc"]; !both {
			out["solc"] = v
		}
		delete(out, "solc_version")
	}
	return out
}

// laidOver is value v where one read before it states before: of two tables the keys of both, and with concat of two
// lists the elements of both.
func laidOver(before, v any, concat bool) any {
	switch v := v.(type) {
	case []any:
		if b, ok := before.([]any); ok && concat {
			return append(slices.Clone(b), v...)
		}
	case map[string]any:
		if b, ok := before.(map[string]any); ok {
			both := maps.Clone(b)
			maps.Copy(both, v)
			return both
		}
	}
	return v
}

// plainTable is table name of docs, each over the one before.
func plainTable(docs []*buildDoc, name string) map[string]stated {
	out := map[string]stated{}
	for _, d := range docs {
		t, _ := d.doc[name].(map[string]any)
		for k, v := range t {
			out[k] = stated{v: v, file: d.path, line: d.lines.Keys[name+"."+k]}
		}
	}
	return out
}

// statedTable is one table of a list of tables; nil values: the element is no table.
type statedTable struct{ values map[string]stated }

// tables are the tables of the list v, written at key at of d.
func tables(v stated, at string, d *buildDoc) []statedTable {
	var out []statedTable
	add := func(i int, x any) {
		m, ok := x.(map[string]any)
		if !ok {
			out = append(out, statedTable{})
			return
		}
		line := v.line
		if es := d.lines.Arrays[at]; i < len(es) {
			line = es[i].Line
		}
		t := statedTable{values: map[string]stated{}}
		for k, x := range m {
			t.values[k] = stated{v: x, file: d.path, line: line}
		}
		out = append(out, t)
	}
	switch xs := v.v.(type) {
	case []map[string]any:
		for i, x := range xs {
			add(i, x)
		}
	case []any:
		for i, x := range xs {
			add(i, x)
		}
	default:
		add(0, nil)
	}
	return out
}

// readFurther reads the profile's additional_compiler_profiles, in the order forge tries them: by name, the last of a
// name standing. false: one does not read (forge refuses the file).
func (bp *buildProfile) readFurther() bool {
	ts, _ := bp.values["additional_compiler_profiles"].v.([]statedTable)
	byName := map[string]furtherSettings{}
	for _, t := range ts {
		name, ok := t.values["name"].v.(string)
		if !ok || !new(generation).apply(t.values, true) {
			return false
		}
		byName[name] = furtherSettings{name: name, values: t.values}
	}
	for _, f := range byName {
		bp.further = append(bp.further, f)
	}
	sort.Slice(bp.further, func(i, j int) bool { return bp.further[i].name < bp.further[j].name })
	return true
}

// parsedRestrictions are a list of restrictions, read; ok false: one does not read (forge refuses the file).
type parsedRestrictions struct {
	limits []restriction
	ok     bool
}

// readRestrictions reads the profile's compilation_restrictions, or takes them from parsed, where a profile before it
// has the same. false: one does not read.
func (bp *buildProfile) readRestrictions(parsed map[string]*parsedRestrictions) bool {
	at := bp.values["compilation_restrictions"]
	ts, _ := at.v.([]statedTable)
	if len(ts) == 0 {
		return true
	}
	h := at.list
	if h == "" {
		h = hashTables(ts)
	}
	got := parsed[h]
	if got == nil {
		got = &parsedRestrictions{}
		got.ok = got.read(ts)
		parsed[h] = got
	}
	bp.limits, bp.limited = got.limits, h
	return got.ok
}

// readSkip reads the profile's skip, a list of patterns. false: it is none (forge refuses the file).
func (bp *buildProfile) readSkip() bool {
	v, has := bp.values["skip"]
	list, ok := v.v.([]any)
	for _, x := range list {
		s, is := x.(string)
		f, err := newFilePattern(s)
		if !is || err != nil {
			return false
		}
		bp.skip = append(bp.skip, f)
	}
	return ok || !has
}

// hashTables is the hash of a list of tables as written.
func hashTables(ts []statedTable) string {
	var b strings.Builder
	for _, t := range ts {
		for _, k := range sortedNames(t.values) {
			fmt.Fprintf(&b, "%q=%q ", k, fmt.Sprint(t.values[k].v))
		}
		b.WriteByte('\n')
	}
	sum := sha256.Sum256([]byte(b.String()))
	return string(sum[:])
}

func (p *parsedRestrictions) read(ts []statedTable) bool {
	for _, t := range ts {
		glob, ok := t.values["paths"].v.(string)
		if !ok {
			return false
		}
		var r restriction
		var err error
		if r.filePattern, err = newFilePattern(glob); err != nil {
			return false
		}
		if v, has := t.values["version"]; has {
			s, ok := v.v.(string)
			if s = strings.ReplaceAll(strings.TrimSpace(s), ",", " "); !ok || s == "" || unicode.IsDigit(rune(s[0])) {
				return false // forge refuses a bare version: it could mean that one or the compatible ones
			}
			if _, err := parseRange(s); err != nil {
				return false
			}
			r.versions = s
		}
		if v, has := t.values["via_ir"]; has {
			b, ok := v.v.(bool)
			if !ok {
				return false
			}
			r.ir = &b
		}
		if v, has := t.values["bytecode_hash"]; has {
			if r.hash, ok = metadataHash(v.v, true); !ok {
				return false
			}
		}
		var stops bool
		if r.runs, r.stops, ok = readBounds(t.values, "optimizer_runs", count); !ok {
			return false
		}
		if r.target, stops, ok = readBounds(t.values, "evm_version", func(v any) (int, bool) {
			s, _ := v.(string)
			m := machineVersion(s)
			return m, m >= 0
		}); !ok {
			return false
		}
		r.stops = r.stops || stops
		p.limits = append(p.limits, r)
	}
	return true
}

// readBounds are the bounds a restriction gives setting key: key itself, or min_key and max_key; both forms at once is
// an error.
func readBounds(t map[string]stated, key string, read func(any) (int, bool)) (b bounds, both, ok bool) {
	var got [3]*int
	for i, k := range []string{key, "min_" + key, "max_" + key} {
		v, has := t[k]
		if !has {
			continue
		}
		n, ok := read(v.v)
		if !ok {
			return bounds{}, false, false
		}
		got[i] = &n
	}
	if got[0] != nil {
		return bounds{got[0], got[0]}, got[1] != nil || got[2] != nil, true
	}
	return bounds{got[1], got[2]}, false, true
}

// count is a number of runs or calls: a whole number a compiler or forge can hold.
func count(v any) (int, bool) {
	n, ok := v.(int64)
	return int(n), ok && n >= 0 && n < 1<<32
}

// generation is what decides how a file's code is generated.
type generation struct {
	ir        bool
	target    int // a position of machineVersions, -1 when no file states one
	optimizer bool
	runs      int
	hash      string
}

// lowered is the main settings' machine version t as forge gives it to the compiler the profile names: the newest that
// has. A restriction is held against the one stated.
func (bp *buildProfile) lowered(t int) int {
	if v, exact, _ := bp.pinned(); exact && t >= 0 {
		if s := supported(t, v); s >= 0 {
			return s
		}
	}
	return t
}

// generation is what the profile's main settings state. ok false: one has the wrong shape.
func (bp *buildProfile) generation() (generation, bool) {
	g := generation{target: -1, runs: defaultOptimizerRuns, hash: defaultMetadataHash}
	ok := g.apply(bp.values, false)
	if v, has := bp.values["via_ssa_cfg"]; has { // it takes the code through the representation too
		b, is := v.v.(bool)
		g.ir, ok = g.ir || b, ok && is
	}
	return g, ok
}

// apply gives g the settings values states. further: values are those of a further set, over the profile's main one.
func (g *generation) apply(values map[string]stated, further bool) bool {
	good := true
	flag := func(key string, to *bool) bool {
		v, has := values[key]
		if !has {
			return false
		}
		b, ok := v.v.(bool)
		*to, good = b, good && ok
		return true
	}
	flag("via_ir", &g.ir)
	if v, has := values["evm_version"]; has {
		s, _ := v.v.(string)
		if g.target = machineVersion(s); !further {
			g.target = mainMachine(s)
		}
		good = good && g.target >= 0
	}
	on := flag("optimizer", &g.optimizer)
	if v, has := values["optimizer_runs"]; has {
		n, ok := count(v.v)
		g.runs, good = n, good && ok
		switch { // runs alone turn the optimizer on; a further set's 0 leaves it as the main one has it
		case on:
		case n > 0:
			g.optimizer = true
		case !further:
			g.optimizer = false
		}
	}
	if v, has := values["bytecode_hash"]; has {
		s, ok := metadataHash(v.v, further)
		g.hash, good = s, good && ok
	}
	return good
}

// satisfies reports whether settings g keep restriction r; known false: it asks for a machine version and no file
// states g's, whose default is the installed release's.
func (r *restriction) satisfies(g generation) (yes, known bool) {
	if r.ir != nil && *r.ir != g.ir || r.hash != "" && r.hash != g.hash || !r.runs.allows(g.runs) ||
		r.runs.min != nil && *r.runs.min > 0 && !g.optimizer {
		return false, true
	}
	if r.target.none() {
		return true, true
	}
	return g.target >= 0 && r.target.allows(g.target), g.target >= 0
}

// merge is what r and o both ask, false when they contradict each other.
func (r restriction) merge(o restriction) (restriction, bool) {
	if r.ir != nil && o.ir != nil && *r.ir != *o.ir || r.hash != "" && o.hash != "" && r.hash != o.hash {
		return r, false
	}
	out := r
	out.versions = strings.TrimSpace(r.versions + " " + o.versions)
	if out.ir == nil {
		out.ir = o.ir
	}
	if out.hash == "" {
		out.hash = o.hash
	}
	var runs, target bool
	out.runs, runs = r.runs.merge(o.runs)
	out.target, target = r.target.merge(o.target)
	return out, runs && target
}

// restrictions answers what the profile's restrictions ask of the file at a path from the project's root, nil when
// nothing. One that contradicts those before it is left out, as forge does with a warning.
func (bp *buildProfile) restrictions() func(rel string) *restriction {
	named, patterns := map[string][]int{}, []int{}
	for i, r := range bp.limits {
		if r.paths == nil {
			named[strings.TrimPrefix(r.text, "./")] = append(named[strings.TrimPrefix(r.text, "./")], i)
		} else {
			patterns = append(patterns, i)
		}
	}
	return func(rel string) *restriction {
		at := slices.Clone(named[rel])
		for _, i := range patterns {
			if bp.limits[i].matches(rel) {
				at = append(at, i)
			}
		}
		slices.Sort(at)
		var got *restriction
		for _, i := range at {
			if bp.limits[i].stops {
				return &bp.limits[i]
			}
			if got == nil {
				got = &bp.limits[i]
			} else if m, ok := got.merge(bp.limits[i]); ok {
				got = &m
			}
		}
		return got
	}
}

// pinned is the version solc names: exact true, for a version; for anything else forge runs the program of that name
// on the machine. has false: no file states one, and each file's pragmas choose.
func (bp *buildProfile) pinned() (v version, exact, has bool) {
	x, has := bp.values["solc"]
	if !has {
		return v, false, false
	}
	s, _ := x.v.(string)
	s, _, _ = strings.Cut(s, "+") // the build of a release
	sv, ok := parseVersion(s)
	return version(sv.n), ok && versionText(version(sv.n)) == s, true // any other text is the path of a compiler
}

// snakeCase is a configuration key in the case forge reads it in (viaIR and via-ir are via_ir): its words are split
// where a small letter meets a capital, and before the last capital of a run of them that a small letter follows.
func snakeCase(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '-' || r == ' ' || r == '.':
			b.WriteByte('_')
			continue
		case unicode.IsUpper(r) && i > 0 && rs[i-1] != '_' && rs[i-1] != '-' &&
			(!unicode.IsUpper(rs[i-1]) || i+1 < len(rs) && unicode.IsLower(rs[i+1])):
			b.WriteByte('_')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// globPattern is a restriction's paths pattern as forge matches it (the globset crate with its defaults: * and ? match
// a separator too), against a path from the project's root. globset matches the bytes of a path, not its letters: ? is one
// byte and a class holds the bytes of the letters in it, so f?r and f[ü]r do not match für, and f??r does. The pattern
// is therefore one of bytes, for a path given as byteLetters.
func globPattern(glob string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString(`^(?:\./)?`)
	glob = strings.TrimPrefix(glob, "./")
	depth := 0
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case strings.HasPrefix(glob[i:], "**/") && (i == 0 || glob[i-1] == '/'):
			b.WriteString(`(?:.*/)?`)
			i += 2
		case c == '*':
			b.WriteString(`.*`)
		case c == '?':
			b.WriteByte('.')
		case c == '{':
			b.WriteString(`(?:`)
			depth++
		case c == '}' && depth > 0:
			b.WriteByte(')')
			depth--
		case c == ',' && depth > 0:
			b.WriteByte('|')
		case c == '[':
			end := strings.IndexByte(glob[i:], ']')
			if end < 2 {
				return nil, fmt.Errorf("pattern %q: a class with no end", glob)
			}
			class := glob[i+1 : i+end]
			if class[0] == '!' {
				class = "^" + class[1:]
			}
			b.WriteString("[" + byteLetters(strings.ReplaceAll(class, `\`, `\\`)) + "]")
			i += end
		case c == '\\' && i+1 < len(glob):
			i++
			b.WriteString(regexp.QuoteMeta(string(rune(glob[i]))))
		default:
			b.WriteString(regexp.QuoteMeta(string(rune(glob[i]))))
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("pattern %q: a { with no }", glob)
	}
	b.WriteByte('$')
	return regexp.Compile(b.String())
}

// byteLetters is s with each of its bytes as a letter of its own: a regular expression then matches bytes.
func byteLetters(s string) string {
	letters := make([]rune, len(s))
	for i := range len(s) {
		letters[i] = rune(s[i])
	}
	return string(letters)
}

// versionText is a compiler version as a pragma writes it.
func versionText(v version) string {
	return strconv.Itoa(v[0]) + "." + strconv.Itoa(v[1]) + "." + strconv.Itoa(v[2])
}
