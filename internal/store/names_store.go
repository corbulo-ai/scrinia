package store

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// The store keeps the names text of every layout a generation in it was written by once, at
// <root>/names/<layout-hex>: a blob is
// read by its own layout's names, whatever generation holds it. The text holds only Go type and field names, never
// tenant data, so it lives at the store root, outside every project, and is never collected.

// namesPath is where the names of layout are kept.
func (d Dir) namesPath(layout [32]byte) string {
	return filepath.Join(d.Root, "names", hex.EncodeToString(layout[:]))
}

// PutNames keeps text as the names of layout, unless the store holds them already. It is written through the
// project's temporary directory (the writer's lease, Dir.Pins) and linked into place synced, so names a pointer's
// blobs are read by are durable before the pointer is. Names already kept that differ from text are refused: one
// layout has one names text.
func (d Dir) PutNames(project string, layout [32]byte, text []byte) error {
	have, err := d.Names(layout)
	if err == nil {
		if !bytes.Equal(have, text) {
			return corrupt("the store keeps other names for layout %x than a generation of it states", layout[:8])
		}
		return nil
	}
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	dst := d.namesPath(layout)
	if err := mkdirSynced(filepath.Dir(dst)); err != nil {
		return err
	}
	tmp, err := d.writeTemp(project, func(w io.Writer) error {
		_, err := w.Write(text)
		return err
	})
	if err != nil {
		return fmt.Errorf("writing the names of layout %x: %w", layout[:8], err)
	}
	lerr := os.Link(tmp, dst)
	if rerr := os.Remove(tmp); rerr != nil && lerr == nil {
		return fmt.Errorf("removing the names' temporary file: %w", rerr)
	}
	if errors.Is(lerr, fs.ErrExist) { // a concurrent writer kept them first: they must be the same text
		return d.PutNames(project, layout, text)
	}
	if lerr != nil {
		return fmt.Errorf("keeping the names of layout %x: %w", layout[:8], lerr)
	}
	return syncDir(filepath.Dir(dst))
}

// Names returns the names text the store keeps for layout (ErrNotFound when it keeps none).
func (d Dir) Names(layout [32]byte) ([]byte, error) {
	b, err := os.ReadFile(d.namesPath(layout))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: the names of layout %x", ErrNotFound, layout[:8])
	}
	if err != nil {
		return nil, fmt.Errorf("reading the names of layout %x: %w", layout[:8], err)
	}
	return b, nil
}

// NamesBackfill is what StoreNames kept and what it could not.
type NamesBackfill struct {
	Manifests int      // the retained generation manifests read
	Layouts   int      // the layouts whose names the store keeps after the backfill
	Unnamed   []string // retained generations whose manifest states no names (before NamedFormat): each needs a re-index
	// Unlisted are the retained project manifests this code cannot list the generations of (*NotEnumerableError):
	// the generations only they name are not read.
	Unlisted []string
}

// StoreNames keeps, for every generation of project the store retains (each repository's pointers and the
// generations its project manifests name), the names its manifest states under that manifest's layout: the
// backfill of generations published before the store kept names. Each generation is read under a reader lease. The
// writer needs a lease (Dir.Pins). A generation whose manifest states no names is listed (Unnamed), not kept.
func (d Dir) StoreNames(ctx context.Context, project string) (NamesBackfill, error) {
	var res NamesBackfill
	var ps []Pointer
	repos, err := d.Repositories(project)
	if err != nil {
		return res, err
	}
	for _, r := range repos {
		rp, err := d.Pointers(ctx, project, r)
		if err != nil {
			return res, err
		}
		ps = append(ps, rp...)
	}
	pps, err := d.ProjectPointers(ctx, project)
	if err != nil {
		return res, err
	}
	for _, pp := range pps {
		pr, err := d.openProjectForMark(ctx, pp)
		var ne *NotEnumerableError
		if errors.As(err, &ne) {
			res.Unlisted = append(res.Unlisted, fmt.Sprintf("project manifest %d (format %d, manifest %s): %v", pp.Number, pp.Format, pp.Manifest, err))
			continue
		}
		if err != nil {
			return res, fmt.Errorf("project manifest %d: %w", pp.Number, err)
		}
		for r := range pr.Manifest.Repos.Repository {
			ps = append(ps, pr.GenerationPointer(r))
		}
		if err := pr.Close(); err != nil {
			return res, err
		}
	}
	seen := map[string]bool{}
	layouts := map[[32]byte]bool{}
	for _, p := range ps {
		if seen[p.Manifest] {
			continue
		}
		seen[p.Manifest] = true
		layout, kept, gone, err := d.storeNamesOf(ctx, p)
		if err != nil {
			return res, fmt.Errorf("generation %d of %s (manifest %s): %w", p.Generation, p.Repository, p.Manifest, err)
		}
		res.Manifests++
		if gone {
			continue // collected since it was listed: no longer retained
		}
		if !kept {
			res.Unnamed = append(res.Unnamed, fmt.Sprintf("generation %d of %s (format %d, manifest %s)", p.Generation, p.Repository, p.Format, p.Manifest))
			continue
		}
		layouts[layout] = true
	}
	res.Layouts = len(layouts)
	return res, nil
}

// storeNamesOf keeps the names generation p's manifest states, read under a reader lease; kept is false when it
// states none, gone when its manifest was collected since its pointer was listed.
func (d Dir) storeNamesOf(ctx context.Context, p Pointer) (layout [32]byte, kept, gone bool, err error) {
	if p.Readable() != nil { // before NamedFormat (*UnnamedError): its manifest states no names
		return layout, false, false, nil
	}
	a, err := ParseAddr(p.Manifest)
	if err != nil {
		return layout, false, false, err
	}
	l, err := d.takeLease(p.Project, "r-*.gen", p)
	if err != nil {
		return layout, false, false, err
	}
	defer func() { err = errors.Join(err, l.Close()) }()
	m, err := d.Open(ctx, p.Project, a)
	if errors.Is(err, ErrNotFound) {
		return layout, false, true, nil
	}
	if err != nil {
		return layout, false, false, err
	}
	defer func() { err = errors.Join(err, m.Close()) }()
	i, ok := m.First(SecNames)
	if !ok {
		// A manifest of this code's layout is read by this code's own names (Generation.bindManifest); one of another
		// layout that states none is not readable at all.
		if own := mustHex(LayoutHash); m.Stamps.Layout == own {
			return own, true, false, d.PutNames(p.Project, own, ownNames)
		}
		return layout, false, false, corrupt("manifest of layout %x states no names", m.Stamps.Layout[:8])
	}
	text, err := m.section(i)
	if err != nil {
		return layout, false, false, err
	}
	return m.Stamps.Layout, true, false, d.PutNames(p.Project, m.Stamps.Layout, text)
}

// Projects lists the projects the store holds (every directory at its root but the names), sorted by name.
func (d Dir) Projects() ([]string, error) {
	entries, err := os.ReadDir(d.Root)
	if err != nil {
		return nil, fmt.Errorf("listing the store's projects: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != "names" {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
