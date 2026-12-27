package gql

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// builds answers what the modules' build files state of how their code is compiled and tested (query.Reader Builds).
// Like programs it is read from stored rows that are no nodes.
func (e *Engine) builds(ctx context.Context, a map[string]any) (any, error) {
	bs, err := e.rn.rd.Builds(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the builds of the repository's modules: %w", err)
	}
	in, profile := strArg(a, "in"), strArg(a, "profile")
	var rows []query.Build
	gaps := []*obj{}
	for _, b := range bs.Rows {
		if !strings.HasPrefix(b.Manifest, in) || profile != "" && b.Profile != profile {
			continue
		}
		rows = append(rows, b)
		for _, s := range b.Settings {
			if s.Open == "" {
				continue
			}
			at := b.Manifest
			if s.Path != "" {
				at = fmt.Sprintf("%s:%d", s.Path, s.Line)
			}
			g := buildGap(s.Open, at, "the setting "+s.Setting+" of profile "+b.Profile)
			if s.AlteredBy != "" {
				g.vals["kind"], g.vals["read"] = "not_modelled", s.AlteredBy+", which changes what "+s.Setting+" of profile "+b.Profile+" means"
			}
			gaps = append(gaps, g)
		}
	}
	if bs.NotRecorded {
		gaps = append(gaps, notRecorded("no module of this generation has a build file the index reads"))
	}
	return pagedList("BuildList", rows, gaps, buildRow), nil
}

// pagedList is a list object of rows that are no nodes.
func pagedList[R any](name string, rows []R, gaps []*obj, row func(R) *obj) *obj {
	o := newObj(name)
	o.vals["total"], o.vals["complete"], o.vals["gaps"] = len(rows), len(gaps) == 0, gaps
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) { return pageRows(c.args, rows, row) }

	return o
}

func buildGap(reason, place, read string) *obj {
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "not_stated", reason, place, nil, read
	return g
}

func buildRow(b query.Build) *obj {
	o := newObj("Build")
	o.vals["module"], o.vals["manifest"], o.vals["profile"] = b.Module, b.Manifest, b.Profile
	o.lazy["settings"] = func(_ context.Context, c call) (any, error) {
		of := map[string]bool{}
		for _, n := range listArg(c.args, "of") {
			of[n] = true
		}
		out := []*obj{}
		for _, s := range b.Settings {
			if len(of) > 0 && !of[s.Setting] {
				continue
			}
			x := newObj("BuildSetting")
			x.vals["setting"], x.vals["value"], x.vals["isDefault"] = s.Setting, nilIfEmpty(s.Value), s.Default
			x.vals["further"], x.vals["open"], x.vals["place"] = nilIfEmpty(s.Further), nilIfEmpty(s.Open), nil
			if s.Path != "" {
				x.vals["place"] = fmt.Sprintf("%s:%d", s.Path, s.Line)
			}
			out = append(out, x)
		}
		return out, nil
	}
	o.lazy["files"] = func(_ context.Context, c call) (any, error) {
		named := strArg(c.args, "named")
		var rows []query.CompiledFile
		gaps, seen := []*obj{}, map[string]bool{}
		for _, f := range b.Files {
			if !strings.HasSuffix(f.Path, named) {
				continue
			}
			rows = append(rows, f)
			if f.Open != "" && !seen[f.Open] { // one gap per reason, at the first file: each row has its own
				seen[f.Open] = true
				gaps = append(gaps, buildGap(f.Open, f.Path+":0", "how "+f.Path+" is compiled (and every row with open "+f.Open+")"))
			}
		}
		return pagedList("CompiledFileList", rows, gaps, compiledRow), nil
	}
	return o
}

func compiledRow(f query.CompiledFile) *obj {
	o := newObj("CompiledFile")
	o.vals["file"], o.vals["further"], o.vals["compiler"] = f.Path, nilIfEmpty(f.Further), nilIfEmpty(f.Compiler)
	o.vals["target"], o.vals["open"] = nilIfEmpty(f.Target), nilIfEmpty(f.Open)
	return o
}
