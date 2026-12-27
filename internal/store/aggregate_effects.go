package store

import (
	"fmt"
	"io"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// checkRanges checks a table's site ranges: off has one entry per row plus one, starts at 0, ends at the site
// table's length, and each row's range holds the sites it states.
func checkRanges(what string, off []uint32, counts []uint64, sites int) error {
	n := len(counts)
	if len(off) != n+1 || off[0] != 0 || int(off[n]) != sites {
		return corrupt("aggregate portion %s sites do not cover their site table", what)
	}
	for i := 0; i < n; i++ {
		if off[i+1] < off[i] || uint64(off[i+1]-off[i]) != counts[i] {
			return corrupt("aggregate portion %s row %d states %d sites and holds %d", what, i, counts[i], int64(off[i+1])-int64(off[i]))
		}
	}
	return nil
}

// checkEffects checks the effect, unclassified library, key-read and tag-key tables of an aggregate portion: equal
// columns, strings in the pool, site ranges, and the key order of each keyed table (one row per key).
func checkEffects(p *model.AggregatePortion) error {
	str := func(xs ...model.StrIx) bool {
		for _, x := range xs {
			if x != model.NoStr && int(x) >= p.Strings.Len() {
				return false
			}
		}
		return true
	}
	e, es := &p.Effects, &p.EffectSites
	if n := len(e.Class); len(e.Kind) != n || len(e.Library) != n || len(e.Sites) != n || len(e.Callables) != n || len(e.Open) != n ||
		len(es.Op) != len(es.Callable) || len(es.Open) != len(es.Callable) || !str(e.Library...) {
		return corrupt("aggregate portion effect row columns differ")
	}
	if err := checkRanges("effect", e.Off, e.Sites, len(es.Callable)); err != nil {
		return err
	}
	for i := 1; i < len(e.Class); i++ {
		a, b := i-1, i
		less := e.Class[a] < e.Class[b] || e.Class[a] == e.Class[b] && (e.Kind[a] < e.Kind[b] ||
			e.Kind[a] == e.Kind[b] && p.Strings.At(e.Library[a]) < p.Strings.At(e.Library[b]))
		if !less {
			return corrupt("aggregate portion effect rows are not one row per key in key order")
		}
	}
	u := &p.Unclassified
	if n := len(u.Class); len(u.Library) != n || len(u.Sites) != n || !str(u.Library...) {
		return corrupt("aggregate portion unclassified library columns differ")
	}
	for i := 1; i < len(u.Class); i++ {
		a, b := i-1, i
		if less := u.Class[a] < u.Class[b] || u.Class[a] == u.Class[b] && p.Strings.At(u.Library[a]) < p.Strings.At(u.Library[b]); !less {
			return corrupt("aggregate portion unclassified library rows are not one row per key in key order")
		}
	}
	k := &p.KeyReads
	if n := len(k.Class); len(k.State) != n || len(k.Text) != n || len(k.Param) != n || len(k.Callable) != n || len(k.Op) != n ||
		len(k.Arg) != n || len(k.Library) != n || len(k.Open) != n || !str(k.Text...) || !str(k.Library...) {
		return corrupt("aggregate portion key-read columns differ")
	}
	for i := range k.Class {
		if (k.State[i] == model.KeyStateLiteral) != (k.Text[i] != model.NoStr) || (k.State[i] == model.KeyStateParameter) != (k.Param[i] != model.NoIndex) {
			return corrupt("aggregate portion key read %d states a key its state does not have", i)
		}
	}
	t := &p.TagKeys
	if n := len(t.Class); len(t.Key) != n || len(t.Type) != n || len(t.Field) != n || !str(t.Key...) {
		return corrupt("aggregate portion tag-key columns differ")
	}
	// Default is empty in a portion written before it was recorded, else one per row (NoStr: no default)
	if len(t.Default) != 0 && len(t.Default) != len(t.Class) {
		return corrupt("aggregate portion tag-key defaults differ from its rows")
	}
	for _, d := range t.Default {
		if d != model.NoStr && !str(d) {
			return corrupt("aggregate portion tag-key default names a missing string")
		}
	}
	if len(t.Role) != len(t.Default) {
		return corrupt("aggregate portion tag-key roles differ from its defaults")
	}
	for i, r := range t.Role {
		if r != model.TagName && r != model.TagPrefix || r == model.TagPrefix && t.Default[i] != model.NoStr {
			return corrupt("aggregate portion tag-key row has role %s", r)
		}
	}
	return nil
}

// PrintEffects writes the effect rows, unclassified library rows, key-read rows and tag-key rows of a unit's
// aggregate portion, one line per row in table order; sites and reads name their callable (names: the unit's
// callables' names in unit-wide order).
func PrintEffects(w io.Writer, p *model.AggregatePortion, names []string) error {
	name := func(c uint32) (string, error) {
		if int(c) >= len(names) {
			return "", corrupt("a site names callable %d of %d", c, len(names))
		}
		return names[c], nil
	}
	sites := func(callables []uint32) ([]string, error) {
		out := make([]string, 0, len(callables))
		for _, c := range callables {
			n, err := name(c)
			if err != nil {
				return nil, err
			}
			out = append(out, n)
		}
		return out, nil
	}
	e, es := &p.Effects, &p.EffectSites
	for i := range e.Class {
		ss, err := sites(es.Callable[e.Off[i]:e.Off[i+1]])
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "  effect %v %v %s: sites %d callables %d open %d %v\n", e.Class[i], e.Kind[i], p.Strings.At(e.Library[i]),
			e.Sites[i], e.Callables[i], e.Open[i], ss); err != nil {
			return err
		}
	}
	u := &p.Unclassified
	for i := range u.Class {
		if _, err := fmt.Fprintf(w, "  unclassified %v %s: sites %d\n", u.Class[i], p.Strings.At(u.Library[i]), u.Sites[i]); err != nil {
			return err
		}
	}
	k := &p.KeyReads
	for i := range k.Class {
		n, err := name(k.Callable[i])
		if err != nil {
			return err
		}
		key := "the operand"
		switch k.State[i] {
		case model.KeyStateLiteral:
			key = fmt.Sprintf("%q", p.Strings.At(k.Text[i]))
		case model.KeyStateParameter:
			key = fmt.Sprintf("parameter %d", k.Param[i])
		case model.KeyStateInvalid, model.KeyStateOther:
			if k.Arg[i] == model.NoIndex {
				key = "unknown arguments"
			}
		}
		if _, err := fmt.Fprintf(w, "  key read %v %v %s by %s in %s open %d\n", k.Class[i], k.State[i], key, p.Strings.At(k.Library[i]), n, k.Open[i]); err != nil {
			return err
		}
	}
	t := &p.TagKeys
	for i := range t.Class {
		if _, err := fmt.Fprintf(w, "  tag key %v %s\n", t.Class[i], p.Strings.At(t.Key[i])); err != nil {
			return err
		}
	}
	return nil
}

// PrintTests writes the test shape rows and fixed counts of a unit's aggregate portion: one line per test case in
// callable order (names: the unit's callables' names in unit-wide order), then the counts.
func PrintTests(w io.Writer, p *model.AggregatePortion, names []string) error {
	t := &p.Tests
	for i, c := range t.Callable {
		if int(c) >= len(names) {
			return corrupt("a test shape names callable %d of %d", c, len(names))
		}
		if _, err := fmt.Fprintf(w, "  test %s: %v asserts %d doubles %d sleeps %d\n", names[c], t.Role[i], t.Asserts[i], t.Doubles[i], t.Sleeps[i]); err != nil {
			return err
		}
	}
	n := &p.Counts
	_, err := fmt.Fprintf(w, "  counts: exported %d test files %d without a case %d test cases %d\n", n.Exported, n.TestFiles, n.TestFilesWithoutCase, n.TestCases)
	return err
}
