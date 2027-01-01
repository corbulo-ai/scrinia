package catalog

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// pkgWith builds a fresh package (fresh pointers every call) with one wiring rule, one conditional write and one
// tag rule; mutate edits the copy before it is assembled.
func pkgWith(mutate func(p *Package)) *Package {
	path, handler := Arg(0), Arg(1)
	write := Arg(0)
	p := &Package{ID: 7, Name: "lib", Entries: []Entry{
		{Callee: Fn("example.com/lib", "Handle"), Source: "rule 1", Wiring: []Wiring{{Kind: WireRoute, Path: &path, Handler: &handler}}},
		{Callee: Fn("example.com/lib", "Fill"), Summary: &Summary{Params: 1, Conditional: []Conditional{{Write: &write, Cond: Condition{Path: "panic"}}}},
			Source: "rule 2"},
	}, Tags: []TagRule{{Key: "lib", Source: "rule 3", Config: model.ConfigSource(1)}}}
	if mutate != nil {
		mutate(p)
	}
	return p
}

func digests(t *testing.T, p *Package) map[string]model.KeyHash {
	t.Helper()
	c, err := New(p)
	require.NoError(t, err)
	out := map[string]model.KeyHash{}
	for _, k := range []string{"example.com/lib#Handle", "example.com/lib#Fill", "tag:lib"} {
		out[k] = c.Digest(Key(k))
	}
	return out
}

// Rule digests are of content (drift 7 of the 7f audit): two catalogues assembled from separately allocated but
// equal packages agree, and a change below a pointer (a wiring endpoint, a conditional write) changes the digest of
// that rule only.
func TestDigestsAreOfContent(t *testing.T) {
	a, b := digests(t, pkgWith(nil)), digests(t, pkgWith(nil))
	for k, d := range a {
		require.NotEqual(t, model.KeyHash{}, d, k)
	}
	require.Equal(t, a, b, "equal catalogues, separate allocations")

	endpoint := digests(t, pkgWith(func(p *Package) { p.Entries[0].Wiring[0].Path.Index = 2 }))
	require.NotEqual(t, a["example.com/lib#Handle"], endpoint["example.com/lib#Handle"], "a wiring endpoint below a pointer")
	require.Equal(t, a["example.com/lib#Fill"], endpoint["example.com/lib#Fill"])

	cond := digests(t, pkgWith(func(p *Package) { p.Entries[1].Summary.Conditional[0].Write.Index = 3 }))
	require.NotEqual(t, a["example.com/lib#Fill"], cond["example.com/lib#Fill"], "a conditional write below a pointer")

	tag := digests(t, pkgWith(func(p *Package) { p.Tags[0].Config = model.ConfigSource(2) }))
	require.NotEqual(t, a["tag:lib"], tag["tag:lib"], "a tag rule")
}

// A rule's digest is of its content, never of its position: the same rules listed in another order give every
// callee the same digest.
func TestDigestIndependentOfOrder(t *testing.T) {
	a := digests(t, pkgWith(nil))
	b := digests(t, pkgWith(func(p *Package) { p.Entries[0], p.Entries[1] = p.Entries[1], p.Entries[0] }))
	require.Equal(t, a, b)
}

// Every Entry field a consumer reads is digested: a field added to Entry fails here until it is in entryContent or
// named in entryUnread.
func TestEntryContentCoversEveryField(t *testing.T) {
	digested := map[string]bool{}
	ct := reflect.TypeOf(entryContent{})
	for i := 0; i < ct.NumField(); i++ {
		digested[ct.Field(i).Name] = true
	}
	for _, f := range entryUnread {
		require.False(t, digested[f], "%s is both digested and listed unread", f)
		digested[f] = true
	}
	et := reflect.TypeOf(Entry{})
	for i := 0; i < et.NumField(); i++ {
		if f := et.Field(i); f.IsExported() {
			require.True(t, digested[f.Name], "Entry.%s is neither digested nor listed unread", f.Name)
		}
	}
}

// A changed operand role, role completeness, variadic role or interface contract changes the rule's digest (across
// reads each), and only that rule's.
func TestDigestCoversRolesAndContract(t *testing.T) {
	base := digests(t, pkgWith(nil))
	for name, mutate := range map[string]func(e *Entry){
		"roles":          func(e *Entry) { e.Roles = []OperandRole{{Role: model.EffectRole(1), At: Arg(0)}} },
		"roles complete": func(e *Entry) { e.RolesComplete = true },
		"roles variadic": func(e *Entry) { e.RolesVariadic = true },
		"beside":         func(e *Entry) { e.Beside = true },
		"contract":       func(e *Entry) { e.Contract = true },
	} {
		got := digests(t, pkgWith(func(p *Package) { mutate(&p.Entries[1]) }))
		require.NotEqual(t, base["example.com/lib#Fill"], got["example.com/lib#Fill"], name)
		require.Equal(t, base["example.com/lib#Handle"], got["example.com/lib#Handle"], name)
	}
}
