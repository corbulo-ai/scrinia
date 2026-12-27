package link

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// routedFiles are unit u's files a file rule's path convention routes in a project depending on the rule's
// framework (Input.Routes, computed once per publication from the files' paths and the projects' requirements): the
// framework loads them and calls the callables they export under the rule's export names (Next.js's app/**/route.ts
// GET, pages/api/** default).
func routedFiles(in Input, u int) map[uint32][]catalog.FileRoute {
	if u >= len(in.Routes) {
		return nil
	}
	return in.Routes[u]
}

// routedKey is the part of a calls unit's key that the routed files decide: per routed file in file order, its
// ordinal, and each route's rule and path.
func routedKey(in Input, u int) []byte {
	routed := routedFiles(in, u)
	files := make([]uint32, 0, len(routed))
	for f := range routed {
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
	var b []byte
	for _, f := range files {
		for _, r := range routed[f] {
			ref := r.Rule.RuleRef()
			b = append(b, fmt.Sprintf("%d %d %d %s\x00", f, ref.Framework, ref.Rule, r.Path)...)
		}
	}
	return b
}

// routedCallables are the rows of scan sc's callables a routed file exports under an export name of one of its
// routes' rules: the framework calls them.
func routedCallables(routed map[uint32][]catalog.FileRoute, sc *model.LinkScan) map[uint32]bool {
	out := map[uint32]bool{}
	xn := &sc.ExportNames
	for r, c := range xn.Callable {
		if int(c) >= len(sc.Callables.File) {
			continue
		}
		for _, fr := range routed[sc.Callables.File[c]] {
			if _, ok := fr.Rule.Export(sc.Strings.At(xn.Name[r])); ok {
				out[c] = true
			}
		}
	}
	return out
}
