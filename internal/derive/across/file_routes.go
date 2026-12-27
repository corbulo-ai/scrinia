package across

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Entries by a file path convention (catalog.FileRule, basis Convention: Next.js's app/**/route.ts exports GET,
// POST…; app/**/page.tsx and pages/api/** their default export). The routed files are the publication's
// (StepInput.Routes: a file's path under its project, in a project depending on the rule's framework); a callable
// of a routed file that its module exports under one of the rule's export names (its AttributeExport rows) is an
// entry of the rule's kind, for the route the path spells, with the method that export serves. Never exact: the
// framework's configuration (its app and pages directories) decides which roots apply, so each row is Open,
// ReasonConfiguration.

// routes are unit u's routed files (nil: none).
func (in StepInput) routes(u int) map[uint32][]catalog.FileRoute {
	if u >= len(in.Routes) {
		return nil
	}
	return in.Routes[u]
}

// routesKey is what a part unit's key holds of its unit's routed files: per file in order, each route's rule and
// path.
func (in StepInput) routesKey(u int, w *work) []byte {
	routed := in.routes(u)
	files := make([]uint32, 0, len(routed))
	for f := range routed {
		w.Add(1)
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
	b := []byte("file routes")
	for _, f := range files {
		w.Add(1)
		for _, r := range routed[f] {
			w.Add(1)
			ref := r.Rule.RuleRef()
			b = append(b, fmt.Sprintf("\x00%d %d %d %s", f, ref.Framework, ref.Rule, r.Path)...)
		}
	}
	return b
}

// fileRouteEntries adds the part's entries by file path convention: each callable of a routed file (routed) that
// its module exports under an export name of one of the file's rules.
func (po *partOutput) fileRouteEntries(groups []derive.FunctionGroup, files map[uint32]*model.FileFragment, routed map[uint32][]catalog.FileRoute) error {
	if len(routed) == 0 {
		return nil
	}
	for _, g := range groups {
		po.w.Add(1)
		rs := routed[g.File]
		if len(rs) == 0 {
			continue
		}
		f, ok := files[g.File]
		if !ok {
			return fmt.Errorf("%w: group %s names file %d the part does not hold", store.ErrCorrupt, g.Label, g.File)
		}
		at := &f.Attributes
		for _, row := range g.Rows {
			po.w.Add(1)
			if int(row) >= len(f.Callables.Decl) {
				return fmt.Errorf("%w: group %s names callable %d of %d", store.ErrCorrupt, g.Label, row, len(f.Callables.Decl))
			}
			decl := f.Callables.Decl[row]
			for a, k := range at.Kind {
				po.w.Add(1)
				if k != model.AttributeExport || at.Target[a] != decl || at.Key[a] == model.NoStr {
					continue
				}
				name := f.Strings.At(at.Key[a])
				for _, r := range rs {
					po.w.Add(1)
					method, ok := r.Rule.Export(name)
					if !ok {
						continue
					}
					po.entries = append(po.entries, entryRow{entry: r.Rule.Entry, runs: model.RunsConcurrent, method: method, path: r.Path,
						hasPath: true, callable: f.Decls.Key[decl], compl: model.CompletenessOpen, reason: model.ReasonConfiguration,
						rule: r.Rule.RuleRef(), basis: model.BasisConvention, file: g.File, row: row, item: model.NoIndex})
				}
			}
		}
	}
	return nil
}
