package memgraph

import (
	"context"
	"fmt"
	"path"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Builds are what the generation's modules state of how they are built (query.Reader Builds), as stored: the rows of a
// module and configuration follow one another (store.mergeBuilds), the settings and the files in one order.
func (r *reader) Builds(context.Context) (*query.Builds, error) {
	m := &r.gr.g.Manifest
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return m.Strings.At(x)
	}
	open := func(why model.Reason) string {
		if why == model.ReasonInvalid {
			return ""
		}
		return why.String()
	}
	type key struct {
		module  uint32
		profile model.StrIx
	}
	out := &query.Builds{}
	at := map[key]int{}
	of := func(module uint32, profile model.StrIx) (*query.Build, error) {
		k := key{module, profile}
		i, ok := at[k]
		if !ok {
			if int(module) >= len(m.Modules.Name) {
				return nil, fmt.Errorf("memgraph: a build names module row %d of %d", module, len(m.Modules.Name))
			}
			i = len(out.Rows)
			name := str(m.Modules.Name[module])
			if name == "" { // a workspace's root that is no package of its own
				name = path.Dir(str(m.Modules.Manifest[module]))
			}
			at[k] = i
			out.Rows = append(out.Rows, query.Build{Module: name, Manifest: str(m.Modules.Manifest[module]), Profile: str(profile)})
		}
		return &out.Rows[i], nil
	}
	b, c := &m.Build, &m.Compiled
	for i, module := range b.Module {
		row, err := of(module, b.Profile[i])
		if err != nil {
			return nil, err
		}
		s := query.BuildSetting{Setting: b.Setting[i].String(), Value: str(b.Value[i]), Further: str(b.Additional[i]),
			Path: str(b.File[i]), Line: b.Line[i], Default: b.Default[i] != 0, Open: open(b.Reason[i])}
		if b.Reason[i] == model.ReasonNotBuilt {
			s.Value, s.AlteredBy = "", s.Value
		}
		row.Settings = append(row.Settings, s)
	}
	for i, module := range c.Module {
		row, err := of(module, c.Profile[i])
		if err != nil {
			return nil, err
		}
		if as := c.As[i]; as != model.NoStr {
			j, ok := at[key{module, as}] // its rows come before (the language states it once they are written)
			if !ok {
				return nil, fmt.Errorf("memgraph: a build of module row %d compiles as %s, which it does not have", module, str(as))
			}
			row.Files = out.Rows[j].Files
			continue
		}
		row.Files = append(row.Files, query.CompiledFile{Path: str(c.File[i]), Further: str(c.Additional[i]), Compiler: str(c.Version[i]),
			Target: str(c.Target[i]), Open: open(c.Reason[i])})
	}
	out.NotRecorded = len(out.Rows) == 0
	return out, nil
}
