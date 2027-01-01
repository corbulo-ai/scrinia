package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// otherVersion is a library read at another version than the program has, and how many calls go to it.
type otherVersion struct {
	library   string
	read, has []string
	calls     int
}

// otherVersions answers Overview.otherVersions: the calls whose row says that their library was read at another version
// (model.AuxVersionAssumed), by library. Such a call is complete, so nothing at the call says it.
func (e *Engine) otherVersions(ctx context.Context) ([]*obj, error) {
	marked := when{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"auxAll": []string{"VersionAssumed"}}}}}
	callees, _, _, err := e.grouped(ctx, []string{"value"}, marked, "attr:callee")
	if err != nil {
		return nil, err
	}
	if len(callees) == 0 {
		return []*obj{}, nil
	}
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the dependencies of the repository's modules: %w", err)
	}
	by := map[string]*otherVersion{}
	for _, c := range callees {
		library, read := e.libraryOf(ds, c.raw)
		v := by[library]
		if v == nil {
			v = &otherVersion{library: library}
			by[library] = v
		}
		v.calls += c.count
		v.read = append(v.read, read...)
	}
	if std := by["std"]; std != nil {
		stated, _, _, err := e.grouped(ctx, []string{"callable"}, when{"repo": "yes"}, "attr:languageVersion")
		if err != nil {
			return nil, err
		}
		for _, s := range stated {
			if s.raw != query.GroupNoKey {
				std.has = append(std.has, s.raw)
			}
		}
	}
	for library, v := range by {
		v.has = append(v.has, versionsOf(ds, library)...)
	}
	rows := make([]*otherVersion, 0, len(by))
	for _, v := range by {
		rows = append(rows, v)
	}
	slices.SortFunc(rows, func(a, b *otherVersion) int {
		return cmp.Or(cmp.Compare(b.calls, a.calls), cmp.Compare(a.library, b.library))
	})
	out := make([]*obj, 0, len(rows))
	for _, v := range rows {
		o := newObj("OtherVersion")
		o.vals["library"], o.vals["read"], o.vals["has"], o.vals["calls"] = v.library, once(v.read), once(v.has), v.calls
		out = append(out, o)
	}
	return out, nil
}

// once is names sorted, each once; no names are an empty list.
func once(names []string) []string {
	slices.Sort(names)
	return orEmpty(slices.Compact(names))
}

// dependencyOf is the module among ds that declares the callee key: the longest name that key begins with. "" for none.
func dependencyOf(ds *query.Dependencies, key string) string {
	var name string
	for _, d := range ds.Rows {
		if rest, ok := strings.CutPrefix(key, d.Name); ok && len(d.Name) > len(name) && rest != "" && (rest[0] == '/' || rest[0] == '.') {
			name = d.Name
		}
	}
	return name
}

// libraryOf is the library that declares the callee key, and the versions of it that what is known of the callee was read at.
func (e *Engine) libraryOf(ds *query.Dependencies, key string) (library string, read []string) {
	if t := e.cfg.CallRoles; t != nil && t.readAt != nil {
		library, read = t.readAt(key)
	}
	return cmp.Or(library, dependencyOf(ds, key), key), read
}

// versionsOf are the versions of library that the manifests give.
func versionsOf(ds *query.Dependencies, library string) (has []string) {
	for _, d := range ds.Rows {
		if d.Name == library && d.Version != "" {
			has = append(has, d.Version)
		}
	}
	return has
}

// libraryRead is Op.otherVersion of a call of callee key.
func (e *Engine) libraryRead(ctx context.Context, key string) (*obj, error) {
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the dependencies of the repository's modules: %w", err)
	}
	library, read := e.libraryOf(ds, key)
	o := newObj("LibraryRead")
	o.vals["library"], o.vals["read"], o.vals["has"] = library, once(read), once(versionsOf(ds, library))
	return o, nil
}

// restsOn are the fields of an operation that say what its call does: of a library read at another version, known of that version.
var restsOn = []string{"effect", "writes", "reads", "mayPanic"}

// restsOnLibrary reports whether arguments a of ops choose by what a library call does.
func restsOnLibrary(a map[string]any) bool {
	return slices.ContainsFunc(append([]string{"without"}, restsOn...), func(name string) bool { return len(listArg(a, name)) > 0 })
}

// otherVersionGaps are, for the operations of r chosen by what they do, a gap for each library among them that was read at another
// version than the program has: the program's may do something else. They are one for a library, not one a row: each row says it itself.
func (e *Engine) otherVersionGaps(ctx context.Context, r recipe) ([]*obj, error) {
	marked, err := findStep([]string{"value"}, when{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "link", "adj": "out",
		"edge": map[string]any{"auxAll": []string{"VersionAssumed"}, "auxNone": []string{"Creation", "OwnLibrary"}}}}})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, combined(query.AskIntersect, r, recipe{marked}))
	if err != nil {
		return nil, err
	}
	type calls struct {
		first *query.Node
		n     int
	}
	by := map[string]*calls{}
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the dependencies of the repository's modules: %w", err)
	}
	said := map[string]string{}
	for _, n := range wrap(s).results() {
		keys := attrs(n, query.AttrCalleeOtherVersion)
		if len(keys) == 0 {
			continue
		}
		library, _ := e.libraryOf(ds, keys[0])
		if by[library] == nil {
			by[library] = &calls{first: n}
			said[library] = e.otherVersionText(ds, keys[0])
		}
		by[library].n++
	}
	gaps := make([]*obj, 0, len(by))
	for _, library := range slices.Sorted(maps.Keys(by)) {
		c := by[library]
		g := newObj("Gap")
		g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "no_rule", "StubVersion", nilIfEmpty(place(c.first)), nil
		g.vals["read"] = fmt.Sprintf("%d row%s: %s", c.n, plural(c.n), said[library])
		gaps = append(gaps, g)
	}
	return gaps, nil
}

// otherVersionText says of a call of callee key that what it does is known of another version.
func (e *Engine) otherVersionText(ds *query.Dependencies, key string) string {
	library, read := e.libraryOf(ds, key)
	return fmt.Sprintf("what a call of %s does is known of %s, and the program has %s", library,
		cmp.Or(strings.Join(once(read), ", "), "another version"), cmp.Or(strings.Join(once(versionsOf(ds, library)), ", "), "one that is not known"))
}

// otherVersionOf is otherVersionText of this repository.
func (e *Engine) otherVersionOf(ctx context.Context, key string) (any, error) {
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the dependencies of the repository's modules: %w", err)
	}
	return e.otherVersionText(ds, key), nil
}
