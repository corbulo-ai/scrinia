package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// settingRoles are the lines FileSettings answers. The others say how a program is run, how a stage is built, what a rule of a makefile does or
// what a record says of a deployment: programs, commands and deployments answer them.
var settingRoles = []model.KeyRole{model.KeySets, model.KeyPasses, model.KeyNames, model.KeyDocuments, model.KeyMentions, model.KeyImportsAll, model.KeyData}

// FileSettings are the keys the configuration data files under path prefix in state (query.Reader FileSettings), a file's in its order. The files
// are read for the question: their rows of data are not held.
func (r *reader) FileSettings(ctx context.Context, in string) (*query.FileSettings, error) {
	gr := r.gr
	out := &query.FileSettings{Absent: gr.absentFiles(func(c model.CodeClass, _ string) bool { return c == model.CodeClassConfig }), OutOfScope: gr.configOutOfScope()}
	failed := map[string]bool{}
	for _, a := range out.Absent {
		failed[a.Path] = true
	}
	ft := &gr.g.Manifest.Files
	for i := range ft.Path {
		p := ft.Strings.At(ft.Path[i])
		if !strings.HasPrefix(p, in) {
			continue
		}
		if ft.Unit[i] == model.NoIndex || ft.Class[i] != model.CodeClassConfig {
			// one the scope withheld is in OutOfScope, one whose unit failed in Absent
			if skip := ft.Skip[i]; !scopeSkip(skip) && !failed[p] && (p == in || ft.Class[i] == model.CodeClassConfig) {
				out.NotLines = append(out.NotLines, p)
			}
			continue
		}
		f, err := gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: ft.Unit[i], Part: ft.Part[i], Key: ft.File[i]})
		if err != nil {
			return nil, fmt.Errorf("memgraph: the data entries of %s: %w", p, err)
		}
		examples := f.Stamp.Model >= model.EnvironmentNamesVersion && gr.g.Pointer.Model >= model.EnvironmentNamesVersion
		for j, role := range f.Data.Role {
			if slices.Contains(settingRoles, role) {
				s := fileSetting(f, p, j)
				if examples {
					is := len(f.Scopes.Flags) > 0 && f.Scopes.Flags[0].Has(model.ScopeExample)
					s.Example = &is
				}
				out.Rows = append(out.Rows, s)
			}
		}
		for j, why := range f.Opaques.Reason {
			out.Absent = append(out.Absent, query.ConfigAbsent{Path: p, Reason: why.String(), Line: lineOf(f.LineStarts, f.Opaques.Site[j].Start)})
		}
	}
	return out, nil
}

// fileSetting is data entry i of file f, at path p.
func fileSetting(f *model.FileFragment, p string, i int) query.FileSetting {
	d := &f.Data
	s := query.FileSetting{Is: d.Role[i].String(), Variable: d.Cell[i] == model.CellEnv}
	s.Path, s.Line, s.Scope = p, lineOf(f.LineStarts, d.Site[i].Start), dataScopeName(f, d.Scope[i])
	if d.Key[i] != model.NoStr {
		s.Key = f.Strings.At(d.Key[i])
	}
	s.Source = query.ConfigDataFile
	switch d.Value[i] {
	case model.ValueLiteral:
		s.Value, s.Literal = f.Strings.At(f.Lits.Text[d.Lit[i]]), true
	case model.ValueInterpolated, model.ValueOpen:
		s.Value = f.Strings.At(f.Lits.Text[d.Lit[i]])
	case model.ValueWithheld:
		s.Withheld = true
	case model.ValueRef, model.ValueNone, model.ValueInvalid, model.ValueDefault:
	}
	for n := d.Refs[i].Off; n < d.Refs[i].Off+d.Refs[i].N; n++ {
		s.Refers = append(s.Refers, f.Strings.At(f.DataRefs.Name[n]))
	}
	return s
}
