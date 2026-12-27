package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Generation is a published generation opened for reading: the manifest is mapped and viewed; the directory and
// parts map on first use. Close unmaps everything; no view may be used after.
type Generation struct {
	Pointer  Pointer
	Manifest ManifestRecord
	src      Source
	mapped   *Mapped
	mu       sync.Mutex
	parts    map[uint32]*Mapped
	derived  map[uint32]*Mapped
	acrosses map[uint32]*Mapped
	dirs     map[uint32]*unitDirs
	declsAt  map[uint32]map[model.KeyHash]declAt // a unit whose link facts are absent: its declarations, read from its file fragments
	views    map[Addr]*Mapped
	origins  map[[2]uint32]fileOrigins // (part, file) → the columns Origin reads, viewed once
	lease    *ReaderLease              // the reader lease OpenReader took; released by Close
	writer   bool                      // opened by a writer (OpenGeneration): it reads a record only under its own code's name
	names    *Names                    // the names its manifest is read by; nil when they are this code's own
	// layouts are the names each layout one of its blobs was written by is read by (nil: this code's own), parsed
	// once; layoutMu guards them apart from mu, which is held while a blob is opened and bound.
	layoutMu sync.Mutex
	layouts  map[[32]byte]*Names
	// other is whether a blob it has read was read by names that are not this code's (OtherNames)
	other atomic.Bool
	// pathRows are the file table's rows by path (fileRows), made once on first use
	pathOnce sync.Once
	pathRows map[string][]int
}

// unitDirs are a unit's part directories, with where each unit-wide callable index lives.
type unitDirs struct {
	parts []*UnitDirectory
	at    map[uint32][2]int // callable index → (part, row of its Callables)
}

// NewPointer is the pointer of a manifest written now.
func NewPointer(project, repository, commit string, manifest Addr) Pointer {
	return Pointer{Project: project, Repository: repository, Commit: commit, Manifest: manifest.String(),
		Format: FormatVersion, Layout: LayoutHash, Model: int(model.ModelVersion), Shape: model.ShapeHash}
}

// Latest returns a repository's newest generation pointer (ErrNotFound if none), or generation n when n > 0.
func Latest(ctx context.Context, src Source, project, repository string, n int) (Pointer, error) {
	ps, err := src.Pointers(ctx, project, repository)
	if err != nil {
		return Pointer{}, err
	}
	for i := len(ps) - 1; i >= 0; i-- {
		if n == 0 || ps[i].Generation == n {
			return ps[i], nil
		}
	}
	return Pointer{}, fmt.Errorf("%w: generation %d of %s/%s", ErrNotFound, n, project, repository)
}

// OpenGeneration maps a generation's manifest (nothing else), for a writer. Like a reader, a writer opens every
// generation that states its names, whatever format, layout or model wrote it, and reads it by those names; only a generation that predates named columns is refused
// (*UnnamedError). What differs is the records it reads: a writer reads a record only under its own code's name.
func OpenGeneration(ctx context.Context, src Source, p Pointer) (*Generation, error) {
	if err := p.Readable(); err != nil {
		return nil, err
	}
	return openGeneration(ctx, src, p, true)
}

func openGeneration(ctx context.Context, src Source, p Pointer, writer bool) (*Generation, error) {
	a, err := ParseAddr(p.Manifest)
	if err != nil {
		return nil, err
	}
	m, err := src.Open(ctx, p.Project, a)
	if err != nil {
		return nil, err
	}
	g := &Generation{Pointer: p, src: src, mapped: m, writer: writer, parts: map[uint32]*Mapped{}, derived: map[uint32]*Mapped{}, acrosses: map[uint32]*Mapped{},
		dirs: map[uint32]*unitDirs{}, declsAt: map[uint32]map[model.KeyHash]declAt{}, views: map[Addr]*Mapped{},
		layouts: map[[32]byte]*Names{}}
	i, ok := m.First(SecManifest)
	if !ok || m.Kind != KindManifest {
		return nil, errors.Join(corrupt("blob %s is not a manifest", a), m.Close())
	}
	if err := g.bindManifest(); err != nil {
		return nil, errors.Join(err, m.Close())
	}
	if err := m.View(i, SecManifest, &g.Manifest); err != nil {
		return nil, errors.Join(err, m.Close())
	}
	return g, nil
}

// Close unmaps the generation's blobs.
func (g *Generation) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	errs := []error{g.mapped.Close(), g.lease.Close()}
	for _, cache := range []map[uint32]*Mapped{g.parts, g.derived, g.acrosses} {
		for _, p := range cache {
			errs = append(errs, p.Close())
		}
	}
	for _, m := range g.views {
		errs = append(errs, m.Close())
	}
	return errors.Join(errs...)
}

// view maps blob a (once) and views its first section of kind sec into v.
func (g *Generation) view(ctx context.Context, a Addr, kind Kind, sec SectionKind, v any) error {
	m, err := g.mapView(ctx, a)
	if err != nil {
		return err
	}
	i, ok := m.First(sec)
	if !ok || m.Kind != kind {
		return corrupt("blob %s is not a %v blob", a, kind)
	}
	return m.View(i, sec, v)
}

// mapView maps blob a once, bound by its layout's names.
func (g *Generation) mapView(ctx context.Context, a Addr) (*Mapped, error) {
	g.mu.Lock()
	m, ok := g.views[a]
	g.mu.Unlock()
	if ok {
		return m, nil
	}
	m, err := g.open(ctx, a)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if prev, dup := g.views[a]; dup {
		return prev, m.Close()
	}
	g.views[a] = m
	return m, nil
}

// FileRow is one row of the file table.
type FileRow struct {
	Path            string
	Unit, Part, Key uint32
}

// Files returns the rows of the generation's path table for path that a unit published (one per unit owning it).
func (g *Generation) Files(_ context.Context, path string) ([]FileRow, error) {
	t := &g.Manifest.Files
	n := len(t.Path)
	if len(t.Unit) != n || len(t.Part) != n || len(t.File) != n {
		return nil, corrupt("file table columns differ")
	}
	var out []FileRow
	for _, i := range g.fileRows(path) {
		if t.Unit[i] != model.NoIndex {
			out = append(out, FileRow{Path: path, Unit: t.Unit[i], Part: t.Part[i], Key: t.File[i]})
		}
	}
	return out, nil
}

// fileRows are the rows of the file table for path, in row order, from a table of them made on first use. No order of
// the table is relied on: one written before a unit's files were merged by path holds a Rust crate's in module order.
func (g *Generation) fileRows(path string) []int {
	g.pathOnce.Do(func() {
		t := &g.Manifest.Files
		g.pathRows = make(map[string][]int, len(t.Path))
		for i, p := range t.Path {
			if int(p) < t.Strings.Len() {
				g.pathRows[t.Strings.At(p)] = append(g.pathRows[t.Strings.At(p)], i)
			}
		}
	})
	return g.pathRows[path]
}

// FileEntry is one row of the generation's file table: a file of the census with what claimed it, its class and
// why it is not indexed (or that it is), and the unit that published it (NoIndex: none).
type FileEntry struct {
	Path            string
	Unit, Part, Key uint32
	Lang            model.LanguageID
	Class           model.CodeClass
	Skip            model.FileSkip
	Size            uint32
	Scope           model.FileScope // what the run's scope says the file is (Invalid: no decision recorded)
	ScopeEntry      uint32          // the row of the manifest's scope table that decided it; NoIndex for none
}

// File returns the file table's rows for path: every file of the census has at least one (file(path));
// none when the census has no such path.
func (g *Generation) File(path string) ([]FileEntry, error) {
	t := &g.Manifest.Files
	n := len(t.Path)
	if len(t.Unit) != n || len(t.Part) != n || len(t.File) != n || len(t.Skip) != n || len(t.Lang) != n || len(t.Class) != n || len(t.Size) != n {
		return nil, corrupt("file table columns differ")
	}
	// A generation written before the scope columns has none of them: its files record no scope decision.
	scoped := len(t.Scope) == n && len(t.ScopeEntry) == n
	if !scoped && (len(t.Scope) != 0 || len(t.ScopeEntry) != 0) {
		return nil, corrupt("file table scope columns differ")
	}
	var out []FileEntry
	for _, i := range g.fileRows(path) {
		e := FileEntry{Path: path, Unit: t.Unit[i], Part: t.Part[i], Key: t.File[i], Lang: t.Lang[i], Class: t.Class[i], Skip: t.Skip[i], Size: t.Size[i],
			ScopeEntry: model.NoIndex}
		if scoped {
			e.Scope, e.ScopeEntry = t.Scope[i], t.ScopeEntry[i]
		}
		out = append(out, e)
	}
	return out, nil
}

// Fragment views the file fragment of a published file row.
func (g *Generation) Fragment(ctx context.Context, f FileRow) (*model.FileFragment, error) {
	p, err := g.part(ctx, f.Part)
	if err != nil {
		return nil, err
	}
	i, ok := p.Find(SecFile, f.Key, 0)
	if !ok {
		return nil, fmt.Errorf("%w: file fragment of %s in part %d", ErrNotFound, f.Path, f.Part)
	}
	var frag model.FileFragment
	return &frag, p.View(i, SecFile, &frag)
}

// FragmentBytes is the stored length of file f's fragment section (what a reader of the fragment maps), and false
// when its part holds none (a file its unit did not translate, as one whose parse failed: no callable is in it).
func (g *Generation) FragmentBytes(ctx context.Context, f FileRow) (n int64, ok bool, err error) {
	p, err := g.part(ctx, f.Part)
	if err != nil {
		return 0, false, err
	}
	i, found := p.Find(SecFile, f.Key, 0)
	if !found {
		return 0, false, nil
	}
	return int64(p.Entries()[i].Length), true, nil
}

// CallableRow is one callable of a unit, with its part as a row of the generation's PartTable.
type CallableRow struct {
	Name                  string
	Unit, File, Row, Part uint32
	Line                  uint32
	Key                   model.KeyHash
	Flags                 uint8
	Index                 uint32 // unit-wide callable index (the call layer's row)
}

// Directories views unit u's part directories (mapped on first use).
func (g *Generation) Directories(ctx context.Context, u uint32) ([]*UnitDirectory, error) {
	ds, err := g.unitDirs(ctx, u)
	if err != nil {
		return nil, err
	}
	return ds.parts, nil
}

func (g *Generation) unitDirs(ctx context.Context, u uint32) (*unitDirs, error) {
	g.mu.Lock()
	ds, ok := g.dirs[u]
	g.mu.Unlock()
	if ok {
		return ds, nil
	}
	t := &g.Manifest.Units
	if int(u) >= len(t.PartFirst) {
		return nil, corrupt("no unit %d", u)
	}
	if err := g.linkAbsent(u); err != nil {
		return nil, err
	}
	ds = &unitDirs{at: map[uint32][2]int{}}
	first, n := t.PartFirst[u], t.PartCount[u]
	if int(first+n) > len(g.Manifest.Parts.Directory) {
		return nil, corrupt("unit %d names parts past the part table", u)
	}
	for k := first; k < first+n; k++ {
		d := &UnitDirectory{}
		if err := g.view(ctx, g.Manifest.Parts.Directory[k], KindDirectory, SecUnitDir, d); err != nil {
			return nil, err
		}
		if err := checkDirectory(d); err != nil {
			return nil, err
		}
		for r, i := range d.Callables.Index {
			ds.at[i] = [2]int{len(ds.parts), r}
		}
		ds.parts = append(ds.parts, d)
	}
	g.mu.Lock()
	g.dirs[u] = ds
	g.mu.Unlock()
	return ds, nil
}

func checkDirectory(d *UnitDirectory) error {
	c := &d.Callables
	n := len(c.Key)
	if len(c.Index) != n || len(c.Name) != n || len(c.File) != n || len(c.Row) != n || len(c.Line) != n || len(c.Flags) != n ||
		len(c.Parent) != n {
		return corrupt("unit directory callable columns differ")
	}
	for _, x := range c.Name {
		if int(x) >= d.Strings.Len() {
			return corrupt("unit directory names a missing string")
		}
	}
	for _, p := range c.Parent {
		if p != model.NoIndex && int(p) >= n {
			return corrupt("unit directory closure parent %d of %d callables", p, n)
		}
	}
	k := &d.Decls
	if len(k.File) != len(k.Key) || len(k.Decl) != len(k.Key) || len(k.Callable) != len(k.Key) {
		return corrupt("unit directory declaration columns differ")
	}
	return nil
}

// Callable returns unit u's callable of unit-wide index i.
func (g *Generation) Callable(ctx context.Context, u, i uint32) (CallableRow, error) {
	ds, err := g.unitDirs(ctx, u)
	if err != nil {
		return CallableRow{}, err
	}
	at, ok := ds.at[i]
	if !ok {
		return CallableRow{}, corrupt("no callable %d in unit %d", i, u)
	}
	d := ds.parts[at[0]]
	c, r := &d.Callables, at[1]
	part, err := u32(int(g.Manifest.Units.PartFirst[u])+at[0], "parts")
	if err != nil {
		return CallableRow{}, err
	}
	return CallableRow{Name: d.Strings.At(c.Name[r]), Unit: u, File: c.File[r], Row: c.Row[r], Part: part, Line: c.Line[r],
		Key: c.Key[r], Flags: c.Flags[r], Index: i}, nil
}

// Callables returns unit's callables named name and their closures (by the directory's parent rows, a fact of
// the language), in file row order.
func (g *Generation) Callables(ctx context.Context, unit uint32, name string) ([]CallableRow, error) {
	ds, err := g.unitDirs(ctx, unit)
	if err != nil {
		return nil, err
	}
	var out []CallableRow
	for _, d := range ds.parts {
		c := &d.Callables
		for _, r := range withClosures(c, &d.Strings, name) {
			row, err := g.Callable(ctx, unit, c.Index[r])
			if err != nil {
				return nil, err
			}
			out = append(out, row)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].File < out[j].File || out[i].File == out[j].File && out[i].Row < out[j].Row
	})
	return out, nil
}

// withClosures returns the directory rows of the callables named name and of every closure whose chain of
// enclosing callables reaches one of them.
func withClosures(c *model.DirCallables, s *model.Strings, name string) []int {
	named := map[int]bool{}
	for r := sort.Search(len(c.Name), func(i int) bool { return s.At(c.Name[i]) >= name }); r < len(c.Name) && s.At(c.Name[r]) == name; r++ {
		named[r] = true
	}
	if len(named) == 0 {
		return nil
	}
	var out []int
	for r := range c.Name {
		for p := r; ; {
			if named[p] {
				out = append(out, r)
				break
			}
			up := c.Parent[p]
			if up == model.NoIndex {
				break
			}
			p = int(up)
		}
	}
	return out
}

// UnitOfDir returns the unit number of (package identity, configuration, variant, directory).
func (g *Generation) UnitOfDir(path, config, variant, dir string) (uint32, bool) {
	return g.Manifest.Units.Row(&g.Manifest.Strings, path, config, variant, dir)
}
