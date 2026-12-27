package ported

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

var comparisonText = map[c.Comparison]string{c.CompareEq: "==", c.CompareNe: "!=", c.CompareLt: "<", c.CompareLe: "<=",
	c.CompareGt: ">", c.CompareGe: ">="}

// measured prints a measure of a position: the position, len(position) or cap(position).
func measured(m c.Measure, of string) string {
	switch m {
	case c.MeasureLen:
		return "len(" + of + ")"
	case c.MeasureCap:
		return "cap(" + of + ")"
	case c.MeasureInvalid, c.MeasureValue:
	}
	return of
}

func positionText(e c.Endpoint) string {
	s := endpointText(e)
	if e.Field != "" {
		s += "." + e.Field
	}
	return s
}

func literalText(l c.Literal) string {
	switch l.Kind {
	case c.LitNil:
		return "nil"
	case c.LitString:
		return strconv.Quote(l.Value)
	case c.LitInvalid, c.LitNumber, c.LitBool:
	}
	return l.Value
}

// factText prints a fact in the oracle file's notation, and the families it belongs to: what it is of, its
// measure, the kind of its right side, and whether it is conditional.
func factText(f c.Fact) (text string, families []string) {
	of := positionText(f.Of)
	family := map[model.PositionKind]string{model.PositionResult: "of a result", model.PositionArg: "of an argument",
		model.PositionReceiver: "of the receiver"}[f.Of.Kind]
	if f.Of.Field != "" {
		family += "'s field"
	}
	if f.Passed != nil {
		of, family = fmt.Sprintf("passed %d.%d", f.Passed.Callback, f.Passed.Param), "of a value a callback passes"
	}
	families = append(families, family, map[c.Measure]string{c.MeasureValue: "value", c.MeasureLen: "length", c.MeasureCap: "capacity"}[f.Measure])
	text = measured(f.Measure, of) + " " + comparisonText[f.Op] + " "
	if f.Lit != nil {
		text += literalText(*f.Lit)
		families = append(families, map[c.LitKind]string{c.LitNil: "nil", c.LitNumber: "number", c.LitString: "string", c.LitBool: "boolean"}[f.Lit.Kind])
	}
	if t := f.Term; t != nil {
		inner := positionText(t.Of)
		families = append(families, "term")
		if t.Before {
			inner += " before"
			families = append(families, "term before the call")
		}
		text += measured(t.Measure, inner)
		if t.Divide != 0 {
			text += "/" + strconv.Itoa(t.Divide)
			families = append(families, "term divided")
		}
		if t.Add != 0 {
			text += fmt.Sprintf("%+d", t.Add)
			families = append(families, "term added to")
		}
	}
	for i, w := range f.When {
		sep := " when "
		if i > 0 {
			sep = " and "
		}
		text += sep + measured(w.Measure, positionText(w.Of)) + " " + comparisonText[w.Op] + " " + literalText(w.Lit)
	}
	if len(f.When) > 0 {
		families = append(families, "conditional")
	}
	return text, families
}

// Every ported fact's rule validates (the catalogue assembles), every oracle line is a ported fact of its callee,
// and every family of ported facts has an oracle line read from the library source.
func TestFactOracles(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	_, err = c.New(p)
	require.NoError(t, err, "every ported rule, with its facts, validates")
	facts := map[string]map[string][]string{} // callee → fact text → families
	inData := map[string]bool{}
	total := 0
	for _, e := range p.Entries {
		if e.Summary == nil {
			continue
		}
		for _, f := range e.Summary.Facts {
			text, fams := factText(f)
			if facts[e.Callee.String()] == nil {
				facts[e.Callee.String()] = map[string][]string{}
			}
			facts[e.Callee.String()][text] = fams
			for _, fam := range fams {
				inData[fam] = true
			}
			total++
		}
	}
	require.Equal(t, 546, total, "ported facts: the 529 conditions the 447 recorded guarantees establish and 16 on passed values, "+
		"less the one of net/http.DefaultClient#Do, a record of the variable's type's method net/http.Client#Do, which states it, "+
		"plus strings.Trim's len(res) <= len(s) (strings.go Trim: s or a substring of it on every path, read in H11c) "+
		"and strings.TrimLeft's (strings.go:999-1043: s or a suffix of it, read in H12b)")
	raw, err := os.ReadFile("testdata/fact_oracles.txt")
	require.NoError(t, err)
	covered := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.SplitN(line, "|", 3)
		require.Len(t, f, 3, line)
		require.NotEmpty(t, f[2], "%s: an oracle line cites the library lines", f[0])
		fams, ok := facts[f[0]][f[1]]
		require.True(t, ok, "%s has no fact %q (it has %v)", f[0], f[1], keysOf(facts[f[0]]))
		for _, fam := range fams {
			covered[fam] = true
		}
	}
	var missing []string
	for fam := range inData {
		if !covered[fam] {
			missing = append(missing, fam)
		}
	}
	sort.Strings(missing)
	require.Empty(t, missing, "families of ported facts without an oracle line")
}

func keysOf(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// A reader of a call of one of these is told that what it returns is not nil, once.
func TestNewReadersAreNotNil(t *testing.T) {
	t.Parallel()
	p, err := Load()
	require.NoError(t, err)
	p, err = NeverNil(p)
	require.NoError(t, err)
	found := map[string][]string{}
	want := map[string][]string{"bytes#NewBuffer": {"res 0 != nil"}, "bytes#NewBufferString": {"res 0 != nil"}, "bytes#NewReader": {"res 0 != nil"}, "strings#NewReader": {"res 0 != nil"}}
	for i := range p.Entries {
		e := &p.Entries[i]
		if want[e.Callee.String()] == nil || e.Summary == nil {
			continue
		}
		for _, f := range e.Summary.Facts {
			text, _ := factText(f)
			found[e.Callee.String()] = append(found[e.Callee.String()], text)
		}
	}
	require.Equal(t, want, found)
}
