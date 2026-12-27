package golang

import (
	"bytes"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// layoutSrc holds the shapes whose layouts print alike but are distinct types:
//   - Box[T] named in A (T any) and in B (T comparable): the type parameters differ in their constraint;
//   - Box[R] named in C (R is its second type parameter) and in D (its first);
//   - three types L: the package's, and two local ones of E in sibling blocks (typeOrd 0 and 1);
//   - H holds the package's L (through the alias PL) and F's local L: two members spelled "p.L".
const layoutSrc = `package p

type Box[T any] struct{ v T }

type L struct{ n int }

type PL = L

func A[T any]()        { var b Box[T]; _ = b }
func B[T comparable]() { var b Box[T]; _ = b }
func C[P, R any]()     { var b Box[R]; _ = b }
func D[R any]()        { var b Box[R]; _ = b }

func E() {
	{
		type L struct{ a [2]int }
		var x L
		_ = x
	}
	{
		type L struct{ b struct{ c int } }
		var y L
		_ = y
	}
}

func F() {
	type L struct{ a [3]int }
	type H struct {
		x L
		y PL
	}
	var h H
	_ = h
}
`

func layoutFiles() map[string]string {
	return map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": layoutSrc}
}

// layoutRow is one stored layout row, spelled: name, reason and member spellings.
type layoutRow struct {
	key     model.KeyHash
	text    string
	members []model.KeyHash
}

func layoutRows(t *testing.T, tr *translated) []layoutRow {
	t.Helper()
	require.Empty(t, tr.errs)
	require.Len(t, tr.units, 1)
	u := tr.units[0]
	l := &u.Layouts
	var out []layoutRow
	for i := range l.Type {
		var b strings.Builder
		b.WriteString(u.Strings.At(l.Name[i]))
		if l.Reason[i] != model.ReasonInvalid {
			b.WriteString(" unknown " + l.Reason[i].String())
		}
		sp := l.Inside[i]
		var members []model.KeyHash
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			b.WriteString(" | " + u.Strings.At(l.MemberName[k]))
			members = append(members, l.Member[k])
		}
		out = append(out, layoutRow{key: l.Type[i], text: b.String(), members: members})
	}
	return out
}

// Every distinct type the code names has its own layout row, even when it prints like another: the rows are
// keyed by type identity (the key bodies give the type), never by spelling. The answers are read from layoutSrc.
func TestLayouts_distinctTypesOfOneSpelling(t *testing.T) {
	rows := layoutRows(t, translateAll(t, layoutFiles()))
	var texts []string
	keys := map[model.KeyHash]string{}
	for _, r := range rows {
		texts = append(texts, r.text)
		prev, dup := keys[r.key]
		require.False(t, dup, "rows %q and %q share a type key", prev, r.text)
		keys[r.key] = r.text
	}
	sort.Strings(texts)
	require.Equal(t, []string{
		"p.Box[R] unknown MissingType",     // in C (R is its type parameter 1)
		"p.Box[R] unknown MissingType",     // in D (R is its type parameter 0)
		"p.Box[T any] unknown MissingType", // the generic type itself: its fields depend on T
		"p.Box[T] unknown MissingType",     // in A (T any)
		"p.Box[T] unknown MissingType",     // in B (T comparable)
		"p.H | p.L | p.L",                  // F's local L and the package's L
		"p.L",                              // the package's: an int field holds nothing in place
		"p.L | [2]int",                     // E's first local L
		"p.L | [3]int",                     // F's local L
		"p.L | struct{c int}",              // E's second local L
	}, texts)
	for _, r := range rows {
		if strings.HasPrefix(r.text, "p.H ") {
			require.Len(t, r.members, 2)
			require.NotEqual(t, r.members[0], r.members[1], "H's two members are two types")
		}
	}
}

// One type spelled two ways through an alias is one layout row: an instance over an alias is the instance over
// the aliased type (Go spec, "Alias declarations"; types.Identical). Reduced from lnd (tlv.RecordT[PartialSigType,
// PartialSig] with PartialSigType = tlv.TlvType6), tetragon (entryMap[ContainerID] and entryMap[PodSandboxID],
// both = string) and optimism (TestCfg[any], TestCfg[interface{}]), whose packages failed ("share type key"). The
// row keeps the least spelling, whichever value names it first. Answers read from the source.
func TestLayouts_aliasSpellingsOfOneType(t *testing.T) {
	src := `package p

type Rec[K any, V any] struct {
	k K
	v [1]V
}

type Six struct{ n int }

type SigType = Six

type ID = string

type Other = string

func A() { var r Rec[SigType, ID]; _ = r }
func B() { var r Rec[Six, Other]; _ = r }
func C() { var r Rec[Six, string]; _ = r }
`
	for _, order := range [][2]string{{"A", "C"}, {"C", "A"}} {
		files := map[string]string{"go.mod": "module p\n\ngo 1.25\n", "p.go": src}
		if order[0] == "C" { // the same functions in the other order: the spellings reach the layout in reverse
			files["p.go"] = strings.Replace(strings.Replace(src, "func A()", "func Z()", 1), "func C()", "func A()", 1)
		}
		rows := layoutRows(t, translateAll(t, files))
		var texts []string
		for _, r := range rows {
			texts = append(texts, r.text)
		}
		sort.Strings(texts)
		require.Equal(t, []string{
			"p.Rec[K, V any] unknown MissingType | [1]V", // the generic type itself
			"p.Rec[p.SigType, p.ID] | [1]p.ID | p.Six",   // A's, B's and C's instance: one type, its least spelling
			"p.Six",
		}, texts, "functions in order %v", order)
	}
}

// Translating the same checkout gives the same bytes every time: no map order or first-seen choice reaches the
// stored parts. Each translation is a fresh process-local run over the same files.
func TestLayouts_sameBytesEveryTranslation(t *testing.T) {
	first := translateAll(t, layoutFiles())
	require.Empty(t, first.errs)
	require.NotEmpty(t, first.parts)
	for i := 0; i < 20; i++ {
		again := translateAll(t, layoutFiles())
		require.Empty(t, again.errs)
		require.Equal(t, len(first.parts), len(again.parts), "translation %d", i)
		for k := range first.parts {
			require.True(t, bytes.Equal(first.parts[k], again.parts[k]), "translation %d: part %d differs", i, k)
		}
	}
}
