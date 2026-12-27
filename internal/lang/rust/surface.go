package rust

import (
	"crypto/sha256"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// secSurface holds a library unit's export surface (a surfaceRecord); secEnv its signatures (an envRecord).
const (
	secSurface = secResolve + 1
	secEnv     = secResolve + 2
)

// surface is a library crate's export surface: per module and enum reachable from its root along pub names, the
// pub names it holds and what each denotes (declaring crate and path). Dependent units resolve paths into the
// crate through it, as the crate's users can.
type surface struct {
	crate      string
	containers map[string]map[string][]entry
	// macros are the containers holding an item-position macro invocation: a name missing there may be one the
	// macro declares (Open UnexpandedMacro, never a refusal)
	macros map[string]bool
	// rules are the crate's #[macro_export] macro_rules! macros, by name (their $crate is the crate)
	rules map[string]*macroDef
	hash  [32]byte
	// envDoc is a workspace library unit's signatures (its env) in the shape codec's form, envHash its identity;
	// nil for a surface of the shapes (std, stubs), whose env the unit's shapes hold
	envDoc  []byte
	envHash [32]byte
}

// envRecord is a library unit's env in the store layout: one shape record (shape_codec.go) holding the env only (its
// surface is the unit's surfaceRecord).
type envRecord struct {
	Doc []uint8
}

// encodeEnv adds a library unit's env to its output: what a dependent's bodies read of the crate (functions,
// methods, fields, impls, traits, bounds, associated types), as std's and the stubs' shapes carry theirs.
func encodeEnv(b *store.Builder, crate, version string, e *env) error {
	doc, err := encodeShape(&shapeCrate{name: crate, version: version, surface: &surface{}, env: e})
	if err != nil {
		return fmt.Errorf("the env of %s: %w", crate, err)
	}
	return b.Add(secEnv, 0, 0, &envRecord{Doc: doc})
}

// workspaceEnv decodes the env a workspace dependency's surface carries.
func (s *surface) workspaceEnv() (*env, error) {
	sc, err := decodeShape(s.envDoc)
	if err != nil {
		return nil, fmt.Errorf("the env of %s: %w", s.crate, err)
	}
	if sc.name != s.crate {
		return nil, fmt.Errorf("%w: the env of %s names crate %s", store.ErrCorrupt, s.crate, sc.name)
	}
	return sc.env, nil
}

// exportSurface walks the crate from its root along pub bindings (declarations and pub use re-exports, globs
// included): every container reached is listed with its pub names, and every declaration of this crate reached is
// nameable from outside the crate (the returned set of declaring paths).
func (t *crateTable) exportSurface() (s *surface, outside map[string]bool) {
	s = &surface{crate: t.unitID, containers: map[string]map[string][]entry{}, macros: map[string]bool{}}
	outside = map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		if _, done := s.containers[path]; done {
			return
		}
		names := map[string][]entry{}
		s.containers[path] = names
		if c, ok := t.containers[path]; ok && c.macros {
			s.macros[path] = true
		}
		for _, name := range t.names(path, map[string]bool{}) {
			for _, e := range t.lookup(path, name, nsAll) {
				if e.vis != visPub {
					continue
				}
				names[name] = append(names[name], e)
				if e.crate != t.unitID {
					continue
				}
				outside[e.path] = true
				if e.kind == eMod || e.kind == eEnum {
					visit(e.path)
				}
			}
		}
	}
	visit("")
	return s, outside
}

// names are the names a container of this crate may hold: its items, its explicit imports and the names its glob
// imports bring (from this crate's containers or a surface), sorted.
func (t *crateTable) names(path string, seen map[string]bool) []string {
	if seen[path] {
		return nil
	}
	seen[path] = true
	set := map[string]bool{}
	c, ok := t.containers[path]
	if !ok {
		return nil
	}
	for n := range c.entries {
		set[n] = true
	}
	for _, u := range c.uses {
		if u.name != "_" {
			set[u.name] = true
		}
	}
	for _, g := range c.globs {
		for _, target := range t.resolveUse(g) {
			switch {
			case target.crate == t.unitID:
				for _, n := range t.names(target.path, seen) {
					set[n] = true
				}
			case !target.external && t.surfaces[target.crate] != nil:
				for n := range t.surfaces[target.crate].containers[target.path] {
					set[n] = true
				}
			}
		}
	}
	return sortedNames(set)
}

// surfaceRecord is a surface in the store layout.
type surfaceRecord struct {
	Rows struct {
		Container, Name, Crate, Path []model.StrIx
		Kind, NS, External           []uint8
	}
	Macros  []model.StrIx                      // the containers holding an item-position macro invocation
	Rules   struct{ Name, Text []model.StrIx } // the crate's #[macro_export] macros: name and definition text
	Strings model.Strings
}

// encode adds the surface to a unit's output.
func (s *surface) encode(b *store.Builder) error {
	r := &surfaceRecord{}
	in := model.NewInterner(&r.Strings)
	for _, c := range sortedNames(s.containers) {
		names := s.containers[c]
		for _, n := range sortedNames(names) {
			for _, e := range names[n] {
				x := &r.Rows
				x.Container, x.Name = append(x.Container, in.Intern(c)), append(x.Name, in.Intern(n))
				x.Crate, x.Path = append(x.Crate, in.Intern(e.crate)), append(x.Path, in.Intern(e.path))
				x.Kind, x.NS, x.External = append(x.Kind, uint8(e.kind)), append(x.NS, uint8(e.ns)), append(x.External, b2u(e.external))
			}
		}
	}
	for _, c := range sortedNames(s.macros) {
		r.Macros = append(r.Macros, in.Intern(c))
	}
	for _, n := range sortedNames(s.rules) {
		r.Rules.Name, r.Rules.Text = append(r.Rules.Name, in.Intern(n)), append(r.Rules.Text, in.Intern(s.rules[n].text))
	}
	return b.Add(secSurface, 0, 0, r)
}

// viewSurface reads a unit's surface from its output; ok is false for a unit with none (not a library).
func viewSurface(out []byte) (*surface, bool, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, false, err
	}
	i, ok := b.First(secSurface)
	if !ok {
		return nil, false, nil
	}
	data, err := b.Section(i)
	if err != nil {
		return nil, false, err
	}
	var r surfaceRecord
	if err := b.View(i, secSurface, &r); err != nil {
		return nil, false, err
	}
	rr, ok := b.First(secResolve)
	if !ok {
		return nil, false, fmt.Errorf("%w: a surface without its resolve record", store.ErrCorrupt)
	}
	var rec resolveRecord
	if err := b.View(rr, secResolve, &rec); err != nil {
		return nil, false, err
	}
	t := &strTable{s: &r.Strings}
	s := &surface{crate: (&strTable{s: &rec.Strings}).at(rec.Head.ID), containers: map[string]map[string][]entry{}, macros: map[string]bool{},
		hash: sha256.Sum256(data)}
	for _, c := range r.Macros {
		s.macros[t.at(c)] = true
	}
	rules, err := readRules(s.crate, r.Rules.Name, r.Rules.Text, t.at)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %w", store.ErrCorrupt, err)
	}
	s.rules = rules
	ei, ok := b.First(secEnv)
	if !ok {
		return nil, false, fmt.Errorf("%w: a surface of %s without its env", store.ErrCorrupt, s.crate)
	}
	var er envRecord
	if err := b.View(ei, secEnv, &er); err != nil {
		return nil, false, err
	}
	s.envDoc = append([]byte(nil), er.Doc...)
	s.envHash = sha256.Sum256(s.envDoc)
	x := &r.Rows
	for k := range x.Name {
		c := t.at(x.Container[k])
		if s.containers[c] == nil {
			s.containers[c] = map[string][]entry{}
		}
		n := t.at(x.Name[k])
		s.containers[c][n] = append(s.containers[c][n], entry{kind: entryKind(x.Kind[k]), ns: ns(x.NS[k]), crate: t.at(x.Crate[k]),
			path: t.at(x.Path[k]), vis: visPub, external: x.External[k] == 1})
	}
	return s, true, t.err
}

// depSurfaces reads the surfaces of a unit's dependency units, by crate identity.
func depSurfaces(deps []run.Result) (map[string]*surface, error) {
	out := map[string]*surface{}
	for _, d := range deps {
		if d.State == run.StateFailed {
			continue // its crate's paths stay unresolved: Open, MissingDependency
		}
		s, ok, err := viewSurface(d.Output)
		if err != nil {
			return nil, fmt.Errorf("dependency %s: %w", d.ID.Name, err)
		}
		if ok {
			out[s.crate] = s
		}
	}
	return out, nil
}

// surfaceDigest is what a unit reads of its dependencies' surfaces and envs (an input of its keys), in crate order:
// a dependency's body edit that changes neither leaves the unit's keys as they were.
func surfaceDigest(ss map[string]*surface) []byte {
	var out []byte
	keys := make([]string, 0, len(ss))
	for k := range ss {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h, eh := ss[k].hash, ss[k].envHash
		out = append(append(append(out, k...), h[:]...), eh[:]...)
	}
	return out
}
