// Package featureset works out which features of the repository's modules a build has, from what turns them on
// (model.FeatureLinks) and what the build's command names. It is no language's: what a manifest means is in the rows.
package featureset

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// State is whether something is in a build.
type State uint8

// The states, each stronger than the one before.
const (
	Off   State = iota
	Maybe       // what decides it is not known
	On
)

// Links are the rows of model.FeatureLinks with their strings read.
type Links struct {
	rows   []link
	from   map[uint32][]int // by module
	by     map[wants][]int  // by a feature without which the row says nothing, "" for the module itself
	exists map[uint32]map[string]bool
	host   map[uint32]bool // the modules that themselves run during the build
}

// wants names a feature of a module.
type wants struct {
	module  uint32
	feature string
}

type link struct {
	module, to        uint32
	feature, with, on string
	as                string // the name module calls to by, where it is not its own
	host, tests       bool
	state             State
	machine           bool // Open for the machine built for alone
}

// Read reads the rows of t.
func Read(t *model.FeatureLinks, str func(model.StrIx) string) *Links {
	l := &Links{from: map[uint32][]int{}, by: map[wants][]int{}, exists: map[uint32]map[string]bool{}, host: map[uint32]bool{}}
	for i, m := range t.Module {
		r := link{module: m, to: t.To[i], feature: str(t.Feature[i]), with: str(t.With[i]), on: str(t.On[i]), as: str(t.As[i]), host: t.Host[i] != 0, tests: t.Tests[i] != 0, state: On}
		if t.Compl[i] != model.CompletenessExact {
			r.state, r.machine = Maybe, t.Reason[i] == model.ReasonBuildModeDependent
		}
		if r.to == model.NoIndex {
			if r.feature == "" {
				continue
			}
			if l.exists[m] == nil {
				l.exists[m] = map[string]bool{}
			}
			l.exists[m][r.feature] = true
			continue
		}
		if r.to == m && r.host && r.on == "" && !r.tests {
			l.host[m] = true
			continue
		}
		l.from[m] = append(l.from[m], len(l.rows))
		l.by[wants{m, r.feature}] = append(l.by[wants{m, r.feature}], len(l.rows))
		if r.with != "" && r.with != r.feature {
			l.by[wants{m, r.with}] = append(l.by[wants{m, r.with}], len(l.rows))
		}
		l.rows = append(l.rows, r)
	}
	return l
}

// Has reports a feature of a module.
func (l *Links) Has(module uint32, feature string) bool { return l.exists[module][feature] }

// Ask is what a command asks to be built.
type Ask struct {
	Modules  []uint32 // the modules named or meant
	Current  uint32   // the module whose directory it runs in; NoIndex for none
	Features []string // the features named, each of the modules asked for, or MODULE/FEATURE
	All      bool     // every feature of them
	Bare     bool     // not model.UsualFeature
	// Examples: examples of them are built, which use what their tests use.
	Examples bool
	// Joined: the module's features are one set, whoever asks for them, the host's too (the older of cargo's resolvers).
	Joined bool
}

// Part is a module as a build has it: once for the target, and once more where something of it runs during the build.
type Part struct {
	Module uint32
	Host   bool
}

// node is something of a part: a feature, or with "" that it is built.
type node struct {
	Part
	feature string
}

// Row is a feature of a part that is on, or may be; Feature "" says that the part is built.
type Row struct {
	Part
	Feature string
	State   State
}

// Of is the build a asks for. ok is false where the command names a feature that no module it asks for has: it is refused, or names one
// that is not known here.
func (l *Links) Of(a Ask, name func(module uint32) string) (b *Build, ok bool) {
	c := &Build{l: l, joined: a.Joined, tests: a.Joined || a.Examples, state: map[node]State{}, root: map[uint32]bool{}}
	modules, asked := a.Modules, a.Modules
	if a.Joined && a.Current != model.NoIndex && (len(modules) != 1 || modules[0] != a.Current) {
		asked = []uint32{a.Current} // the words of the command are of the module it stands in, and that one counts with the rest
		if !slices.Contains(modules, a.Current) {
			modules = append(slices.Clone(modules), a.Current)
		}
	}
	for _, m := range modules {
		c.root[m] = true
	}
	for _, m := range modules {
		own := slices.Contains(asked, m)
		c.asked(m, "", On)
		if !own || !a.Bare {
			c.feature(m, model.UsualFeature, On)
		}
		if a.All {
			for f := range l.exists[m] {
				c.feature(m, f, On)
			}
		}
	}
	for _, f := range a.Features {
		if !c.named(f, modules, asked, name) {
			return nil, false
		}
	}
	c.run()
	return c, true
}

// Build is what one command turns on: in every module it builds, for a module's features are one set whichever of its programs is asked for.
type Build struct {
	l      *Links
	joined bool
	tests  bool            // what the tests of the modules asked for use counts
	root   map[uint32]bool // the modules asked for: with tests, what theirs use counts
	state  map[node]State
	queue  []node
	looked int // the rows run looked at: its cost
}

func (c *Build) set(n node, s State) {
	if c.joined {
		n.Host = false
	}
	if s > c.state[n] {
		c.state[n] = s
		c.queue = append(c.queue, n)
	}
}

// feature turns feature f of a module asked for on where it has one of the name.
func (c *Build) feature(m uint32, f string, s State) {
	if c.l.Has(m, f) {
		c.asked(m, f, s)
	}
}

// asked turns something of a module asked for on: of one that runs during the build for the host too.
func (c *Build) asked(m uint32, f string, s State) {
	c.set(node{Part{m, false}, f}, s)
	if c.l.host[m] {
		c.set(node{Part{m, true}, f}, s)
	}
}

// named turns on what the word f of a command names.
func (c *Build) named(f string, modules, asked []uint32, name func(uint32) string) bool {
	of, feature, two := strings.Cut(f, "/")
	found := false
	if !two {
		for _, m := range asked {
			if c.l.Has(m, f) {
				c.feature(m, f, On)
				found = true
			}
		}
		return found
	}
	for _, m := range modules {
		// one whose tests use it by that name: the word is of what they use
		itself := !c.joined && slices.ContainsFunc(c.l.from[m], func(i int) bool {
			r := &c.l.rows[i]
			return r.tests && r.on == "" && r.to == m && r.as == ""
		})
		if name(m) == of && !itself && c.l.Has(m, feature) {
			c.feature(m, feature, On)
			found = true
		}
	}
	if found && len(asked) < len(modules) {
		return true
	}
	for _, m := range asked { // and the module each that depends on it calls so
		for _, i := range c.l.from[m] {
			r := &c.l.rows[i]
			if r.on != "" || r.to == m && !r.tests || cmp.Or(r.as, name(r.to)) != of || !c.l.Has(r.to, feature) {
				continue
			}
			if found = true; r.tests && !c.tests { // taken, and nothing of it is in what is built
				continue
			}
			s := r.state
			if r.machine && c.joined {
				s = On
			}
			if r.feature != "" { // an optional one: it is used then
				c.asked(m, r.feature, s)
				c.feature(m, strings.TrimPrefix(r.feature, "dep:"), s)
			}
			c.set(node{Part{r.to, r.host}, feature}, s)
			if c.l.host[m] {
				c.set(node{Part{r.to, true}, feature}, s)
			}
		}
	}
	return found
}

// run turns on what follows. A state only grows, and each node is looked at once for each it takes: linear in the rows.
func (c *Build) run() {
	for len(c.queue) > 0 {
		n := c.queue[0]
		c.queue = c.queue[1:]
		for _, i := range c.l.by[wants{n.Module, n.feature}] {
			c.looked++
			r := &c.l.rows[i]
			if r.tests && (!c.tests || !c.root[r.module]) {
				continue
			}
			s := min(c.state[node{n.Part, r.feature}], r.state)
			if r.machine && c.joined && r.on != "" { // counted whatever the machine
				s = c.state[node{n.Part, r.feature}]
			}
			if r.with != "" {
				s = min(s, c.state[node{n.Part, r.with}])
			}
			to := node{Part{r.to, n.Host || r.host}, r.on}
			if r.to == r.module && !r.host {
				to.Host = n.Host
			}
			if r.on == "" && r.to == r.module { // any of them, or what is there already
				if r.tests {
					continue
				}
				for f := range c.l.exists[r.to] {
					c.set(node{n.Part, f}, s)
				}
				continue
			}
			c.set(to, s)
		}
	}
}

// Parts are what modules, of those asked for, are built from: they themselves, what they take in and what runs while they are built, each with its
// features that are on or may be, in order; with examples, what an example of them takes in too.
func (c *Build) Parts(modules []uint32, examples bool) []Row {
	return c.built(modules, examples)
}

// Has is whether a feature of module is on in what is built into programs.
func (c *Build) Has(module uint32, feature string) State {
	if !c.l.Has(module, feature) {
		return Off
	}
	return c.state[node{Part{module, false}, feature}]
}

// built are the rows of what building modules takes: with one set for all a module may have features on that is not built.
func (c *Build) built(modules []uint32, examples bool) []Row {
	at := map[Part]State{}
	var queue []Part
	set := func(p Part, s State) {
		if s > at[p] {
			at[p] = s
			queue = append(queue, p)
		}
	}
	on := func(p Part, f string) State {
		if c.joined {
			p.Host = false
		}
		return c.state[node{p, f}]
	}
	// uses adds what part p uses, as built where the parts at its side are: example says that p is that of an example.
	uses := func(p Part, s State, example bool) {
		for _, i := range c.l.from[p.Module] {
			r := &c.l.rows[i]
			if r.on != "" || r.to == r.module || r.tests && !example {
				continue
			}
			s := min(s, r.state)
			if r.feature != "" {
				s = min(s, on(p, r.feature))
			}
			set(Part{r.to, p.Host || r.host}, s)
		}
	}
	for _, m := range modules {
		set(Part{m, c.l.host[m]}, On)
		if examples { // for the target, also of a module that itself runs during the build
			uses(Part{m, false}, On, true)
		}
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		uses(p, at[p], false)
	}
	var out []Row
	for p, s := range at {
		out = append(out, Row{p, "", s})
		for f := range c.l.exists[p.Module] {
			if is := min(s, on(p, f)); is != Off {
				out = append(out, Row{p, f, is})
			}
		}
	}
	slices.SortFunc(out, func(a, b Row) int {
		host := map[bool]int{true: 1}
		return cmp.Or(cmp.Compare(a.Module, b.Module), cmp.Compare(host[a.Host], host[b.Host]), strings.Compare(a.Feature, b.Feature))
	})
	return out
}

// Under is whether code under one node of a condition is in a build: of an atom, the feature it asks for being as has tells, of the others by
// kids, what their conditions are. Atoms are as the index stores them, name or name="value"; no build here makes tests, and nothing but
// a feature is known of one.
func Under(op model.CondOp, atom string, kids []model.InBuild, has func(feature string) State) model.InBuild {
	switch op {
	case model.CondTrue:
		return model.InBuildIn
	case model.CondNot:
		if len(kids) == 1 {
			switch kids[0] {
			case model.InBuildIn:
				return model.InBuildOut
			case model.InBuildOut:
				return model.InBuildIn
			case model.InBuildUnknown, model.InBuildInvalid:
			}
		}
	case model.CondAnd:
		return all(kids, model.InBuildOut, model.InBuildIn)
	case model.CondOr:
		return all(kids, model.InBuildIn, model.InBuildOut)
	case model.CondAtom:
		if atom == "test" {
			return model.InBuildOut
		}
		name, value, _ := strings.Cut(atom, "=")
		if strings.TrimSpace(name) != "feature" {
			break
		}
		if feature, err := strconv.Unquote(strings.TrimSpace(value)); err == nil {
			return map[State]model.InBuild{Off: model.InBuildOut, Maybe: model.InBuildUnknown, On: model.InBuildIn}[has(feature)]
		}
	case model.CondInvalid:
	}
	return model.InBuildUnknown
}

// all is decides where one of kids is, else not known where one is not, else otherwise.
func all(kids []model.InBuild, decides, otherwise model.InBuild) model.InBuild {
	switch {
	case slices.Contains(kids, decides):
		return decides
	case slices.Contains(kids, model.InBuildUnknown):
		return model.InBuildUnknown
	}
	return otherwise
}
