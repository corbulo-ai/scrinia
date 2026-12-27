package translate

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PrintData writes a data file's rows in the canonical notation: one line per scope, then one per
// entry with its line, role, cell, key, value, references, scope and rule (rule names the catalogue package that
// made the row: ruleName of its framework; a data key has none).
func PrintData(w io.Writer, f *model.FileFragment, ruleName func(model.FrameworkID) string) error {
	str := func(i model.StrIx) string {
		if i == model.NoStr || int(i) >= f.Strings.Len() {
			return ""
		}
		return f.Strings.At(i)
	}
	line := func(off uint32) int {
		return sort.Search(len(f.LineStarts), func(i int) bool { return f.LineStarts[i] > off })
	}
	var out strings.Builder
	p := func(format string, args ...any) { out.WriteString(fmt.Sprintf(format, args...) + "\n") }
	s := &f.Scopes
	for i := range s.Kind {
		t := fmt.Sprintf("scope %d %v", i, s.Kind[i])
		if name := str(s.Name[i]); name != "" {
			t += " " + strconv.Quote(name)
		}
		if s.Parent[i] != model.NoIndex {
			t += fmt.Sprintf(" in %d", s.Parent[i])
		}
		if s.Flags[i]&model.ScopeLast != 0 {
			t += " last"
		}
		if s.Flags[i]&model.ScopeChanges != 0 {
			t += " changes"
		}
		if s.Flags[i]&model.ScopeExample != 0 {
			t += " example"
		}
		p("%s", t)
	}
	for i, at := range f.Opaques.Site {
		p("skipped L%d %v", line(at.Start), f.Opaques.Reason[i])
	}
	d, r := &f.Data, &f.DataRefs
	for i := range d.Role {
		t := fmt.Sprintf("entry L%d %v", line(d.Site[i].Start), d.Role[i])
		if d.Cell[i] != model.CellInvalid {
			t += " " + d.Cell[i].String()
		}
		if k := str(d.Key[i]); k != "" {
			t += " " + k
		}
		if path := str(d.Path[i]); path != str(d.Key[i]) {
			t += " path " + strconv.Quote(path)
		}
		switch v := d.Value[i]; v {
		case model.ValueNone, model.ValueInvalid:
		case model.ValueRef:
			t += " = ref"
		case model.ValueWithheld:
			t += " = withheld"
		case model.ValueLiteral, model.ValueInterpolated, model.ValueOpen, model.ValueDefault:
			t += fmt.Sprintf(" = %v %s", v, strconv.Quote(f.Strings.At(f.Lits.Text[d.Lit[i]])))
		}
		if sp := d.Refs[i]; sp.N > 0 {
			var refs []string
			for k := sp.Off; k < sp.Off+sp.N; k++ {
				refs = append(refs, fmt.Sprintf("%v %s@%d", r.Cell[k], str(r.Name[k]), r.Scope[k]))
			}
			t += " refs [" + strings.Join(refs, ", ") + "]"
		}
		t += fmt.Sprintf(" scope %d", d.Scope[i])
		if d.Role[i] != model.KeyData {
			t += " rule " + ruleName(d.Framework[i])
		}
		p("%s", t)
	}
	_, err := io.WriteString(w, out.String())
	return err
}
