package python

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// derivesByScan is the walk heirsOf replaced, kept here as the truth it must agree with: class c derives from qn when
// qn is one of its bases, or a base of a class of the unit among them, followed transitively.
func derivesByScan(u *unit, c *class, qn string, seen map[string]bool) bool {
	if seen[c.qn] {
		return false
	}
	seen[c.qn] = true
	for _, b := range c.bases {
		if b == qn {
			return true
		}
		if d := u.classes[b]; d != nil && derivesByScan(u, d, qn, seen) {
			return true
		}
	}
	return false
}

// TestHeirsOf: the subclass index answers what asking every class answered — a diamond's base has each class
// below it once, a cycle of bases ends, a base that is no class of the unit (a library's, an unresolved "?Call")
// still names its heirs — and is read again when a class or a base is added.
func TestHeirsOf(t *testing.T) {
	u := &unit{classes: map[string]*class{}}
	add := func(qn string, bases ...string) {
		u.classes[qn] = &class{qn: qn, bases: bases}
	}
	add("m.Base")
	add("m.Left", "m.Base")
	add("m.Right", "m.Base")
	add("m.Diamond", "m.Left", "m.Right")
	add("m.P", "m.Q")
	add("m.Q", "m.P") // a cycle
	add("m.Lib", "django.db.models.Model")
	add("m.Odd", "?Call")
	check := func() {
		t.Helper()
		names := []string{"django.db.models.Model", "?Call", "m.Nothing"}
		for qn := range u.classes {
			names = append(names, qn)
		}
		for _, qn := range names {
			var want, got []string
			for _, d := range u.classes {
				if derivesByScan(u, d, qn, map[string]bool{}) {
					want = append(want, d.qn)
				}
			}
			for _, d := range u.heirsOf(qn) {
				got = append(got, d.qn)
			}
			slices.Sort(want)
			slices.Sort(got)
			require.Equal(t, want, got, "the heirs of %s", qn)
		}
	}
	check()
	require.Len(t, u.heirsOf("m.Base"), 3, "the diamond derives from m.Base once")

	add("m.Late", "m.Diamond") // a class declared after the index was read
	check()
	u.classes["m.Lib"].bases = append(u.classes["m.Lib"].bases, "m.Base") // a library class's bases resolved later
	u.basesResolved++
	check()
}

// TestPackageOf: a dotted name is a package of the unit when a module's name continues it past a dot, read again
// when a module is added.
func TestPackageOf(t *testing.T) {
	u := &unit{mods: map[string]*module{"a.b.c": {}, "x": {}}}
	byScan := func(name string) bool {
		for qn := range u.mods {
			if strings.HasPrefix(qn, name+".") {
				return true
			}
		}
		return false
	}
	names := []string{"a", "a.b", "a.b.c", "a.b.c.d", "ab", "x", "y", "", "y.z"}
	for _, n := range names {
		require.Equal(t, byScan(n), u.packageOf(n), "package %q", n)
	}
	u.mods["y.z.w"] = &module{}
	for _, n := range names {
		require.Equal(t, byScan(n), u.packageOf(n), "package %q after y.z.w", n)
	}
}
