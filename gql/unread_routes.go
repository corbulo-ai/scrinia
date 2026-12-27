package gql

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/unreadroutes"
)

// unreadRouteFiles is how many files the gap of unread routes names; the rest are counted.
const unreadRouteFiles = 5

// unreadRoutes is the gap of the files under the path prefix in that use a web framework whose registrations no rule
// reads (unreadroutes), nil for none: its routes are not listed, and no list of routes is complete without them.
func (e *Engine) unreadRoutes(ctx context.Context, in string) (*obj, error) {
	if e.unreadRouteFiles == nil {
		found := []string{}
		for _, of := range []map[string]any{nameOf("import", unreadroutes.Imports()), nameOf("path", unreadroutes.Files())} {
			w := when{"fileClass": []string{"Source"}}
			names(w, of)
			f, err := findStep([]string{"file"}, w)
			if err != nil {
				return nil, err
			}
			s, err := e.rn.run(ctx, recipe{f})
			if err != nil {
				return nil, fmt.Errorf("gql: the files whose routes no rule reads: %w", err)
			}
			for _, n := range e.rn.wrap(s).results() {
				found = append(found, n.Name)
			}
		}
		sort.Strings(found)
		e.unreadRouteFiles = slices.Compact(found)
	}
	var files []string
	for _, f := range e.unreadRouteFiles {
		if strings.HasPrefix(f, in) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return nil, nil
	}
	more := ""
	if n := len(files) - unreadRouteFiles; n > 0 {
		files, more = files[:unreadRouteFiles], fmt.Sprintf(" and %d more", n)
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "no_rule", "NotBuilt", nil, nil
	g.vals["read"] = "no rule reads the routes of the web framework used here: read " + strings.Join(files, ", ") + more
	return g, nil
}
