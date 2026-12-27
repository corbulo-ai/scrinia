package memgraph

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// scriptsSince is the first model version whose manifest holds the scripts of the packages (model.Scripts).
const scriptsSince = 259

// PackageFiles are the scripts of the repository's packages and what their package managers' files set (query.Reader PackageFiles).
func (r *reader) PackageFiles(_ context.Context, named query.ManagerFiles) (*query.PackageFiles, error) {
	m := &r.gr.g.Manifest
	str, out := manifestStrings(m), &query.PackageFiles{}
	if r.gr.g.Pointer.Model < scriptsSince {
		out.ScriptsUnread = "the generation does not record the scripts of its packages"
	}
	for i, module := range m.Scripts.Module {
		if int(module) >= len(m.Modules.Name) {
			return nil, fmt.Errorf("memgraph: a script names module row %d of %d", module, len(m.Modules.Name))
		}
		out.Scripts = append(out.Scripts, query.PackageScript{Module: str(m.Modules.Name[module]), Name: str(m.Scripts.Name[i]), Text: str(m.Scripts.Text[i]),
			Path: str(m.Modules.Manifest[module]), Line: m.Scripts.Line[i]})
	}
	// a manifest that states requirements or scripts and a lock file are data, read to their end; a configuration that is code is neither
	whole, partly := map[string]bool{}, map[string]bool{}
	for _, files := range [][]model.StrIx{m.Requirements.SiteFile, m.Requirements.LockFile} {
		for _, p := range files {
			whole[str(p)] = true
		}
	}
	for _, module := range m.Scripts.Module {
		whole[str(m.Modules.Manifest[module])] = true
	}
	for i, file := range m.Settings.File {
		if m.Settings.Name[i] == model.NoStr { // the file was read to its end
			whole[str(file)] = true
			continue
		}
		partly[str(file)] = true
		out.Settings = append(out.Settings, query.ManagerSetting{Name: str(m.Settings.Name[i]), Path: str(file), Line: m.Settings.Line[i]})
	}
	// a file that was given up on has no row, in an index of any version: the table of the files names it
	ft := &m.Files
	unread := make([][]string, len(named.Later))
	for i, x := range ft.Path {
		if ft.Class[i] == model.CodeClassVendored {
			continue
		}
		p := ft.Strings.At(x)
		for k, l := range named.Later {
			if r.gr.g.Pointer.Model >= l.Since {
				continue
			}
			is, err := isNamed(p, []string{l.File})
			if err != nil {
				return nil, err
			}
			if is {
				unread[k] = append(unread[k], p)
			}
		}
		is, err := isNamed(p, named.Files)
		if err != nil {
			return nil, err
		}
		if is {
			partly[p] = true
		}
	}
	// a manifest that states settings too and was not read whole: which part of it was is not stored
	for i, k := range m.Modules.Kind {
		if k != model.ModuleRepository || m.Modules.Compl[i] == model.CompletenessExact {
			continue
		}
		p := str(m.Modules.Manifest[i])
		is, err := isNamed(p, named.Manifests)
		if err != nil {
			return nil, err
		}
		if is {
			partly[p], whole[p] = true, false
		}
	}
	for k, ps := range unread {
		if len(ps) > 0 {
			slices.Sort(ps)
			out.Unread = append(out.Unread, query.UnreadSettings{Kinds: named.Later[k].Kinds, Paths: ps})
		}
	}
	for _, p := range slices.Sorted(maps.Keys(partly)) {
		if !whole[p] {
			out.Partly = append(out.Partly, p)
		}
	}
	return out, nil
}

// isNamed reports whether file p of a repository has one of the names (query.ManagerFiles).
func isNamed(p string, names []string) (bool, error) {
	base := path.Base(p)
	for _, n := range names {
		of := base
		if strings.Contains(n, "/") {
			of = path.Join(path.Base(path.Dir(p)), base)
		}
		is, err := path.Match(n, of)
		if err != nil {
			return false, fmt.Errorf("memgraph: the name %q of a package manager's file: %w", n, err)
		}
		if is {
			return true, nil
		}
	}
	return false, nil
}
