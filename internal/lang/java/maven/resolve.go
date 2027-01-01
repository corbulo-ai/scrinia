package maven

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// The bounds of one resolution. The largest builds known have some 1,500 libraries; a chain of parents has seldom more than six.
const (
	maxLibraries = 4000
	maxParents   = 24
	maxImports   = 400 // imported lists of versions below one pom
	maxExpand    = 32  // a property in a property
)

// Library is an artifact whose classes the program is compiled with.
type Library struct {
	Coord
	// Hash is the "sha256:<hex>" that the checkout states for the jar; "" where it states none.
	Hash string
}

// Unresolved is a library, or a part of a build, of which the files do not say what it is, and why.
type Unresolved struct {
	Name, Why string
}

// Resolution is what the files of a checkout say of its libraries, with what is known of the repository so far.
type Resolution struct {
	// Libraries are the class path, one version of each artifact, nearest first.
	Libraries []Library
	// Need are the poms of the repository without which the answer is not whole.
	Need []Coord
	// Read are the poms of the repository that the answer is made from.
	Read []Coord
	// Unresolved are named once each, in order.
	Unresolved []Unresolved
}

// Repository gives the pom of a version, as the repository has it. known is false where it was not asked yet; absent is why there is none.
type Repository func(c Coord) (pom []byte, absent string, known bool)

// resolver resolves the poms of one checkout.
type resolver struct {
	repo    Repository
	checked map[string]*pom   // the checkout's, by path
	at      map[string]string // the checkout's, by module: its path
	remote  map[Coord]*pom    // the repository's, parsed
	models  map[string]*model // effective models by path, or by coordinate
	need    map[Coord]bool
	out     Resolution
	said    map[string]bool
}

// model is a pom with what it inherits.
type model struct {
	Coord
	packaging string
	props     properties
	deps      []dependency
	managed   map[string]dependency
	whole     bool // all it is made from was there
}

func (r *resolver) tell(name, format string, args ...any) {
	u := Unresolved{Name: name, Why: fmt.Sprintf(format, args...)}
	if k := u.Name + "\x00" + u.Why; !r.said[k] {
		r.said[k] = true
		r.out.Unresolved = append(r.out.Unresolved, u)
	}
}

func (r *resolver) wants(c Coord) {
	if !r.need[c] {
		r.need[c] = true
		r.out.Need = append(r.out.Need, c)
	}
}

// fromRepository is the pom of c; nil where it is not there (told), or not known yet (Need).
func (r *resolver) fromRepository(c Coord) *pom {
	if p, ok := r.remote[c]; ok {
		return p
	}
	if !c.valid() {
		r.tell(c.Module(), "its version %q is not written out", c.Version)
		return nil
	}
	b, absent, known := r.repo(c)
	if !known {
		r.wants(c)
		return nil
	}
	r.remote[c] = nil
	r.out.Read = append(r.out.Read, c)
	if absent != "" {
		r.tell(c.String(), "%s", absent)
		return nil
	}
	p, err := parse(b)
	if err != nil {
		r.tell(c.String(), "its pom is not read: %v", err)
		return nil
	}
	r.remote[c] = p
	return p
}

// assumed is the version of c that the folders of this machine have, where the file that states it is not there, and "" where they have none
// or were not asked yet. Either is told: a library left out without a word would be met as a type that nobody knows.
func (r *resolver) assumed(c Coord) string {
	c.Version = lang.MavenAnyVersion
	if !c.valid() {
		r.tell(c.Module(), "no file that is here states its version")
		return ""
	}
	b, absent, known := r.repo(c)
	if !known {
		r.wants(c)
		return ""
	}
	if _, ok := r.remote[c]; !ok {
		r.remote[c] = nil
		r.out.Read = append(r.out.Read, c)
	}
	if absent != "" {
		r.tell(c.Module(), "no file that is here states its version, and no Maven or Gradle folder on this machine has it")
		return ""
	}
	p, err := parse(b)
	if err != nil {
		r.tell(c.Module(), "what is held of its version is not read: %v", err)
		return ""
	}
	r.tell(c.Module(), "no file that is here states its version: %s is assumed, the newest in the Maven and Gradle folders of this machine", p.Version)
	return p.Version
}

// modelOf is pom p, at path at of the checkout ("" for one of the repository), with what it inherits from its parents and imports.
func (r *resolver) modelOf(id string, at string, p *pom) *model {
	if m, ok := r.models[id]; ok {
		return m // nil while it is being made: a list that imports itself adds nothing
	}
	r.models[id] = nil
	chain, whole := []*pom{p}, true
	for cur, dir := p, at; cur.Parent != nil; {
		if len(chain) > maxParents {
			r.tell(id, "more than %d parents", maxParents)
			whole = false
			break
		}
		next, nextAt := r.parentOf(cur, dir)
		if next == nil {
			whole = false
			break
		}
		if slices.Contains(chain, next) {
			r.tell(id, "it is its own parent")
			whole = false
			break
		}
		chain = append(chain, next)
		cur, dir = next, nextAt
	}
	m := &model{props: properties{}, managed: map[string]dependency{}, whole: whole, packaging: p.Packaging}
	m.Group, m.Artifact, m.Version = p.Group, p.Artifact, p.Version
	for i := 1; i < len(chain) && (m.Group == "" || m.Version == ""); i++ {
		m.Group, m.Version = or(m.Group, chain[i].Group), or(m.Version, chain[i].Version)
	}
	if p.Parent != nil {
		m.Group, m.Version = or(m.Group, p.Parent.Group), or(m.Version, p.Parent.Version)
	}
	// the nearest pom's word counts: from the farthest parent to the pom itself
	for i := len(chain) - 1; i >= 0; i-- {
		c := chain[i]
		for k, v := range c.Properties {
			m.props[k] = v
		}
		for _, f := range active(c) {
			for k, v := range f.Properties {
				m.props[k] = v
			}
		}
	}
	for k, v := range map[string]string{"groupId": m.Group, "artifactId": m.Artifact, "version": m.Version} {
		m.props["project."+k], m.props["pom."+k] = v, v
	}
	if p.Parent != nil {
		m.props["project.parent.version"], m.props["project.parent.groupId"] = p.Parent.Version, p.Parent.Group
	}
	m.Group, m.Version = m.expand(m.Group), m.expand(m.Version)
	m.props["project.groupId"], m.props["project.version"] = m.Group, m.Version
	byKey := map[string]int{}
	var imports []dependency
	for _, c := range chain {
		managed, deps := c.Managed, c.Deps
		for _, f := range active(c) {
			managed, deps = append(slices.Clone(managed), f.Managed...), append(slices.Clone(deps), f.Deps...)
		}
		for _, d := range managed {
			d = m.expanded(d)
			if d.Scope == "import" {
				imports = append(imports, d)
			} else if _, ok := m.managed[d.key()]; !ok {
				m.managed[d.key()] = d
			}
		}
		for _, d := range deps {
			d = m.expanded(d)
			if _, ok := byKey[d.key()]; !ok {
				byKey[d.key()] = len(m.deps)
				m.deps = append(m.deps, d)
			}
		}
	}
	for i, d := range imports {
		if i >= maxImports {
			r.tell(id, "more than %d imported lists of versions", maxImports)
			break
		}
		bom := r.repositoryOrCheckout(Coord{d.Group, d.Artifact, d.Version})
		if bom == nil {
			m.whole = false
			continue
		}
		for k, v := range bom.managed {
			if _, ok := m.managed[k]; !ok {
				m.managed[k] = v
			}
		}
		m.whole = m.whole && bom.whole
	}
	r.models[id] = m
	return m
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// active are the profiles that a build without options uses. One that is switched on by the machine or an option is told by modules.
func active(p *pom) (out []profile) {
	for _, f := range p.Profiles {
		if strings.TrimSpace(f.Default) == "true" {
			out = append(out, f)
		}
	}
	return out
}

// repositoryOrCheckout is the model of c: of the checkout's own pom of that module, else of the repository's.
func (r *resolver) repositoryOrCheckout(c Coord) *model {
	if at, ok := r.at[c.Module()]; ok {
		return r.modelOf(at, at, r.checked[at])
	}
	p := r.fromRepository(c)
	if p == nil {
		return nil
	}
	return r.modelOf(c.String(), "", p)
}

// parentOf is the parent of pom p at path at, and its path in the checkout ("" for the repository's): where its relativePath leads, when
// that is the parent it names, else the checkout's pom of that module, else the repository's.
func (r *resolver) parentOf(p *pom, at string) (*pom, string) {
	named := p.Parent
	if at != "" {
		rel := "../pom.xml"
		if named.Path != nil {
			rel = strings.TrimSpace(*named.Path)
		}
		if rel != "" {
			to := path.Join(path.Dir(at), rel)
			if path.Ext(to) != ".xml" {
				to = path.Join(to, "pom.xml")
			}
			if q := r.checked[to]; q != nil && q.Artifact == named.Artifact {
				return q, to
			}
		}
		if to, ok := r.at[named.Group+":"+named.Artifact]; ok {
			return r.checked[to], to
		}
	}
	return r.fromRepository(Coord{named.Group, named.Artifact, named.Version}), ""
}

// expand puts the values of m's properties in place of ${name}. What no file states stays as it is written.
func (m *model) expand(s string) string {
	for n := 0; n < maxExpand && strings.Contains(s, "${"); n++ {
		i := strings.LastIndex(s, "${")
		j := strings.IndexByte(s[i:], '}')
		if j < 0 {
			return s
		}
		v, ok := m.props[s[i+2:i+j]]
		if !ok || len(s)+len(v) > maxPom {
			return s
		}
		s = s[:i] + v + s[i+j+1:]
	}
	return s
}

func (m *model) expanded(d dependency) dependency {
	for _, s := range []*string{&d.Group, &d.Artifact, &d.Version, &d.Type, &d.Classifier, &d.Scope, &d.Optional} {
		*s = m.expand(*s)
	}
	return d
}

// edge is a dependency met on the way from a module of the program.
type edge struct {
	dependency
	depth int
	whole bool     // all that the pom which names it is made from was there
	not   []string // the modules excluded on the way to it, "group:artifact", either of them "*"
}

func excluded(not []string, d *dependency) bool {
	return slices.ContainsFunc(not, func(x string) bool {
		g, a, _ := strings.Cut(x, ":")
		return (g == "*" || g == d.Group) && (a == "*" || a == d.Artifact)
	})
}

// module adds the libraries that module m of the program is compiled with: what it names, and what these name in turn, the nearest version
// of each first; its managed versions count for all of them.
func (r *resolver) module(m *model, add func(Coord)) {
	queue := make([]edge, 0, len(m.deps))
	for _, d := range m.deps {
		queue = append(queue, edge{dependency: d, depth: 1, whole: m.whole})
	}
	met := map[string]bool{m.Module(): true}
	for n := 0; n < len(queue); n++ {
		e := queue[n]
		if n > maxLibraries {
			r.tell(m.Module(), "more than %d libraries", maxLibraries)
			return
		}
		mg, managed := m.managed[e.key()]
		if managed && (e.Version == "" || e.depth > 1) && mg.Version != "" {
			e.Version = mg.Version
		}
		if managed && (e.Scope == "" || e.depth > 1 && mg.Scope != "") {
			e.Scope = mg.Scope
		}
		if managed {
			e.Exclusions = append(slices.Clone(e.Exclusions), mg.Exclusions...)
		}
		switch {
		case e.Scope != "" && e.Scope != "compile" && (e.Scope != "provided" || e.depth > 1),
			e.depth > 1 && e.Optional == "true", excluded(e.not, &e.dependency), met[e.Group+":"+e.Artifact+":"+e.Classifier]:
			if e.Scope == "system" {
				r.tell(e.Group+":"+e.Artifact, "a file of the machine, not of a repository")
			}
			continue
		}
		c := Coord{e.Group, e.Artifact, exact(e.Version)}
		met[e.Group+":"+e.Artifact+":"+e.Classifier] = true
		own := r.at[c.Module()] != ""
		switch {
		case own:
		case c.Version == "" && !e.whole: // a parent or a list that states it is not there
			if c.Version = r.assumed(c); c.Version == "" {
				continue
			}
		case !c.valid():
			r.tell(c.Module(), "its version %q is not written out", e.Version)
			continue
		case e.Classifier != "":
			r.tell(c.String()+":"+e.Classifier, "a jar with a classifier")
			continue
		}
		of := r.repositoryOrCheckout(c)
		if !own && (e.Type == "" || e.Type == "jar" || e.Type == "bundle" || e.Type == "ejb") && (of == nil || of.packaging != "pom") {
			add(c)
		}
		if of == nil {
			continue
		}
		not := slices.Clone(e.not)
		for _, x := range e.Exclusions {
			not = append(not, x.Group+":"+x.Artifact)
		}
		for _, d := range of.deps {
			if d.Version == "" || d.Scope == "" {
				if g, ok := of.managed[d.key()]; ok {
					d.Version, d.Scope = or(d.Version, g.Version), or(d.Scope, g.Scope)
					d.Exclusions = append(slices.Clone(d.Exclusions), g.Exclusions...)
				}
			}
			queue = append(queue, edge{dependency: d, depth: e.depth + 1, not: not, whole: m.whole && of.whole})
		}
	}
}

// exact is the version that v asks for: v itself, the one that a range of one version names, or v as it is written where it is a range of
// several (which is then no valid version: what it means is for the repository to say).
func exact(v string) string {
	if s, ok := strings.CutPrefix(v, "["); ok && strings.HasSuffix(s, "]") && !strings.Contains(s, ",") {
		return strings.TrimSuffix(s, "]")
	}
	return v
}

// Resolve says which libraries the checkout whose files are given by path uses. A file that is none of Maven's or Gradle's is ignored.
func Resolve(files map[string][]byte, repo Repository) *Resolution {
	r := &resolver{repo: repo, checked: map[string]*pom{}, at: map[string]string{}, remote: map[Coord]*pom{}, models: map[string]*model{},
		need: map[Coord]bool{}, said: map[string]bool{}}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.SortFunc(paths, func(a, b string) int { // the poms above others first
		if d := strings.Count(a, "/") - strings.Count(b, "/"); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	var poms []string
	for _, p := range paths {
		if path.Base(p) != "pom.xml" {
			continue
		}
		x, err := parse(files[p])
		if err != nil {
			r.tell(p, "it is not read: %v", err)
			continue
		}
		r.checked[p] = x
		poms = append(poms, p)
		g := x.Group
		if g == "" && x.Parent != nil {
			g = x.Parent.Group
		}
		if _, ok := r.at[g+":"+x.Artifact]; !ok {
			r.at[g+":"+x.Artifact] = p
		}
	}
	u := &union{r: r, version: map[string]string{}, other: map[string][]string{}}
	for _, p := range poms {
		m := r.modelOf(p, p, r.checked[p])
		if m == nil {
			continue
		}
		for _, f := range r.checked[p].Profiles {
			if strings.TrimSpace(f.Default) != "true" && len(f.Deps) > 0 {
				r.tell(p, "the %d dependencies of profile %q, which an option or the machine switches on", len(f.Deps), f.ID)
			}
		}
		r.module(m, u.add)
	}
	r.gradle(paths, files, u.add)
	u.end(hashes(r, paths, files))
	return &r.out
}

// union is the one class path of all modules: of an artifact that they use in several versions, the highest.
type union struct {
	r       *resolver
	order   []string
	version map[string]string
	other   map[string][]string
}

func (u *union) add(c Coord) {
	m := c.Module()
	had, ok := u.version[m]
	switch {
	case !ok:
		u.order = append(u.order, m)
		u.version[m] = c.Version
	case had == c.Version || slices.Contains(u.other[m], c.Version):
	case compareVersions(c.Version, had) > 0:
		u.version[m] = c.Version
		u.other[m] = append(u.other[m], had)
	default:
		u.other[m] = append(u.other[m], c.Version)
	}
}

func (u *union) end(hash map[Coord]string) {
	for i, m := range u.order {
		if i == maxLibraries {
			u.r.tell("the program", "more than %d libraries", maxLibraries)
			return
		}
		g, a, _ := strings.Cut(m, ":")
		c := Coord{g, a, u.version[m]}
		u.r.out.Libraries = append(u.r.out.Libraries, Library{Coord: c, Hash: hash[c]})
		for _, v := range u.other[m] {
			u.r.tell(m+":"+v, "%s is read for all modules", c.Version)
		}
	}
}
