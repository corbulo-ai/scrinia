package gql

import (
	"context"
	"fmt"
	"regexp"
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
		w := when{"fileClass": []string{"Source"}}
		names(w, nameOf("import", unreadroutes.Imports()))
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

// unreadChecks are, per file that registers routes, what may stand in front of them that no rule reads (unreadroutes.Checks).
func (e *Engine) unreadChecks(ctx context.Context) (map[string][]string, error) {
	if e.checksUnread != nil {
		return e.checksUnread, nil
	}
	importing := func(pattern string) ([]string, error) {
		w := when{"fileClass": []string{"Source"}}
		names(w, nameOf("import", "^("+pattern+")$"))
		f, err := findStep([]string{"file"}, w)
		if err != nil {
			return nil, err
		}
		s, err := e.rn.run(ctx, recipe{f})
		if err != nil {
			return nil, fmt.Errorf("gql: the files importing %s: %w", pattern, err)
		}
		var out []string
		for _, n := range e.rn.wrap(s).results() {
			out = append(out, n.Name)
		}
		return out, nil
	}
	found := map[string][]string{}
	for _, c := range unreadroutes.Checks {
		files, err := importing(c.Routes)
		if err != nil {
			return nil, err
		}
		if c.With != "" && len(files) > 0 {
			with, err := importing(c.With)
			if err != nil {
				return nil, err
			}
			if c.Any && len(with) == 0 {
				continue
			}
			if !c.Any {
				files = slices.DeleteFunc(files, func(f string) bool { return !slices.Contains(with, f) })
			}
		}
		for _, f := range files {
			found[f] = append(found[f], c.Note)
		}
	}
	e.checksUnread = found
	return found, nil
}

// fileRoutes is the gap of the files that a framework serves by where they are (Next.js) and of which no route is listed: what they
// export is not read. nil for none under in.
func (e *Engine) fileRoutes(ctx context.Context, in string) (*obj, error) {
	w := when{"servedUnlisted": yesNo(true)}
	if in != "" {
		names(w, nameOf("path", "^"+regexp.QuoteMeta(in)))
	}
	st, err := findStep([]string{"file"}, w)
	if err != nil {
		return nil, err
	}
	fs, err := e.nodesOf(ctx, recipe{st})
	if err != nil || len(fs) == 0 {
		return nil, err
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "no_rule", "NotBuilt", fs[0].Name, nil
	g.vals["read"] = fmt.Sprintf("%d files are served by where they are, and what they export is not known by name (all that a module exports that is not here, or a form that is not read): their routes are not listed here", len(fs))
	return g, nil
}
