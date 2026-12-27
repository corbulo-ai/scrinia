package gql

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// dependencies answers what the repository's modules take from others, of the manifests whose path begins with in, the modules named so.
func (e *Engine) dependencies(ctx context.Context, a map[string]any) (any, error) {
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the dependencies of the repository's modules: %w", err)
	}
	in, named := strArg(a, "in"), strArg(a, "named")
	var rows []query.Dependency
	for _, d := range ds.Rows {
		if strings.HasPrefix(d.Manifest, in) && (named == "" || d.Name == named || d.As == named) {
			rows = append(rows, d)
		}
	}
	return pagedList("DependencyList", rows, manifestGaps(ds, in, "requires"), dependencyRow), nil
}

// manifestGaps are the manifests under in that could not be read, each a gap of what it states of a kind (requires), and that the generation
// has none.
func manifestGaps(ds *query.Dependencies, in, states string) []*obj {
	gaps := []*obj{}
	for _, u := range ds.Unread {
		if strings.HasPrefix(u.Path, in) {
			g := buildGap(u.Reason, u.Path+":0", "what "+u.Path+" "+states+": the file could not be read")
			g.vals["kind"] = "absent"
			gaps = append(gaps, g)
		}
	}
	if ds.NotRecorded {
		gaps = append(gaps, notRecorded("no module of this generation has a manifest the index reads"))
	}
	return gaps
}

// unreadManifests are manifestGaps of the generation.
func (e *Engine) unreadManifests(ctx context.Context, in, states string) ([]*obj, error) {
	ds, err := e.rn.rd.Dependencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the manifests of the repository's modules: %w", err)
	}
	return manifestGaps(ds, in, states), nil
}

func dependencyRow(d query.Dependency) *obj {
	o := newObj("Dependency")
	o.vals["module"], o.vals["manifest"], o.vals["ecosystem"], o.vals["name"], o.vals["version"] = nilIfEmpty(d.Module), d.Manifest, d.Ecosystem, d.Name, nilIfEmpty(d.Version)
	o.vals["writtenAs"], o.vals["form"], o.vals["relation"] = nilIfEmpty(d.As), d.Form, d.Relation
	o.vals["source"] = strings.TrimPrefix(d.Source, "Req") // the model's prefix sets it apart from an origin's source
	// an address may hold a login: the manifest of a private package
	o.vals["requested"], o.vals["revision"] = nilIfEmpty(withoutAddressKeys(d.Requested)), nilIfEmpty(withoutAddressKeys(d.Revision))
	o.vals["registry"], o.vals["location"] = nilIfEmpty(withoutAddressKeys(d.Registry)), nilIfEmpty(withoutAddressKeys(d.Location))
	o.vals["integrity"], o.vals["groups"], o.vals["groupName"] = nilIfEmpty(d.Integrity), append([]string{}, d.Groups...), nilIfEmpty(d.GroupName)
	o.vals["place"], o.vals["replacedAt"], o.vals["lockedAt"] = nilIfEmpty(d.Stated), nilIfEmpty(d.Replaced), nilIfEmpty(d.Locked)
	o.vals["versionGap"] = nil
	if d.Open != "" {
		o.vals["versionGap"] = buildGap(d.Open, d.Stated, "which version of "+d.Name+" is used: no file fixes it")
	}
	return o
}
