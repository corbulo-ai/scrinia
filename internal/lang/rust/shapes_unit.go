package rust

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"

	"github.com/corbulo-ai/scrinia/internal/lang/rust/shapes"
)

// unitShapes is what one unit reads of the shapes: the surfaces and signatures of std's crates, of the held crates
// its Cargo.lock selects (library_held.go: real source wins), and of the stubs of its other registry dependencies,
// chosen by its Cargo.lock: the locked version's stub (exact), else one of the same major line, else one of another
// major line — both typed but Open StubVersion (the version is assumed).
type unitShapes struct {
	set      *shapeSet
	surfaces map[string]*surface
	envs     map[string]*env
	assumed  map[string]string // crate identity → the stub version used for another locked version ("" locked)
	chosen   []string          // the chosen stubs (name@version), a key input
	direct   []stubDep         // the unit's own registry dependencies a held crate or a stub serves: its external rows
	held     []*heldCrate      // the unit's own registry dependencies read from their held source (addHeld)
	heldRow  []int             // per held dependency, its row in direct
}

// stubDep is a registry dependency of the unit a held crate or a stub serves (store.ExternalImports): the crate, the
// version read, the version the lockfile locks ("" when it locks none, or several of which none decides) and how
// the version read stands to it; refused, for a held crate, is why its source does not read (its row is Open
// Configuration).
type stubDep struct {
	name, version, locked string
	stand                 uint8
	refused               string
}

// stubCache decodes stub records on first use.
type stubCache struct {
	mu   sync.Mutex
	done map[string]*shapeCrate
}

var stubDecoded = &stubCache{done: map[string]*shapeCrate{}}

// stub returns a stub crate version's shapes, decoded once.
func (s *shapeSet) stub(c *shapes.Crate) (*shapeCrate, error) {
	id := c.Name + "@" + c.Version
	stubDecoded.mu.Lock()
	defer stubDecoded.mu.Unlock()
	if sc, ok := stubDecoded.done[id]; ok {
		return sc, nil
	}
	sc, err := decodeShape(s.stubArt.Record(c))
	if err != nil {
		return nil, fmt.Errorf("stub %s: %w", id, err)
	}
	stubDecoded.done[id] = sc
	return sc, nil
}

// unitShapes chooses unit u's shapes: std's crates always (the sysroot is every crate's), and for each registry
// dependency the artifact holds a stub of, the version its package's Cargo.lock locks.
func (p *plan) unitShapes(u *unit) (*unitShapes, error) {
	s := p.lang.shapes
	us := &unitShapes{set: s, surfaces: map[string]*surface{}, envs: map[string]*env{}, assumed: map[string]string{}}
	for name, c := range s.std {
		us.surfaces[name], us.envs[name] = c.surface, c.env
	}
	pk := u.pkg
	var locked map[string][]string
	if pk.lock != nil {
		locked = map[string][]string{}
		for _, lp := range pk.lock.Packages {
			locked[lp.Name] = append(locked[lp.Name], lp.Version)
		}
	}
	names := map[string]dep{}
	reqs := map[string]map[string]bool{} // package → the major lines its requirements name
	for _, d := range pk.deps {
		if d.path == "" && builds(u.target.kind, d.group) {
			if _, seen := names[d.pkgName]; !seen {
				names[d.pkgName] = d
			}
			if reqs[d.pkgName] == nil {
				reqs[d.pkgName] = map[string]bool{}
			}
			reqs[d.pkgName][major(reqVersion(d.spec.Version))] = true
		}
	}
	for _, name := range sortedNames(names) {
		if len(reqs[name]) > 1 {
			// one package under two keys at two major lines (rand08 and rand09): the shapes key a crate by its
			// package name, so neither is read (Open MissingDependency, never the other version's declarations)
			continue
		}
		if sel, _ := pk.selected(names[name]); sel != nil {
			h, err := p.heldOf(pk.lock, sel)
			if err != nil {
				return nil, err
			}
			if h != nil {
				// the held source of the locked version wins over the stub: its shapes are generated when the unit
				// runs (addHeld); its key holds the version's identity
				us.heldRow = append(us.heldRow, len(us.direct))
				us.held = append(us.held, h)
				us.direct = append(us.direct, stubDep{name: name, version: sel.Version, locked: sel.Version, stand: store.StubExact})
				continue
			}
		}
		vs := s.stubArt.Versions(name)
		if len(vs) == 0 {
			continue
		}
		var want string
		for line := range reqs[name] {
			want = line // one major line: a package required at two is skipped above
		}
		c, assumed := chooseStub(vs, locked[name], want)
		if c == nil {
			continue // no stub of the required line: the crate is not read (Open MissingDependency at its uses)
		}
		sc, err := s.stub(c)
		if err != nil {
			return nil, err
		}
		us.surfaces[name], us.envs[name] = sc.surface, sc.env
		if assumed {
			us.assumed[name] = c.Version
		}
		us.chosen = append(us.chosen, c.Name+"@"+c.Version)
		us.direct = append(us.direct, stubStanding(c, locked[name], assumed))
		if err := us.addDeps(c, assumed); err != nil {
			return nil, err
		}
	}
	return us, nil
}

// addDeps adds the stubs a stub was generated against (its Deps, name@version), transitively: a re-export names its
// declaring crate (serde's Serialize derive is serde_derive's), whose surface and signatures the unit then reads.
// They are not nameable by the unit (its extern prelude is its own dependencies). Under a version-assumed stub they
// are assumed too; a crate a direct dependency already chose keeps that choice.
func (us *unitShapes) addDeps(c *shapes.Crate, assumed bool) error {
	for _, id := range c.Deps {
		name, version, _ := strings.Cut(id, "@")
		if _, ok := us.surfaces[name]; ok {
			continue
		}
		var dc *shapes.Crate
		for _, v := range us.set.stubArt.Versions(name) {
			if v.Version == version {
				dc = v
			}
		}
		if dc == nil {
			return fmt.Errorf("stub %s@%s names dependency %s, which the artifact does not hold", c.Name, c.Version, id)
		}
		sc, err := us.set.stub(dc)
		if err != nil {
			return err
		}
		us.surfaces[name], us.envs[name] = sc.surface, sc.env
		if assumed {
			us.assumed[name] = version
		}
		us.chosen = append(us.chosen, id)
		if err := us.addDeps(dc, assumed); err != nil {
			return err
		}
	}
	return nil
}

// stubStanding is how stub c, chosen for a crate the lockfile locks at the given versions, stands to the locked
// version (store.StubExact, StubSameMajor, StubOther): the locked version is the one c is, else the one of c's major
// line, else the only one locked.
func stubStanding(c *shapes.Crate, locked []string, assumed bool) stubDep {
	d := stubDep{name: c.Name, version: c.Version, stand: store.StubOther}
	if !assumed {
		d.locked, d.stand = c.Version, store.StubExact
		return d
	}
	for _, l := range locked {
		if major(l) == major(c.Version) {
			d.locked, d.stand = l, store.StubSameMajor
			return d
		}
	}
	if len(locked) == 1 {
		d.locked = locked[0]
	}
	return d
}

// chooseStub picks the stub version for a crate the lockfile locks at the given versions: the locked one, else the
// nearest of the same major line (the lowest above the locked version, else the highest below it), else the highest
// of any (assumed is set for either of the last two). With no locked version (no lockfile, or one that does not
// list the crate), the highest of the major line the manifest's requirement names (want, as major reads it: a "0.7"
// requirement never reads 0.8's API), assumed; none when no stub of that line is held (the crate is not read). A
// requirement naming no line ("*", none) takes the highest of any.
func chooseStub(vs []*shapes.Crate, locked []string, want string) (c *shapes.Crate, assumed bool) {
	if len(locked) == 0 && want != "" && want != "*" {
		var best *shapes.Crate
		for _, v := range vs {
			if major(v.Version) == want && (best == nil || versionLess(best.Version, v.Version)) {
				best = v
			}
		}
		return best, true
	}
	for _, l := range locked {
		for _, v := range vs {
			if v.Version == l {
				return v, false
			}
		}
	}
	var above, below, highest *shapes.Crate
	for _, v := range vs {
		if highest == nil || versionLess(highest.Version, v.Version) {
			highest = v
		}
		for _, l := range locked {
			if major(v.Version) != major(l) {
				continue
			}
			switch {
			case versionLess(l, v.Version) && (above == nil || versionLess(v.Version, above.Version)):
				above = v
			case versionLess(v.Version, l) && (below == nil || versionLess(below.Version, v.Version)):
				below = v
			}
		}
	}
	switch {
	case above != nil:
		return above, true
	case below != nil:
		return below, true
	}
	return highest, true
}

// major is a version's major line as Cargo's caret reads it: the first non-zero component and those before it
// (1.2.3 -> 1, 0.4.1 -> 0.4, 0.0.3 -> 0.0.3).
func major(v string) string {
	parts := strings.SplitN(strings.SplitN(v, "-", 2)[0], ".", 3)
	for i, x := range parts {
		if x != "0" {
			return strings.Join(parts[:i+1], ".")
		}
	}
	return v
}

// versionLess compares dotted numeric versions (a pre-release suffix is ignored).
func versionLess(a, b string) bool {
	pa, pb := strings.Split(strings.SplitN(a, "-", 2)[0], "."), strings.Split(strings.SplitN(b, "-", 2)[0], ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, errx := strconv.Atoi(pa[i])
		y, erry := strconv.Atoi(pb[i])
		if errx != nil || erry != nil {
			return pa[i] < pb[i]
		}
		if x != y {
			return x < y
		}
	}
	return len(pa) < len(pb)
}

// stubProv is the provenance of a resolved reference into crate: p, but Open StubVersion when the unit reads the
// crate's stub at a version other than the one its Cargo.lock locks (the version is assumed).
func (x *bx) stubProv(crate string, p model.Provenance) model.Provenance {
	if x.us != nil {
		if _, assumed := x.us.assumed[crate]; assumed {
			return model.ProvOpen(model.BasisTyped, model.ReasonStubVersion)
		}
	}
	return p
}

// externalRows are the unit's stub rows (store.ExternalImports), sorted by crate: per registry dependency of its own a
// stub serves, the stub's version, how it stands to the locked version and that version (the version the catalogue's
// rule sets are chosen by, link's rules).
func externalRows(up *lang.UnitParts, us *unitShapes) {
	rec, in := up.Record()
	ds := append([]stubDep(nil), us.direct...)
	sort.Slice(ds, func(a, b int) bool { return ds[a].name < ds[b].name })
	opt := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	x := &rec.External
	for _, d := range ds {
		x.Path, x.Module = append(x.Path, in.Intern(d.name)), append(x.Module, in.Intern(d.name+"@"+d.version))
		x.Exact, x.Required = append(x.Exact, d.stand), append(x.Required, opt(d.locked))
		x.DepKind, x.DepManifest, x.DepEcosystem = append(x.DepKind, model.ModuleInvalid), append(x.DepManifest, model.NoStr), append(x.DepEcosystem, model.NoStr)
		x.DepName, x.DepVersion, x.DepLocation = append(x.DepName, model.NoStr), append(x.DepVersion, model.NoStr), append(x.DepLocation, model.NoStr)
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		switch {
		case d.refused != "":
			compl, reason = model.CompletenessOpen, model.ReasonConfiguration
		case d.stand != store.StubExact:
			compl, reason = model.CompletenessOpen, model.ReasonStubVersion
		}
		x.Compl, x.Reason = append(x.Compl, compl), append(x.Reason, reason)
	}
}
