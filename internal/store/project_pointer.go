package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// ProjectPointer names a published project manifest and the versions that wrote it: the file
// <store>/<project>/project/<n>.ptr, written last, created only if absent, as a generation's pointer is.
type ProjectPointer struct {
	Project  string `json:"project"`
	Number   int    `json:"number"`
	Manifest string `json:"manifest"` // address of the KindProjectManifest blob
	Format   int    `json:"format"`   // FormatVersion
	Layout   string `json:"layout"`   // LayoutHash
	Model    int    `json:"model"`    // model.ModelVersion
	Shape    string `json:"shape"`    // model.ShapeHash
}

// NewProjectPointer is the pointer of a project manifest written now.
func NewProjectPointer(project string, manifest Addr) ProjectPointer {
	return ProjectPointer{Project: project, Manifest: manifest.String(), Format: FormatVersion, Layout: LayoutHash,
		Model: int(model.ModelVersion), Shape: model.ShapeHash}
}

// generationPointer is the pointer a project pointer's versions give generation row r of its manifest: what
// OpenGeneration takes, whether or not that generation's own pointer is still listed.
func (p ProjectPointer) generationPointer(pm *ProjectManifestRecord, r int) Pointer {
	return Pointer{Project: p.Project, Repository: pm.Strings.At(pm.Repos.Repository[r]), Commit: pm.Strings.At(pm.Repos.Commit[r]),
		Generation: int(pm.Repos.Generation[r]), Manifest: pm.Repos.Manifest[r].String(), Format: p.Format, Layout: p.Layout,
		Model: p.Model, Shape: p.Shape}
}

// Readable refuses only a project pointer of a manifest that predates named columns (*UnnamedError), without
// mapping anything: a project manifest of any other format, layout or model is read by the names it states
// (openProjectManifest), as a generation is (Pointer.Readable).
func (p ProjectPointer) Readable() error {
	return Pointer{Format: p.Format}.Readable()
}

func (d Dir) projectDir(project string) string { return filepath.Join(d.Root, project, "project") }

// ProjectPointers lists a project's published manifests, oldest first.
func (d Dir) ProjectPointers(_ context.Context, project string) (_ []ProjectPointer, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	entries, err := os.ReadDir(d.projectDir(project))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing project manifests: %w", err)
	}
	var out []ProjectPointer
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".ptr")
		if !ok {
			continue
		}
		if _, err := strconv.Atoi(n); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d.projectDir(project), e.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading project pointer %s: %w", e.Name(), err)
		}
		var p ProjectPointer
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("%w: project pointer %s: %w", ErrCorrupt, e.Name(), err)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// PublishProject writes the project pointer last, created only if absent: a concurrent publish of the same number
// takes the next one. Publishing the manifest the latest pointer already names publishes nothing and returns that
// pointer (published false).
func (d Dir) PublishProject(ctx context.Context, p ProjectPointer) (_ ProjectPointer, published bool, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	for {
		ps, err := d.ProjectPointers(ctx, p.Project)
		if err != nil {
			return ProjectPointer{}, false, err
		}
		if n := len(ps); n > 0 && ps[n-1].Manifest == p.Manifest {
			return ps[n-1], false, nil
		}
		p.Number = 1
		if n := len(ps); n > 0 {
			p.Number = ps[n-1].Number + 1
		}
		b, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			return ProjectPointer{}, false, fmt.Errorf("encoding project pointer: %w", err)
		}
		taken, err := d.linkPointer(ctx, p.Project, d.projectDir(p.Project), p.Number, b)
		if err != nil {
			return ProjectPointer{}, false, err
		}
		if !taken {
			return p, true, nil
		}
	}
}

// linkPointer writes pointer bytes b as <dir>/<n>.ptr: a synced temporary file linked into place, which fails when
// the name exists (taken true: another writer published number n first), then the directory synced, so the pointer
// is durable before the publish is reported.
func (d Dir) linkPointer(ctx context.Context, project, dir string, n int, b []byte) (taken bool, err error) {
	if err := mkdirSynced(dir); err != nil {
		return false, err
	}
	tmp, err := d.writeTemp(project, func(w io.Writer) error {
		_, err := w.Write(append(b, '\n'))
		return err
	})
	if err != nil {
		return false, fmt.Errorf("writing pointer: %w", err)
	}
	dst := filepath.Join(dir, strconv.Itoa(n)+".ptr")
	lerr := os.Link(tmp, dst)
	if rerr := os.Remove(tmp); rerr != nil && lerr == nil {
		return false, fmt.Errorf("removing the pointer's temporary file: %w", rerr)
	}
	if errors.Is(lerr, fs.ErrExist) {
		return true, ctx.Err()
	}
	if lerr != nil {
		return false, fmt.Errorf("publishing %s: %w", dst, lerr)
	}
	return false, syncDir(dir)
}

// Project is a published project manifest opened for reading, under a reader lease that keeps it and every
// generation it names against retention until Close.
type Project struct {
	Pointer  ProjectPointer
	Manifest ProjectManifestRecord
	mapped   *Mapped
	lease    *ReaderLease
}

// GenerationPointer is the pointer of repository row r's pinned generation (its own pointer file may be gone; the
// project manifest keeps its blobs).
func (p *Project) GenerationPointer(r int) Pointer {
	return p.Pointer.generationPointer(&p.Manifest, r)
}

// Close unmaps the manifest and releases the lease.
func (p *Project) Close() error { return errors.Join(p.mapped.Close(), p.lease.Close()) }

// OpenProject takes a reader lease on project manifest n of project (0: the latest) and opens it. The lease is
// written and synced before the pointer is read back, as OpenReader's is.
func (d Dir) OpenProject(ctx context.Context, project string, n int) (*Project, error) {
	p, err := d.projectPointer(ctx, project, n)
	if err != nil {
		return nil, err
	}
	if err := p.Readable(); err != nil {
		return nil, err
	}
	l, err := d.takeLease(project, "r-*.prj", p)
	if err != nil {
		return nil, err
	}
	again, err := d.projectPointer(ctx, project, p.Number)
	if err != nil || again.Manifest != p.Manifest {
		return nil, errors.Join(fmt.Errorf("project manifest %d of %s was collected while its lease was taken: %w", p.Number, project, err), l.Close())
	}
	pr, err := openProjectManifest(ctx, d, p)
	if err != nil {
		return nil, errors.Join(err, l.Close())
	}
	pr.lease = l
	return pr, nil
}

// projectPointer is project manifest n of project (0: the latest); ErrNotFound when there is none.
func (d Dir) projectPointer(ctx context.Context, project string, n int) (ProjectPointer, error) {
	ps, err := d.ProjectPointers(ctx, project)
	if err != nil {
		return ProjectPointer{}, err
	}
	for i := len(ps) - 1; i >= 0; i-- {
		if n == 0 || ps[i].Number == n {
			return ps[i], nil
		}
	}
	return ProjectPointer{}, fmt.Errorf("%w: project manifest %d of %s", ErrNotFound, n, project)
}

// openProjectManifest maps and views the project manifest p names, by the names it states (whatever format, layout
// or model wrote it: what it does not store is absent, what this code does not know is not read), and checks it.
func openProjectManifest(ctx context.Context, d Dir, p ProjectPointer) (*Project, error) {
	a, err := ParseAddr(p.Manifest)
	if err != nil {
		return nil, err
	}
	m, err := d.Open(ctx, p.Project, a)
	if err != nil {
		return nil, err
	}
	n, found, err := m.ownNames()
	switch {
	case err != nil:
		return nil, errors.Join(fmt.Errorf("project manifest %d's names: %w", p.Number, err), m.Close())
	case !found && m.foreign:
		return nil, errors.Join(corrupt("project manifest %d of another layout states no names", p.Number), m.Close())
	}
	m.names, m.bound = n, true
	pr := &Project{Pointer: p, mapped: m}
	i, ok := m.First(SecProjectManifest)
	if !ok || m.Kind != KindProjectManifest {
		return nil, errors.Join(corrupt("blob %s is not a project manifest", a), m.Close())
	}
	if err := m.View(i, SecProjectManifest, &pr.Manifest); err != nil {
		return nil, errors.Join(err, m.Close())
	}
	if err := checkProject(&pr.Manifest); err != nil {
		return nil, errors.Join(err, m.Close())
	}
	return pr, nil
}

// PublishedProject is what publishing a project manifest did.
type PublishedProject struct {
	Pointer   ProjectPointer
	Published bool // false: the latest project manifest already was this one
}

// LinkProject builds project's manifest from every repository's latest generation, stores it and publishes its
// pointer (the project step's manifest part). The writer needs a lease (Dir.Pins).
func (d Dir) LinkProject(ctx context.Context, project string) (PublishedProject, error) {
	pm, err := d.BuildProject(ctx, project)
	if err != nil {
		return PublishedProject{}, err
	}
	a, err := d.PutProject(ctx, project, pm)
	if err != nil {
		return PublishedProject{}, err
	}
	p, published, err := d.PublishProject(ctx, NewProjectPointer(project, a))
	return PublishedProject{Pointer: p, Published: published}, err
}
