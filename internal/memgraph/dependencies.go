package memgraph

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// manifestStrings gives the texts of the manifest's tables, "" for none.
func manifestStrings(m *store.ManifestRecord) func(model.StrIx) string {
	return func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return m.Strings.At(x)
	}
}

// fileLine is a place in a file, "" where there is none.
func fileLine(file string, line uint32) string {
	if file == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", file, line)
}

// Dependencies are what the modules of the repository take from others (query.Reader Dependencies), as the manifest holds them.
func (r *reader) Dependencies(context.Context) (*query.Dependencies, error) {
	m := &r.gr.g.Manifest
	str, ms, q := manifestStrings(m), &m.Modules, &m.Requirements
	out := &query.Dependencies{NotRecorded: true}
	for i, k := range ms.Kind {
		if k != model.ModuleRepository {
			continue
		}
		out.NotRecorded = false
		if ms.Compl[i] != model.CompletenessExact {
			out.Unread = append(out.Unread, query.ConfigAbsent{Path: str(ms.Manifest[i]), Reason: ms.Reason[i].String()})
		}
	}
	for i, from := range q.From {
		to := q.To[i]
		if int(from) >= len(ms.Name) || int(to) >= len(ms.Name) {
			return nil, fmt.Errorf("memgraph: requirement %d names module rows %d and %d of %d", i, from, to, len(ms.Name))
		}
		d := query.Dependency{Module: str(ms.Name[from]), Manifest: str(ms.Manifest[from]), Ecosystem: str(ms.Ecosystem[to]), Name: str(ms.Name[to]),
			Version: str(ms.Version[to]), Location: str(ms.Location[to]), Integrity: str(ms.Integrity[to]), As: str(q.AsName[i]), Requested: str(q.Requested[i]),
			Revision: str(q.Revision[i]), Registry: str(q.Registry[i]), GroupName: str(q.GroupName[i]), Form: q.Form[i].String(), Source: q.Source[i].String(),
			Relation: q.Relation[i].String(), Stated: fileLine(str(q.SiteFile[i]), q.SiteLine[i]), Replaced: fileLine(str(q.ReplaceFile[i]), q.ReplaceLine[i]),
			Locked: fileLine(str(q.LockFile[i]), q.LockLine[i])}
		if q.Compl[i] != model.CompletenessExact {
			d.Open = q.Reason[i].String()
		}
		if g := q.Groups[i]; g != 0 {
			d.Groups = strings.Split(g.String(), "|")
		}
		out.Rows = append(out.Rows, d)
	}
	return out, nil
}
