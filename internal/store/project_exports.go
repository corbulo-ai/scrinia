package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// SiblingFind is what a project lookup found for an import path.
type SiblingFind uint8

// Project lookup outcomes.
const (
	SiblingNone      SiblingFind = iota // no other repository of the project provides it, or its provider publishes no export data for it
	SiblingFound                        // exactly one other repository provides it, with the package's export data
	SiblingAmbiguous                    // two or more other repositories declare the module that provides it: none is its provider
)

// SiblingExport is the export data another repository of the project publishes for one package:
// the bytes, their blob's address (the digest a consumer's key holds), and where they come from.
type SiblingExport struct {
	Find       SiblingFind
	Data       []byte
	Digest     Addr
	Repository string
	Commit     string
	Generation int
	Module     string   // the module path that provides the package
	Providers  []string // SiblingAmbiguous: every repository declaring Module, sorted
}

// ProjectExports finds packages the other repositories of a project publish, from each one's latest generation as
// it was when the lookup opened (held under reader leases until Close). A repository whose latest generation another
// format or model version wrote cannot be read: it is no provider, and it is listed in Stale.
type ProjectExports struct {
	gens  []*Generation
	Stale []string // repositories skipped: their latest generation needs a re-index (each with why)
	mu    sync.Mutex
	cache map[[3]string]SiblingExport
}

// OpenProjectExports opens the latest generation of every repository of project but self.
func (d Dir) OpenProjectExports(ctx context.Context, project, self string) (*ProjectExports, error) {
	repos, err := d.Repositories(project)
	if err != nil {
		return nil, err
	}
	x := &ProjectExports{cache: map[[3]string]SiblingExport{}}
	for _, r := range repos {
		if r == self {
			continue
		}
		g, err := d.OpenReader(ctx, project, r, 0)
		if errors.Is(err, ErrNeedsReindex) {
			x.Stale = append(x.Stale, fmt.Sprintf("%s: %v", r, err))
			continue
		}
		if err != nil {
			return nil, errors.Join(fmt.Errorf("repository %s: %w", r, err), x.Close())
		}
		x.gens = append(x.gens, g)
	}
	return x, nil
}

// Close releases every generation the lookup holds.
func (x *ProjectExports) Close() error {
	var errs []error
	for _, g := range x.gens {
		errs = append(errs, g.Close())
	}
	x.gens = nil
	return errors.Join(errs...)
}

// Lookup finds import path ip under build configuration config: the module of the given ecosystem whose path is the
// longest prefix of ip among the other repositories' repository modules; when exactly one repository declares it,
// the export data its generation publishes for the package of that module (SiblingNone when it publishes none).
func (x *ProjectExports) Lookup(ctx context.Context, ecosystem, ip, config string) (SiblingExport, error) {
	k := [3]string{ecosystem, ip, config}
	x.mu.Lock()
	defer x.mu.Unlock()
	if r, ok := x.cache[k]; ok {
		return r, nil
	}
	r, err := x.lookup(ctx, ecosystem, ip, config)
	if err != nil {
		return SiblingExport{}, err
	}
	x.cache[k] = r
	return r, nil
}

func (x *ProjectExports) lookup(ctx context.Context, ecosystem, ip, config string) (SiblingExport, error) {
	type decl struct {
		g   *Generation
		row uint32
	}
	best := ""
	var decls []decl
	for _, g := range x.gens {
		m := &g.Manifest
		ms := &m.Modules
		for i, kind := range ms.Kind {
			if kind != model.ModuleRepository || ms.Name[i] == model.NoStr || optAt(&m.Strings, ms.Ecosystem[i]) != ecosystem {
				continue
			}
			name := m.Strings.At(ms.Name[i])
			if ip != name && !strings.HasPrefix(ip, name+"/") || len(name) < len(best) {
				continue
			}
			if len(name) > len(best) {
				best, decls = name, nil
			}
			row, err := u32(i, "module rows")
			if err != nil {
				return SiblingExport{}, err
			}
			decls = append(decls, decl{g, row})
		}
	}
	if len(decls) == 0 {
		return SiblingExport{}, nil
	}
	var providers []string
	for _, dc := range decls {
		if r := dc.g.Pointer.Repository; len(providers) == 0 || providers[len(providers)-1] != r {
			providers = append(providers, r)
		}
	}
	if len(providers) > 1 {
		return SiblingExport{Find: SiblingAmbiguous, Module: best, Providers: providers}, nil
	}
	g := decls[0].g
	m := &g.Manifest
	u := &m.Units
	for i := range u.ImportPath {
		if u.Export[i] == (Addr{}) || m.Strings.At(u.ImportPath[i]) != ip || m.Strings.At(u.Config[i]) != config {
			continue
		}
		owned := false
		for _, dc := range decls {
			owned = owned || u.Module[i] == dc.row
		}
		if !owned {
			continue
		}
		var rec ExportRecord
		if err := g.view(ctx, u.Export[i], KindExport, SecExport, &rec); err != nil {
			return SiblingExport{}, fmt.Errorf("export data of %s in %s generation %d: %w", ip, g.Pointer.Repository, g.Pointer.Generation, err)
		}
		return SiblingExport{Find: SiblingFound, Data: append([]byte(nil), rec.Data...), Digest: u.Export[i], Repository: g.Pointer.Repository,
			Commit: g.Pointer.Commit, Generation: g.Pointer.Generation, Module: best}, nil
	}
	return SiblingExport{Module: best, Providers: providers}, nil
}
