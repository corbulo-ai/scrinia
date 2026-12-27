package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Line is the 1-based source line of a site inside callable c's body (body sites count from the callable's start).
func (g *Generation) Line(ctx context.Context, c CallableRow, site model.Site) (uint32, error) {
	origin, lines, err := g.Origin(ctx, c)
	if err != nil {
		return 0, err
	}
	off := origin + site.Start
	return u32(sort.Search(len(lines), func(i int) bool { return lines[i] > off }), "lines")
}

// Origin is the file offset callable c's body sites count from (a body site s spans file bytes
// [origin+s.Start, origin+s.End)) and the line starts of its file.
func (g *Generation) Origin(ctx context.Context, c CallableRow) (origin uint32, lineStarts []uint32, err error) {
	f, err := g.fileOrigins(ctx, c)
	if err != nil {
		return 0, nil, err
	}
	if int(c.Row) >= len(f.decl) || int(f.decl[c.Row]) >= f.declSites {
		return 0, nil, corrupt("callable row %d of file %d", c.Row, c.File)
	}
	return f.bodyStart[c.Row], f.lineStarts, nil
}

// fileOrigins are the columns of a file fragment Origin reads: its callables' body starts and declarations, how many
// declaration sites it has, and its line starts. They alias the mapped part.
type fileOrigins struct {
	bodyStart  []uint32
	decl       []model.DeclIx
	declSites  int
	lineStarts []uint32
}

// fileOrigins views the file of callable c once per generation: placing every value of one file (a Section shows a
// line for each) reads the fragment's columns once, not once per value.
func (g *Generation) fileOrigins(ctx context.Context, c CallableRow) (fileOrigins, error) {
	key := [2]uint32{c.Part, c.File}
	g.mu.Lock()
	f, ok := g.origins[key]
	g.mu.Unlock()
	if ok {
		return f, nil
	}
	p, err := g.part(ctx, c.Part)
	if err != nil {
		return fileOrigins{}, err
	}
	s, ok := p.Find(SecFile, c.File, 0)
	if !ok {
		return fileOrigins{}, fmt.Errorf("%w: file %d of %s", ErrNotFound, c.File, c.Name)
	}
	var ff model.FileFragment
	if err := p.View(s, SecFile, &ff); err != nil {
		return fileOrigins{}, err
	}
	f = fileOrigins{bodyStart: ff.Callables.BodyStart, decl: ff.Callables.Decl, declSites: len(ff.Decls.Site), lineStarts: ff.LineStarts}
	g.mu.Lock()
	if g.origins == nil {
		g.origins = map[[2]uint32]fileOrigins{}
	}
	g.origins[key] = f
	g.mu.Unlock()
	return f, nil
}

// FieldSets views a unit's field accessor sets (its accessor unit's blob, section SecFieldSets). A unit whose
// accessor unit failed has none: an *AbsentError with the reason.
func (g *Generation) FieldSets(ctx context.Context, u uint32) (*model.FieldAccessorSets, error) {
	t := &g.Manifest.Units
	if int(u) >= len(t.FieldSets) || int(u) >= len(t.FieldSetsAbsent) {
		return nil, corrupt("no unit %d", u)
	}
	if r := t.FieldSetsAbsent[u]; r != model.ReasonInvalid {
		return nil, &AbsentError{What: fmt.Sprintf("field accessor sets of unit %d", u), Reason: r}
	}
	fs := &model.FieldAccessorSets{}
	if err := g.view(ctx, t.FieldSets[u], KindLinks, SecFieldSets, fs); err != nil {
		return nil, err
	}
	n := len(fs.Key)
	if len(fs.Writers) != n || len(fs.Readers) != n || len(fs.WritersCompl) != n || len(fs.WritersReason) != n ||
		len(fs.ReadersCompl) != n || len(fs.ReadersReason) != n {
		return nil, corrupt("field accessor set columns differ")
	}
	return fs, nil
}

// DeclName returns the name of unit u's declaration under key, prefixed by its owner for members ("T.f"); ok is
// false when u declares no such key.
func (g *Generation) DeclName(ctx context.Context, u uint32, key model.KeyHash) (name string, ok bool, err error) {
	ds, err := g.unitDirs(ctx, u)
	var absent *AbsentError
	switch {
	case errors.As(err, &absent):
		ds = &unitDirs{} // its directories are absent: the declaration is read from its file fragments (Declaration)
	case err != nil:
		return "", false, err
	}
	for _, d := range ds.parts {
		k := &d.Decls
		i := sort.Search(len(k.Key), func(i int) bool { return bytes.Compare(k.Key[i][:], key[:]) >= 0 })
		if i < len(k.Key) && k.Key[i] == key {
			if c := k.Callable[i]; c != model.NoIndex {
				r, err := g.Callable(ctx, u, c)
				return r.Name, err == nil, err
			}
			break
		}
	}
	f, x, ok, err := g.Declaration(ctx, u, key)
	if err != nil || !ok {
		return "", false, err
	}
	if f.Decls.Name[x] != model.NoStr {
		name = f.Strings.At(f.Decls.Name[x])
	}
	switch par := f.Decls.Parent[x]; {
	case nestedTypeMember(&f.Decls, x) && f.Decls.Recv[x] != model.NoStr && f.Strings.At(f.Decls.Recv[x]) != "":
		// a member of a type declared inside a type (Solidity's struct in a contract): under the full owner its row
		// states (A.Pos.amount), since the type's own name (Pos) names two contracts' structs of one file alike
		name = f.Strings.At(f.Decls.Recv[x]) + "." + name
	case par != model.NoDecl && int(par) < len(f.Decls.Name) && f.Decls.Name[par] != model.NoStr:
		name = f.Strings.At(f.Decls.Name[par]) + "." + name
	case f.Decls.Recv[x] != model.NoStr:
		// a method declared without a body (no callable row): its receiver names it, as a callable row's name does
		name = f.Strings.At(f.Decls.Recv[x]) + "." + name
	}
	return name, true, nil
}

// declAt is where a declaration of a unit is: its file row (of the manifest's file table) and its row of that
// file's Decls.
type declAt struct {
	file int
	decl model.DeclIx
}

// fragmentDeclaration is Declaration for a unit whose link facts are absent: its declarations by key, read once
// from the unit's published file fragments (one pass over its files, memoised).
func (g *Generation) fragmentDeclaration(ctx context.Context, u uint32, key model.KeyHash) (*model.FileFragment, model.DeclIx, bool, error) {
	t := &g.Manifest.Files
	g.mu.Lock()
	at, built := g.declsAt[u]
	g.mu.Unlock()
	if !built {
		at = map[model.KeyHash]declAt{}
		for fi := range t.Unit {
			if t.Unit[fi] != u {
				continue
			}
			f, err := g.Fragment(ctx, FileRow{Path: t.Strings.At(t.Path[fi]), Unit: u, Part: t.Part[fi], Key: t.File[fi]})
			if err != nil {
				return nil, 0, false, err
			}
			for x, k := range f.Decls.Key {
				if _, dup := at[k]; dup {
					continue
				}
				dx, err := u32(x, "declarations")
				if err != nil {
					return nil, 0, false, err
				}
				at[k] = declAt{file: fi, decl: model.DeclIx(dx)}
			}
		}
		g.mu.Lock()
		g.declsAt[u] = at
		g.mu.Unlock()
	}
	d, ok := at[key]
	if !ok {
		return nil, 0, false, nil
	}
	f, err := g.Fragment(ctx, FileRow{Path: t.Strings.At(t.Path[d.file]), Unit: u, Part: t.Part[d.file], Key: t.File[d.file]})
	if err != nil {
		return nil, 0, false, err
	}
	return f, d.decl, true, nil
}

// Declaration returns unit u's declaration under key: the file fragment declaring it and its row of the fragment's
// Decls; ok is false when u declares no such key. A unit whose link facts are absent (its link unit failed alone;
// a library unit's is unresolved, run.Spec.Library) has no part directories, but its declarations are its
// published file fragments' own: they are read from those, never refused.
func (g *Generation) Declaration(ctx context.Context, u uint32, key model.KeyHash) (f *model.FileFragment, row model.DeclIx, ok bool, err error) {
	ds, err := g.unitDirs(ctx, u)
	var absent *AbsentError
	if errors.As(err, &absent) {
		return g.fragmentDeclaration(ctx, u, key)
	}
	if err != nil {
		return nil, 0, false, err
	}
	for pi, d := range ds.parts {
		k := &d.Decls
		i := sort.Search(len(k.Key), func(i int) bool { return bytes.Compare(k.Key[i][:], key[:]) >= 0 })
		if i >= len(k.Key) || k.Key[i] != key {
			continue
		}
		pr, err := u32(int(g.Manifest.Units.PartFirst[u])+pi, "parts")
		if err != nil {
			return nil, 0, false, err
		}
		p, err := g.part(ctx, pr)
		if err != nil {
			return nil, 0, false, err
		}
		s, ok := p.Find(SecFile, k.File[i], 0)
		if !ok {
			return nil, 0, false, fmt.Errorf("%w: file %d of unit %d", ErrNotFound, k.File[i], u)
		}
		f = &model.FileFragment{}
		if err := p.View(s, SecFile, f); err != nil {
			return nil, 0, false, err
		}
		x := k.Decl[i]
		if int(x) >= len(f.Decls.Name) {
			return nil, 0, false, corrupt("unit %d names declaration %d of %d", u, x, len(f.Decls.Name))
		}
		return f, model.DeclIx(x), true, nil
	}
	return nil, 0, false, nil
}

// nestedTypeMember reports declaration x of d a member of a type declared inside a type: its parent and its parent's
// parent are type declarations.
func nestedTypeMember(d *model.Decls, x model.DeclIx) bool {
	p := d.Parent[x]
	if p == model.NoDecl || int(p) >= len(d.Kind) || d.Kind[p] != model.DeclTypeDecl {
		return false
	}
	pp := d.Parent[p]
	return pp != model.NoDecl && int(pp) < len(d.Kind) && d.Kind[pp] == model.DeclTypeDecl
}
