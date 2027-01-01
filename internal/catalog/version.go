package catalog

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// StandardModule is the Module of a rule of a language's standard library: its versions are that language's
// release versions.
const StandardModule = "std"

// Versions is the range of versions of a module a rule was read from, both ends included (Min == Max: one version).
// A version is spelled as libraries spell releases: an optional prefix of letters, dotted numbers, and an optional
// pre-release ("v1.15.11", "v2.0.0-beta.8", a release version of a standard library). Both ends of a range, and a
// version looked up in it, share one prefix. The zero value states no version.
type Versions struct {
	Min string `json:",omitempty"`
	Max string `json:",omitempty"`
}

// IsZero reports whether v states no version.
func (v Versions) IsZero() bool { return v == Versions{} }

func (v Versions) String() string {
	if v.Min == v.Max {
		return v.Min
	}
	return v.Min + ".." + v.Max
}

// release is a parsed version: its letter prefix, its dotted numbers and its pre-release identifiers (none: a
// release).
type release struct {
	prefix string
	nums   []uint64
	pre    []string
}

// parseVersion reads "<letters><n>(.<n>)*" followed by nothing, by "-<pre-release>", or directly by a pre-release
// that starts with a letter; build metadata after "+" is not part of a version's order. ok is false for anything
// else.
func parseVersion(s string) (release, bool) {
	var r release
	s, _, _ = strings.Cut(s, "+")
	start := strings.IndexFunc(s, func(c rune) bool { return !unicode.IsLetter(c) })
	if start < 0 {
		return r, false
	}
	r.prefix, s = s[:start], s[start:]
	numbers, pre := s, ""
	if end := strings.IndexFunc(s, func(c rune) bool { return !unicode.IsDigit(c) && c != '.' }); end >= 0 {
		numbers, pre = s[:end], s[end:]
	}
	for _, f := range strings.Split(numbers, ".") {
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return r, false
		}
		r.nums = append(r.nums, n)
	}
	if pre == "" {
		return r, true
	}
	if dashed, ok := strings.CutPrefix(pre, "-"); ok {
		pre = dashed
	} else if first, _ := utf8.DecodeRuneInString(pre); !unicode.IsLetter(first) {
		return r, false
	}
	r.pre = strings.Split(pre, ".")
	for _, id := range r.pre {
		if id == "" {
			return r, false
		}
	}
	return r, true
}

// commit reports whether s is a git commit, the version of a library kept as a submodule: it is itself and stands in no order.
func commit(s string) bool {
	return len(s) == 40 && strings.Trim(s, "0123456789abcdef") == ""
}

// ValidVersion reports whether s is spelled as a version, or is a commit.
func ValidVersion(s string) bool {
	if commit(s) {
		return true
	}
	_, ok := parseVersion(s)
	return ok
}

// CompareVersions orders two versions of one prefix: by their numbers (a missing number counts as zero), then a
// pre-release before its release, pre-releases identifier by identifier (numbers by value and before words, words
// by their bytes, fewer identifiers first). ok is false when either is no version or their prefixes differ.
func CompareVersions(a, b string) (order int, ok bool) {
	if commit(a) || commit(b) {
		return 0, a == b
	}
	x, okx := parseVersion(a)
	y, oky := parseVersion(b)
	if !okx || !oky || x.prefix != y.prefix {
		return 0, false
	}
	for i := 0; i < len(x.nums) || i < len(y.nums); i++ {
		var p, q uint64
		if i < len(x.nums) {
			p = x.nums[i]
		}
		if i < len(y.nums) {
			q = y.nums[i]
		}
		if p != q {
			return cmp(p < q), true
		}
	}
	if len(x.pre) == 0 || len(y.pre) == 0 {
		if len(x.pre) == len(y.pre) {
			return 0, true
		}
		return cmp(len(x.pre) > 0), true // the pre-release is the earlier one
	}
	for i := 0; i < len(x.pre) && i < len(y.pre); i++ {
		p, perr := strconv.ParseUint(x.pre[i], 10, 64)
		q, qerr := strconv.ParseUint(y.pre[i], 10, 64)
		switch {
		case perr == nil && qerr == nil:
			if p != q {
				return cmp(p < q), true
			}
		case perr == nil || qerr == nil:
			return cmp(perr == nil), true
		case x.pre[i] != y.pre[i]:
			return cmp(x.pre[i] < y.pre[i]), true
		}
	}
	if len(x.pre) != len(y.pre) {
		return cmp(len(x.pre) < len(y.pre)), true
	}
	return 0, true
}

// SameMajor reports whether two versions are of one major line: one prefix and one first number ("v1.5.0" and
// "v1.6.0"; "go1.25" and "go1.26.0"). False when either is no version.
func SameMajor(a, b string) bool {
	x, okx := parseVersion(a)
	y, oky := parseVersion(b)
	return okx && oky && x.prefix == y.prefix && x.nums[0] == y.nums[0]
}

// cmp is -1 when the first of two different values is the smaller, else 1.
func cmp(less bool) int {
	if less {
		return -1
	}
	return 1
}

// validate checks the range of a rule of module: both ends versions of one prefix, Min not above Max; a module with
// no range, or a range with no module, is an error.
func (v Versions) validate(module string) error {
	if v.IsZero() && module == "" {
		return nil
	}
	var errs []error
	if module == "" {
		errs = append(errs, fmt.Errorf("versions %s without a module", v))
	}
	if v.IsZero() {
		return errors.Join(append(errs, fmt.Errorf("module %s without a version range", module))...)
	}
	for _, s := range []string{v.Min, v.Max} {
		if !ValidVersion(s) {
			errs = append(errs, fmt.Errorf("%q is not a version (letters, dotted numbers, an optional pre-release)", s))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	switch order, ok := CompareVersions(v.Min, v.Max); {
	case !ok:
		return fmt.Errorf("versions %s: the two ends are spelled with different prefixes", v)
	case order > 0:
		return fmt.Errorf("versions %s: the first is above the last", v)
	}
	return nil
}

// Holds reports whether the range holds version required: a version of the range's prefix between its ends.
func (v Versions) Holds(required string) bool {
	if v.IsZero() {
		return false
	}
	lo, ok1 := CompareVersions(v.Min, required)
	hi, ok2 := CompareVersions(required, v.Max)
	return ok1 && ok2 && lo <= 0 && hi <= 0
}

// overlaps reports whether two valid ranges share a version (ranges of different prefixes share none).
func (v Versions) overlaps(o Versions) bool {
	a, ok1 := CompareVersions(v.Min, o.Max)
	b, ok2 := CompareVersions(o.Min, v.Max)
	return ok1 && ok2 && a <= 0 && b <= 0
}

// ruleSet is one set of a callee's rules: the entries read from one version range of one module.
type ruleSet struct {
	Module   string
	Versions Versions
}

// states reports whether e is a rule of the set.
func (s ruleSet) states(e *Entry) bool { return e.Module == s.Module && e.Versions == s.Versions }

// saysToo reports whether a rule of the set, of the callee's rules es, says what e says: everything of a rule but
// where it was read.
func (s ruleSet) saysToo(e *Entry, es []*Entry) bool {
	said := func(e Entry) Entry {
		e.Versions, e.Source, e.rule, e.pkg, e.digest = Versions{}, "", 0, nil, model.KeyHash{}
		return e
	}
	want := said(*e)
	return slices.ContainsFunc(es, func(o *Entry) bool { return s.states(o) && reflect.DeepEqual(said(*o), want) })
}

// ReadAt is the module a callee's rules are of and the ranges of versions they were read at ("v5.0.12..v5.2.5").
type ReadAt struct {
	Module   string
	Versions []string
}

// ReadAt are the callees that have versioned rules, by their key (Callee.Key), each with what they were read at.
func (c *Catalog) ReadAt() map[string]ReadAt {
	out := make(map[string]ReadAt, len(c.sets))
	for callee, sets := range c.sets {
		r := ReadAt{Module: sets[0].Module}
		for _, s := range sets {
			if v := s.Versions.String(); !slices.Contains(r.Versions, v) {
				r.Versions = append(r.Versions, v)
			}
		}
		out[callee.Key()] = r
	}
	return out
}

// NoRuleSet is the typed miss of a versioned lookup: the callee has rule sets, and none is of the required
// version's major line, or the two on either side of that version agree on nothing, or sets of several modules hold it
// (or the caller stated none and there are several). A caller states the call as a gap (ReasonStubVersion).
type NoRuleSet struct {
	Callee   Callee
	Required string     // the version the repository requires; "" when the caller stated none
	Sets     []Versions // the ranges the callee's rule sets cover
}

func (e *NoRuleSet) Error() string {
	have := make([]string, len(e.Sets))
	for i, s := range e.Sets {
		have[i] = s.String()
	}
	if e.Required == "" {
		return fmt.Sprintf("%s has rule sets for %s and the lookup states no version", e.Callee, strings.Join(have, ", "))
	}
	holding := 0
	for _, s := range e.Sets {
		if s.Holds(e.Required) {
			holding++
		}
	}
	if holding > 1 {
		return fmt.Sprintf("%s has %d rule sets holding version %s (sets: %s)", e.Callee, holding, e.Required, strings.Join(have, ", "))
	}
	return fmt.Sprintf("%s has no rule set of the major line of version %s, or two around it that differ (sets: %s)", e.Callee, e.Required, strings.Join(have, ", "))
}

// AssumedSet says a lookup's rule set was read at other versions than the one required: no set's range holds the
// required version, and the nearest set of its major line was taken; or the required version is not known and the
// callee's one set was taken. A caller applies the rules, closes the call's rows as a set (never exact) and marks
// every fact they yield (model.AuxVersionAssumed, model.LibVersionAssumed): never silently.
type AssumedSet struct {
	Read     Versions // the range the rule set taken was read at
	Required string   // the version the repository requires; "" when the caller stated none
}

// Rules is the answer of a versioned lookup: the rules that hold; Assumed when their set was read at other versions
// of the required major line, or the required version is not known; the typed miss when no rule set is of that major
// line or several hold it (Entries then holds only the rules that state no version).
type Rules struct {
	Entries []*Entry
	Assumed *AssumedSet
	Missing *NoRuleSet
}

// LookupAt returns the rules of callee for the version of its module the repository requires (the language's
// release version for a standard library): the rules that state no version, and the rule set whose range holds
// required. With required "" (the caller does not know it) the callee's one rule set is taken and the answer says so
// (Assumed), but for a set of the code the caller reads (readHere): a standard library's, which a caller reads at the
// pinned toolchain (link's rules), and summaries derived from the library code the run reads. Several sets cannot be
// chosen between and are a miss. A set applies to the range it states; sets of several modules whose ranges hold
// required cannot be chosen between either and are a miss. When no range holds required, the nearest set of
// required's major line is taken and the answer says so (Assumed): the nearest below it (the greatest last version),
// else the nearest above. Between two sets of that line only the rules both state are taken (a rule one side alone
// states may have changed on either side of required), and with none the lookup is a miss. With no set of that major line the lookup is a miss (Missing).
//
// A member of a type no rule names is ruled by the type's rule for every member, when it has one (EveryMember).
func (c *Catalog) LookupAt(callee Callee, required string) Rules {
	callee = c.Named(callee) // a library declaration read from source answers by its published name
	if every, ok := c.EveryMember(callee); ok {
		callee = every
	}
	es := c.byCall[callee]
	sets := c.sets[callee]
	if len(sets) == 0 {
		return Rules{Entries: es}
	}
	if required == "" && len(sets) == 1 {
		if readHere(sets[0], es) {
			return Rules{Entries: es}
		}
		// the version is not known: the one set is taken, and the answer says it was assumed
		return Rules{Entries: es, Assumed: &AssumedSet{Read: sets[0].Versions}}
	}
	var out Rules
	chosen, other, holding := -1, -1, 0
	for i, s := range sets {
		if required != "" && s.Versions.Holds(required) {
			chosen, holding = i, holding+1
		}
	}
	if holding > 1 {
		// sets of several modules hold the required version: which one rules the call cannot be chosen
		chosen = -1
	} else if chosen < 0 && required != "" {
		chosen, other = nearestSets(sets, required)
		if chosen >= 0 && other >= 0 && !slices.ContainsFunc(es, func(e *Entry) bool { return sets[chosen].states(e) && sets[other].saysToo(e, es) }) {
			chosen = -1 // the two sides of the gap agree on nothing
		}
		if chosen >= 0 {
			out.Assumed = &AssumedSet{Read: sets[chosen].Versions, Required: required}
		}
	}
	for _, e := range es {
		if e.Versions.IsZero() || chosen >= 0 && sets[chosen].states(e) && (other < 0 || sets[other].saysToo(e, es)) {
			out.Entries = append(out.Entries, e)
		}
	}
	if chosen < 0 {
		out.Missing = &NoRuleSet{Callee: callee, Required: required}
		for _, s := range sets {
			out.Missing.Sets = append(out.Missing.Sets, s.Versions)
		}
	}
	return out
}

// readHere reports whether rule set s of a lookup that states no version is of the code the caller reads, not a
// guess at its version: a standard library's (the caller reads the pinned toolchain's release, which its set is read
// at), or one whose every rule is a summary derived from the library code the run reads (model.BasisDerived: a
// checkout's vendored file, an installed package, at the version the run read it at). es are the callee's rules.
func readHere(s ruleSet, es []*Entry) bool {
	if s.Module == StandardModule {
		return true
	}
	for _, e := range es {
		if !e.Versions.IsZero() && e.Basis != model.BasisDerived {
			return false
		}
	}
	return true
}

// EveryMember is the key of the rule for every member of callee's type (Callee.Name "": a proxy whose every member
// is a call of one form, by the member's name), when callee is a member no rule names and its type has such a rule;
// ok false otherwise. Callee is named by its rules' identity already (Named).
func (c *Catalog) EveryMember(callee Callee) (Callee, bool) {
	if callee.Recv == "" || callee.Name == "" || len(c.byCall[callee]) > 0 || len(c.sets[callee]) > 0 {
		return Callee{}, false
	}
	every := Callee{Pkg: callee.Pkg, Recv: callee.Recv}
	return every, len(c.byCall[every]) > 0
}

// EveryMemberKey is the lookup key of the rule for every member of callee's type: a lookup of a member records it
// beside the member's own key, hit or miss, so a rule added for the type redoes the lookup.
func EveryMemberKey(callee Callee) model.KeyHash {
	return Key(Callee{Pkg: callee.Pkg, Recv: callee.Recv}.String())
}

// nearestSets are the sets of required's major line nearest to required, none of whose ranges holds it: the one below
// with the greatest last version, else the one above with the least first version; -1 when no set is of that line.
// Other is the one above when there is one below too: required is between the two; else -1.
func nearestSets(sets []ruleSet, required string) (nearest, other int) {
	below, above := -1, -1
	for i, s := range sets {
		v := s.Versions
		if o, ok := CompareVersions(v.Max, required); ok && o < 0 && SameMajor(v.Max, required) {
			if below < 0 {
				below = i
			} else if b, _ := CompareVersions(sets[below].Versions.Max, v.Max); b < 0 {
				below = i
			}
		}
		if o, ok := CompareVersions(required, v.Min); ok && o < 0 && SameMajor(v.Min, required) {
			if above < 0 {
				above = i
			} else if b, _ := CompareVersions(v.Min, sets[above].Versions.Min); b < 0 {
				above = i
			}
		}
	}
	if below >= 0 {
		return below, above
	}
	return above, -1
}
