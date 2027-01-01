package catalog

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ErrDuplicate is returned when two hand-written rules claim one callee's fact or one tag.
var ErrDuplicate = errors.New("two catalogue rules claim one key")

// ErrOverlap is returned when two rule sets of one callee, of one module, cover a common version.
var ErrOverlap = errors.New("two rule sets of one callee overlap")

// precedence orders the sources of one callee's rule: a hand rule (0),
// then a ported one (1), then a hunted one (2), then a run's library summary (3) — the package's kind. Per kind of
// fact the lowest rank that states it wins.
func precedence(e *Entry) int { return int(e.pkg.Kind) }

// tieAllowed reports whether two rules of one rank may state one kind of fact for a callee: only ported ones (one
// converted table: the first is kept, the other recorded). Two hand rules, or two hunted rules, never silently
// merge.
func tieAllowed(rank int) bool { return rank == int(PackagePorted) }

// New assembles packages: rule numbers in declaration order; labels and events are sets several rules add to (a
// hunted label adds to a reviewed set: decided once); one summary, wiring, result-type list, role list and exit per callee and version
// range (a rule stating no version holds for every range), by precedence, the others recorded (Conflicts). Every invalid rule is reported, not only the first.
func New(pkgs ...*Package) (*Catalog, error) {
	c := &Catalog{byCall: map[Callee][]*Entry{}, byKey: map[model.KeyHash]model.KeyHash{}, tags: map[string]*TagRule{},
		members: map[Member]*MemberRule{}, tables: map[Member]*TableRule{}, names: map[string][]*NameRule{}, docs: map[string][]*DocRule{}, ifaces: map[[2]string]*EntryInterface{}, majors: map[[2]string]*EntryInterface{}, forks: map[string][]*EntryInterface{}, byPkg: map[string][]*EntryInterface{}, standard: map[string]bool{}, sets: map[Callee][]ruleSet{}, roots: map[[2]string]bool{}}
	var invalid []error
	ids := map[model.FrameworkID]string{}
	rejection := "" // the cell a rejection reason is held in (Cell.Rejection): every rule names it so
	for _, src := range pkgs {
		for _, cl := range src.Cells {
			if !cl.Rejection {
				continue
			}
			if rejection != "" && rejection != cl.Name {
				return nil, fmt.Errorf("catalogue cells %s and %s both hold a rejection reason", rejection, cl.Name)
			}
			rejection = cl.Name
		}
	}
	for _, src := range pkgs {
		// The catalogue numbers and links its own copy: package values are shared, never written.
		p := &Package{ID: src.ID, Name: src.Name, Runner: src.Runner, Actions: src.Actions, Options: src.Options, Publishes: src.Publishes, Entries: append([]Entry(nil), src.Entries...), Tags: append([]TagRule(nil), src.Tags...),
			Members: append([]MemberRule(nil), src.Members...), Files: append([]FileRule(nil), src.Files...),
			Tables: append([]TableRule(nil), src.Tables...), Names: append([]NameRule(nil), src.Names...), Handles: append([]HandleRule(nil), src.Handles...),
			Interfaces: append([]EntryInterface(nil), src.Interfaces...),
			Kind:       src.Kind, Standard: src.Standard, Paths: src.Paths, Signatures: src.Signatures, Cells: append([]Cell(nil), src.Cells...),
			Docs: append([]DocRule(nil), src.Docs...), RootRouters: append([]TypeName(nil), src.RootRouters...),
			Language: src.Language}
		if p.Standard {
			for _, path := range p.Paths {
				c.standard[path] = true
				c.byKey[Key("standard:"+path)] = Key("standard")
			}
		}
		if p.Kind > PackageSummary {
			return nil, fmt.Errorf("catalogue package %s has kind %s, not hand, ported, hunted or summary", p.Name, p.Kind)
		}
		if prev, dup := ids[p.ID]; dup {
			return nil, fmt.Errorf("catalogue packages %s and %s share framework id %d", prev, p.Name, p.ID)
		}
		ids[p.ID] = p.Name
		c.pkgs = append(c.pkgs, p)
		for i := range p.Entries {
			e := &p.Entries[i]
			e.rule, e.pkg = uint32(i), p
			if err := e.validate(); err != nil {
				invalid = append(invalid, fmt.Errorf("%s rule %s: %w", p.Name, e.Callee, err))
				continue
			}
			e.Summary = Raises(e) // where each invocation's raise goes, explicit (before its rejections become cells)
			if e.Summary != nil && rejection != "" {
				e.Summary = RejectionsAsCell(e.Summary, rejection)
			}
			c.byCall[e.Callee] = append(c.byCall[e.Callee], e)
		}
		for i := range p.Tags {
			t := &p.Tags[i]
			t.rule, t.pkg = uint32(len(p.Entries)+i), p
			if _, dup := c.tags[t.Key]; dup {
				return nil, fmt.Errorf("%w: tag %s", ErrDuplicate, t.Key)
			}
			c.tags[t.Key] = t
			d, err := contentDigest(struct {
				Pkg model.FrameworkID
				TagRule
			}{p.ID, *t})
			if err != nil {
				return nil, fmt.Errorf("tag rule %s: %w", t.Key, err)
			}
			c.byKey[Key("tag:"+t.Key)] = d
		}
		if err := c.addOthers(p); err != nil {
			invalid = append(invalid, err)
		}
		for _, t := range p.RootRouters {
			c.roots[[2]string{t.Pkg, t.Name}] = true
			c.byKey[Key("root router:"+t.Pkg+"."+t.Name)] = Key(p.Name)
		}
	}
	callees := make([]Callee, 0, len(c.byCall))
	for k := range c.byCall {
		callees = append(callees, k)
	}
	sort.Slice(callees, func(i, j int) bool { return callees[i].String() < callees[j].String() })
	for _, callee := range callees {
		if err := c.resolve(callee); err != nil {
			invalid = append(invalid, err)
		}
	}
	c.callbackPkgs = callbackPackages(c.byCall)
	c.fileKeys()
	c.docKeysOf()
	if err := c.namesKey(); err != nil {
		invalid = append(invalid, err)
	}
	if err := c.interfacesKey(); err != nil {
		invalid = append(invalid, err)
	}
	if err := c.checkSignatures(); err != nil {
		invalid = append(invalid, err)
	}
	if len(invalid) > 0 {
		return nil, errors.Join(invalid...)
	}
	h := sha256.New()
	keys := make([]model.KeyHash, 0, len(c.byKey))
	for k := range c.byKey {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return string(keys[i][:]) < string(keys[j][:]) })
	for _, k := range keys {
		d := c.byKey[k]
		h.Write(append(k[:], d[:]...))
	}
	copy(c.version[:], h.Sum(nil))
	return c, nil
}

// ruleSets lists the callee's rule sets in (module, first version) order and refuses two sets of one module that
// share a version.
func ruleSets(callee Callee, es []*Entry) ([]ruleSet, error) {
	var sets []ruleSet
	for _, e := range es {
		if e.Versions.IsZero() {
			continue
		}
		s := ruleSet{e.Module, e.Versions}
		known := false
		for _, o := range sets {
			known = known || o == s
		}
		if !known {
			sets = append(sets, s)
		}
	}
	sort.Slice(sets, func(i, j int) bool {
		if sets[i].Module != sets[j].Module {
			return sets[i].Module < sets[j].Module
		}
		if c, ok := CompareVersions(sets[i].Versions.Min, sets[j].Versions.Min); !ok {
			return sets[i].Versions.Min < sets[j].Versions.Min // different prefixes: by spelling
		} else if c != 0 {
			return c < 0
		}
		c, _ := CompareVersions(sets[i].Versions.Max, sets[j].Versions.Max)
		return c < 0
	})
	var errs []error
	for i := range sets {
		for j := i + 1; j < len(sets); j++ {
			if sets[i].Module == sets[j].Module && sets[i].Versions.overlaps(sets[j].Versions) {
				errs = append(errs, fmt.Errorf("%w: %s of %s has sets for %s and %s", ErrOverlap, callee, sets[i].Module,
					sets[i].Versions, sets[j].Versions))
			}
		}
	}
	return sets, errors.Join(errs...)
}

// sameRange reports whether two rules state their fact for a common version: one states no version (it holds for
// every one), or both are of one rule set.
func sameRange(a, b *Entry) bool {
	return a.Versions.IsZero() || b.Versions.IsZero() || (ruleSet{a.Module, a.Versions}) == (ruleSet{b.Module, b.Versions})
}

// resolve keeps, per kind of fact and version range, one rule's fact for a callee (keepOne: summary, wiring, result
// types, roles, exit, access; labels and events are sets every rule adds to), refuses an access of a label no rule
// gives the callee, and digests its rules.
func (c *Catalog) resolve(callee Callee) error {
	es := c.byCall[callee]
	sets, err := ruleSets(callee, es)
	if err != nil {
		return err
	}
	if len(sets) > 0 {
		c.sets[callee] = sets
	}
	for _, kind := range []struct {
		name string
		has  func(*Entry) bool
		drop func(*Entry)
	}{{"summary", func(e *Entry) bool { return e.Summary != nil }, func(e *Entry) { e.Summary = nil }},
		{"wiring", func(e *Entry) bool { return len(e.Wiring) > 0 }, func(e *Entry) { e.Wiring = nil }},
		{"result types", func(e *Entry) bool { return len(e.ResultTypes) > 0 }, func(e *Entry) { e.ResultTypes = nil }},
		{"roles", func(e *Entry) bool { return len(e.Roles) > 0 || e.RolesComplete || e.RolesVariadic },
			func(e *Entry) { e.Roles, e.RolesComplete, e.RolesVariadic = nil, false, false }},
		{"exit", func(e *Entry) bool { return e.Exit != model.LeaveInvalid }, func(e *Entry) { e.Exit = model.LeaveInvalid }},
		{"catches", func(e *Entry) bool { return e.Catches }, func(e *Entry) { e.Catches = false }},
		{"access", func(e *Entry) bool { return len(e.Access) > 0 }, func(e *Entry) { e.Access = nil }},
		{"module paths", func(e *Entry) bool { return len(e.ModulePaths) > 0 }, func(e *Entry) { e.ModulePaths = nil }},
		{"fields it puts", func(e *Entry) bool { return len(e.Puts) > 0 }, func(e *Entry) { e.Puts = nil }}} {
		if err := c.keepOne(callee, es, kind.name, kind.has, kind.drop); err != nil {
			return err
		}
	}
	if err := accessLabelled(callee, es); err != nil {
		return err
	}
	// A callee's digest is of its entries' contents, in content order: never of a rule's position in its
	// package's list.
	digs := make([]string, 0, len(es))
	for _, e := range es {
		if e.digest, err = contentDigest(contentOf(e)); err != nil {
			return fmt.Errorf("rule %s: %w", callee, err)
		}
		digs = append(digs, string(e.digest[:]))
	}
	sort.Strings(digs)
	var d model.KeyHash
	for _, x := range digs {
		d = Key(string(d[:]) + x)
	}
	c.byKey[Key(callee.String())] = d
	return nil
}

// keepOne keeps one kind of fact of a callee per version range: of the rules stating it for a common range, the
// highest-precedence one (the first of equal ported ones); it is dropped from every other, each drop recorded as a
// conflict. Two hand rules, or two hunted rules, stating it for a common range are an error.
func (c *Catalog) keepOne(callee Callee, es []*Entry, kind string, has func(*Entry) bool, drop func(*Entry)) error {
	var kept []*Entry // the rules kept so far; nil where a later rule replaced one
	for _, e := range es {
		if !has(e) {
			continue
		}
		dropped := false
		for i, best := range kept {
			if best == nil || !sameRange(best, e) {
				continue
			}
			if precedence(best) == precedence(e) && !tieAllowed(precedence(e)) {
				return fmt.Errorf("%w: %s in %s and %s state its %s", ErrDuplicate, callee, best.pkg.Name, e.pkg.Name, kind)
			}
			if precedence(e) < precedence(best) {
				c.Conflicts = append(c.Conflicts, Conflict{Callee: callee, Kind: kind, Kept: e.pkg.Name, Ported: best.Source})
				drop(best)
				kept[i] = nil
				continue
			}
			c.Conflicts = append(c.Conflicts, Conflict{Callee: callee, Kind: kind, Kept: best.pkg.Name, Ported: e.Source})
			drop(e)
			dropped = true
			break
		}
		if !dropped {
			kept = append(kept, e)
		}
	}
	return nil
}

// Standard reports whether pkg is a package of the standard library.
func (c *Catalog) Standard(pkg string) bool { return c.standard[pkg] }

// entryContent is what an entry's digest covers: every fact a consumer reads from it (TestEntryContentCoversEveryField
// fails when an Entry field is neither here nor in entryUnread). The fields added after the first ones are omitted
// when unset, so a rule that does not state them keeps its digest.
type entryContent struct {
	Pkg           model.FrameworkID
	Summary       *Summary
	Labels        []model.LabelKind
	Events        []Event
	Wiring        []Wiring
	ResultTypes   []string
	Exit          model.NoReturnKind
	Catches       bool          `json:",omitempty"`
	Basis         model.Basis   `json:",omitempty"`
	Module        string        `json:",omitempty"`
	Versions      *Versions     `json:",omitempty"`
	Roles         []OperandRole `json:",omitempty"`
	RolesComplete bool          `json:",omitempty"`
	RolesVariadic bool          `json:",omitempty"`
	Beside        bool          `json:",omitempty"`
	Contract      bool          `json:",omitempty"`
	Access        []Access      `json:",omitempty"`
	TextLabels    []TextLabel   `json:",omitempty"`
	Where         *LabelsWhere  `json:",omitempty"`
	ModulePaths   []Endpoint    `json:",omitempty"`
	Puts          []Put         `json:",omitempty"`
	// Language is the language whose code calls the callee (the package's, or the entry's own): a language's effect
	// coverage reads it
	Language model.LanguageID `json:",omitempty"`
}

// entryUnread are the Entry fields no consumer reads as a fact of the rule: Callee is the lookup key the digest is
// stored under; Source is the rule's evidence, printed by reports and never stored in a row.
var entryUnread = []string{"Callee", "Source"}

// contentOf is the digested content of e.
func contentOf(e *Entry) entryContent {
	return entryContent{Pkg: e.pkg.ID, Summary: e.Summary, Labels: e.Labels, Events: e.Events, Wiring: e.Wiring,
		ResultTypes: e.ResultTypes, Exit: e.Exit, Catches: e.Catches, Basis: e.Basis, Module: e.Module, Versions: versionsOrNil(e.Versions),
		Roles: e.Roles, RolesComplete: e.RolesComplete, RolesVariadic: e.RolesVariadic, Beside: e.Beside, Contract: e.Contract, Access: e.Access,
		TextLabels:  e.TextLabels,
		Where:       e.Where,
		ModulePaths: e.ModulePaths, Puts: e.Puts, Language: entryLanguage(e)}
}

// entryLanguage is the language whose code calls entry e's callee: its own, else its package's.
func entryLanguage(e *Entry) model.LanguageID {
	if e.Language != unstatedLanguage || e.pkg == nil {
		return e.Language
	}
	return e.pkg.Language
}

// unstatedLanguage is the zero language: a package or entry that states none.
var unstatedLanguage model.LanguageID

// versionsOrNil is nil for a rule that states no version, so its digest is that of a rule without the field.
func versionsOrNil(v Versions) *Versions {
	if v.IsZero() {
		return nil
	}
	return &v
}

// contentDigest is the digest of a rule's content in a canonical encoding (JSON of its exported fields: pointers are
// followed, never printed as addresses, so equal content has the same digest in every process).
func contentDigest(v any) (model.KeyHash, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return model.KeyHash{}, fmt.Errorf("encoding a catalogue rule for its digest: %w", err)
	}
	return Key(string(b)), nil
}

// addOthers numbers, checks and digests a package's member and file rules (after its entries and tags); every
// invalid rule is reported.
func (c *Catalog) addOthers(p *Package) error {
	var errs []error
	next := uint32(len(p.Entries) + len(p.Tags))
	for i := range p.Members {
		m := &p.Members[i]
		m.rule, m.pkg, next = next, p, next+1
		if err := m.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s member rule %s: %w", p.Name, m.Member, err))
			continue
		}
		if _, dup := c.members[m.Member]; dup {
			errs = append(errs, fmt.Errorf("%w: %s", ErrDuplicate, m.Member))
			continue
		}
		c.members[m.Member] = m
		d, err := contentDigest(struct {
			Pkg model.FrameworkID
			MemberRule
		}{p.ID, *m})
		if err != nil {
			return fmt.Errorf("member rule %s: %w", m.Member, err)
		}
		c.byKey[Key(m.Member.String())] = d
	}
	for i := range p.Files {
		f := &p.Files[i]
		f.rule, f.pkg, next = next, p, next+1
		if err := f.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s file rule for %s: %w", p.Name, f.Requires, err))
			continue
		}
		c.files = append(c.files, f)
		d, err := contentDigest(struct {
			Pkg model.FrameworkID
			FileRule
		}{p.ID, *f})
		if err != nil {
			return fmt.Errorf("file rule for %s: %w", f.Requires, err)
		}
		f.digest = d
	}
	next, err := c.addTables(p, next)
	if err != nil {
		errs = append(errs, err)
	}
	if err := c.addNames(p, next); err != nil {
		errs = append(errs, err)
	}
	if err := c.addInterfaces(p, next+uint32(len(p.Names))); err != nil {
		errs = append(errs, err)
	}
	if err := c.addDocs(p, next+uint32(len(p.Names)+len(p.Interfaces))); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// fileKeys digests the file rules under one key per required dependency (a unit reading the conventions of a
// dependency records it), of their contents in content order: never of a rule's position.
func (c *Catalog) fileKeys() {
	digs := map[string][]string{}
	for _, f := range c.files {
		digs[f.Requires] = append(digs[f.Requires], string(f.digest[:]))
	}
	for req, ds := range digs {
		sort.Strings(ds)
		var d model.KeyHash
		for _, x := range ds {
			d = Key(string(d[:]) + x)
		}
		c.byKey[Key("files:"+req)] = d
	}
}
