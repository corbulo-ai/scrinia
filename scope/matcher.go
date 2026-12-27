package scope

import (
	"fmt"
	"strings"
)

// precedence orders the kinds for a file several entries match: the kind that says most firmly the file is not the
// repository's source to read decides (third-party code under a test tree is third-party; a test under a tooling
// tree is a test).
var precedence = [...]Kind{KindThirdParty, KindBuildOutput, KindNotCode, KindGenerated, KindTest, KindTooling}

// Listed is one entry of a compiled scope with the repository it belongs to.
type Listed struct {
	Repository string
	Entry
}

// Refusal is why an entry decides no file.
type Refusal uint8

// The refusals.
const (
	RefusedFirstPartyDirectory Refusal = iota + 1 // the pattern is nothing but a first-party source directory name
	RefusedComponentRoot                          // a build-output or not-code pattern would exclude a component's root
)

func (r Refusal) String() string {
	switch r {
	case RefusedFirstPartyDirectory:
		return "first-party directory name"
	case RefusedComponentRoot:
		return "component root"
	}
	return fmt.Sprintf("Refusal(%d)", uint8(r))
}

// NotHonored is an entry the guard refused, with why.
type NotHonored struct {
	Entry Listed
	Why   Refusal
}

// Decision is what a scope says of one file: its kind and the entry that decided it (an index of Matcher.Entries).
type Decision struct {
	Kind  Kind
	Entry int
}

// Matcher is a compiled scope.
type Matcher struct {
	entries []Listed
	refused []NotHonored
	repos   map[string]*repositoryMatcher
	single  *repositoryMatcher // the unnamed repository: the checkout itself
	digest  [32]byte
}

// repositoryMatcher decides the files of one repository.
type repositoryMatcher struct {
	byKind  [len(kindNames)]IgnoreMatcher
	entries [len(kindNames)][]compiledEntry
}

type compiledEntry struct {
	index   int
	matcher IgnoreMatcher
	exempt  []string // the component roots under which the entry decides no file
}

// decides reports whether the entry decides the file at rel: its pattern matches and no exempt root holds it.
func (e compiledEntry) decides(rel string) bool {
	if !e.matcher.Match(rel) {
		return false
	}
	for _, root := range e.exempt {
		if rel == root || strings.HasPrefix(rel, root+"/") {
			return false
		}
	}
	return true
}

// heldRoots are the component roots the pattern's tree holds: the roots of the components inside it.
func heldRoots(pattern string, roots []string) []string {
	matcher := CompileIgnorePatterns([]string{pattern})
	var out []string
	for _, root := range roots {
		if matcher.MatchDirectory(root) {
			out = append(out, root)
		}
	}
	return out
}

// withholds reports whether files of the kind are not read by the index.
func withholds(k Kind) bool {
	return k == KindThirdParty || k == KindBuildOutput || k == KindNotCode
}

// Compile compiles a scope. Two rules stop an entry from hiding real source; both apply to the kinds that withhold
// reading (third-party, build output, not code), since an entry stated generated, test or tooling withholds
// nothing — its files are read with that class.
//
//   - An entry whose tree holds a component's root: a third-party tree may hold a component of the repository's own
//     (C and C++ repositories vendor into contrib/ and keep their own modules beside the copies there), so a
//     third-party entry decides every file of its tree except those under the roots of the components it holds. A
//     build-output or not-code entry holding a component's root contradicts the scope it is part of, which says a
//     component of the repository lives there: it decides no file.
//   - An entry that is nothing but a first-party source directory name would withhold that directory wherever it
//     appears: it decides no file.
//
// NotHonored names the refused entries with why.
func Compile(s Scope) (*Matcher, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	m := &Matcher{repos: map[string]*repositoryMatcher{}, digest: s.Digest()}
	for _, r := range s.Canonical().Repositories {
		var roots []string
		for _, c := range r.Components {
			if root := strings.Trim(c.Path, "/. "); root != "" {
				roots = append(roots, root)
			}
		}
		rm := &repositoryMatcher{}
		var patterns [len(kindNames)][]string
		for _, e := range r.Excluded {
			index := len(m.entries)
			listed := Listed{Repository: r.Name, Entry: e}
			m.entries = append(m.entries, listed)
			var exempt []string
			if withholds(e.Kind) {
				exempt = heldRoots(e.Pattern, roots)
			}
			switch {
			case e.Kind != KindThirdParty && len(exempt) > 0:
				m.refused = append(m.refused, NotHonored{Entry: listed, Why: RefusedComponentRoot})
				continue
			case withholds(e.Kind) && IsFirstPartySourceDirPattern(e.Pattern):
				m.refused = append(m.refused, NotHonored{Entry: listed, Why: RefusedFirstPartyDirectory})
				continue
			}
			patterns[e.Kind] = append(patterns[e.Kind], e.Pattern)
			rm.entries[e.Kind] = append(rm.entries[e.Kind], compiledEntry{index: index, matcher: CompileIgnorePatterns([]string{e.Pattern}), exempt: exempt})
		}
		for k, ps := range patterns {
			rm.byKind[k] = CompileIgnorePatterns(ps)
		}
		if r.Name == "" {
			m.single = rm
		} else {
			m.repos[r.Name] = rm
		}
	}
	return m, nil
}

// Entries are the scope's entries in canonical order: a Decision's Entry indexes them.
func (m *Matcher) Entries() []Listed { return m.entries }

// Digest is the digest of the scope the matcher was compiled from.
func (m *Matcher) Digest() [32]byte { return m.digest }

// NotHonored are the entries the guard refused.
func (m *Matcher) NotHonored() []NotHonored { return m.refused }

// Decide returns what the scope says of the file at path (slash-separated, relative to the checkout); ok is false
// when no entry of the file's repository names it.
func (m *Matcher) Decide(path string) (Decision, bool) { return m.DecideFile(path, true) }

// DecideFile is Decide for a file whose content is known: header is whether its leading comment carries a generator's
// mark (GeneratedHeader). Without one, a default that goes by a name anyone may choose (NamesGenerated) decides nothing.
func (m *Matcher) DecideFile(path string, header bool) (Decision, bool) {
	rm, rel := m.single, path
	if rm == nil {
		name, rest, found := strings.Cut(path, "/")
		if !found {
			return Decision{}, false
		}
		rm, rel = m.repos[name], rest
	}
	if rm == nil {
		return Decision{}, false
	}
	for _, k := range precedence {
		if !rm.byKind[k].Match(rel) {
			continue
		}
		for _, e := range rm.entries[k] {
			if e.decides(rel) && (header || !NamesGenerated(m.entries[e.index].Pattern)) {
				return Decision{Kind: k, Entry: e.index}, true
			}
		}
	}
	return Decision{}, false
}
