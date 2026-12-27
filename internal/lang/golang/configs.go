package golang

import (
	"sort"
	"strings"
)

// env is what build configurations are chosen from: the toolchain's known platforms, the artifact's platforms and
// the toolchain version.
type env struct {
	knownOS, knownArch map[string]bool
	platforms          map[string]bool // platforms the standard-library artifact holds
	goVersion          string          // pinned toolchain version (release tags up to it hold)
}

// defaultConfig is the configuration every package is checked under first.
func defaultConfig() Config { return Config{GOOS: "linux", GOARCH: "amd64"} }

var archPreference = []string{"amd64", "arm64", "wasm", "386", "arm"}

// archFor returns the default architecture for goos: the first preferred one the artifact holds, else amd64.
func (e *env) archFor(goos string) string {
	for _, a := range archPreference {
		if e.platforms[goos+"/"+a] {
			return a
		}
	}
	return "amd64"
}

var fixedTags = map[string]bool{"cgo": true, "gc": true, "unix": true}

// satisfying returns the first configuration, in a fixed search order, under which a file with facts f is built.
// Only the tags f names are varied; the rest stay at the default. The custom tags are searched by satisfiability
// (search.first: the smallest set first, then in order), and for each set the platforms and cgo in a fixed order.
// tripped is true when the search passed its work fuse (capacity.ConstraintWork), a defect of the index.
func (e *env) satisfying(f facts) (cfg Config, ok, tripped bool, err error) {
	tags, err := atoms(f.Expr)
	if err != nil {
		return Config{}, false, false, err
	}
	var osC, archC, custom []string
	cgoTag := f.Cgo
	for _, t := range tags {
		switch {
		case t == "cgo":
			cgoTag = true
		case e.knownOS[t]:
			osC = append(osC, t)
		case e.knownArch[t]:
			archC = append(archC, t)
		case fixedTags[t] || strings.HasPrefix(t, "go1."):
		default:
			custom = append(custom, t)
		}
	}
	unixTag := contains(tags, "unix")
	oses := []string{f.NameOS}
	if f.NameOS == "" {
		oses = append([]string{"linux"}, without(osC, "linux")...)
		if len(osC) > 0 || unixTag {
			oses = appendNew(oses, e.platformOS()...)
		}
	}
	cgos := []bool{false, true}
	if f.Cgo {
		cgos = []bool{true}
	} else if !cgoTag {
		cgos = []bool{false}
	}
	leaf := func(tagSet []string) bool {
		for _, goos := range oses {
			arches := []string{f.NameArch}
			if f.NameArch == "" {
				def := e.archFor(goos)
				arches = append([]string{def}, without(archC, def)...)
				if len(archC) > 0 {
					arches = appendNew(arches, e.platformArch(goos)...)
				}
			}
			for _, goarch := range arches {
				for _, c := range cgos {
					cand := Config{GOOS: goos, GOARCH: goarch, Cgo: c, Tags: tagSet}
					if f.matches(cand, e.goVersion) {
						cfg = cand
						return true
					}
				}
			}
		}
		return false
	}
	if f.Expr == "" {
		return cfg, leaf(nil), false, nil
	}
	s, err := newSearch(f.Expr, custom)
	if err != nil {
		return Config{}, false, false, err
	}
	ok = s.first(leaf)
	return cfg, ok, s.tripped(), nil
}

// platformOS returns the operating systems of the artifact's platforms, sorted: the platforms a negated or
// alternative OS constraint is tried on.
func (e *env) platformOS() []string {
	set := map[string]bool{}
	for p := range e.platforms {
		os, _, _ := strings.Cut(p, "/")
		set[os] = true
	}
	return sortedSet(set)
}

// platformArch returns the architectures the artifact holds for goos, sorted.
func (e *env) platformArch(goos string) []string {
	set := map[string]bool{}
	for p := range e.platforms {
		if os, arch, _ := strings.Cut(p, "/"); os == goos {
			set[arch] = true
		}
	}
	return sortedSet(set)
}

func sortedSet(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func appendNew(xs []string, add ...string) []string {
	for _, a := range add {
		if !contains(xs, a) {
			xs = append(xs, a)
		}
	}
	return xs
}

func without(xs []string, x string) []string {
	var out []string
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// coverFile is one file of a directory for the configuration covering.
type coverFile struct {
	path  string
	facts facts
}

// uncoveredReason is why no configuration type-checks a file.
type uncoveredReason uint8

const (
	uncoveredUnsatisfiable uncoveredReason = iota + 1 // no configuration satisfies its build constraint
	uncoveredBudget                                   // the satisfiability search passed its work fuse (a defect of the index; model.ReasonBudget)
	uncoveredParse                                    // its build constraint does not parse (model.ReasonParseRecovery)
)

var uncoveredNames = map[uncoveredReason]string{uncoveredUnsatisfiable: "no configuration satisfies its build constraint",
	uncoveredBudget: "fuse trip (index defect): the build-constraint search passed its work fuse (ConstraintWork)",
	uncoveredParse:  "its build constraint does not parse (ParseRecovery)"}

// Uncovered is a file no type-checked configuration selects, and why.
type Uncovered struct {
	Path   string          // file
	Reason uncoveredReason // why it is not type-checked
	Expr   string          // its build constraint
}

// cover chooses the configurations of one directory's files: the default first, then, for each file (path order)
// no chosen configuration selects, the first configuration that does. Each configuration added selects a file no
// earlier one does, so there are at most as many as files. assign[i] is the index of the first configuration
// selecting file i, or -1 with the file listed in uncovered.
func (e *env) cover(files []coverFile) (configs []Config, assign []int, uncovered []Uncovered) {
	configs = []Config{defaultConfig()}
	assign = make([]int, len(files))
	for i := range assign {
		assign[i] = -1
	}
	// A file whose constraint does not parse, or whose tooling class cannot be decided (requiresTag), is in no
	// configuration: Uncovered with the reason, never placed by a guess.
	undecided := make([]uncoveredReason, len(files))
	for i, f := range files {
		if f.facts.ExprBroken != "" {
			undecided[i] = uncoveredParse
			continue
		}
		for _, t := range toolingTags {
			if _, r := requiresTag(f.facts.Expr, t); r != 0 && undecided[i] == 0 {
				undecided[i] = r
			}
		}
	}
	place := func(ci int) {
		for i, f := range files {
			if assign[i] < 0 && undecided[i] == 0 && f.facts.matches(configs[ci], e.goVersion) {
				assign[i] = ci
			}
		}
	}
	place(0)
	for i, f := range files {
		if assign[i] >= 0 {
			continue
		}
		if undecided[i] != 0 {
			uncovered = append(uncovered, Uncovered{Path: f.path, Reason: undecided[i], Expr: f.facts.Expr})
			continue
		}
		cfg, ok, tripped, err := e.satisfying(f.facts)
		switch {
		case err != nil:
			// atoms parses only: a constraint that does not parse.
			uncovered = append(uncovered, Uncovered{Path: f.path, Reason: uncoveredParse, Expr: f.facts.Expr})
			continue
		case tripped:
			uncovered = append(uncovered, Uncovered{Path: f.path, Reason: uncoveredBudget, Expr: f.facts.Expr})
			continue
		case !ok:
			uncovered = append(uncovered, Uncovered{Path: f.path, Reason: uncoveredUnsatisfiable, Expr: f.facts.Expr})
			continue
		}
		configs = append(configs, cfg)
		place(len(configs) - 1)
	}
	sort.SliceStable(uncovered, func(i, j int) bool { return uncovered[i].Path < uncovered[j].Path })
	return configs, assign, uncovered
}
