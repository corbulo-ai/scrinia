package registry

import (
	"fmt"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// A summary conflict keeps one rule per callee and drops the others (catalog/merge.go). A Complete kept rule says no
// other input is invoked, no other value enters from outside and no other memory is written, so
// it may drop a rule only when the dropped one states nothing more of those: inputs it invokes or calls methods of,
// values from outside, writes. A dropped fact of that kind under a kept Complete rule is a closed answer that
// misses what the library's source says (audit C07-F5; context.WithCancel's ported rule invokes its parent, C07-F1).
func TestSummaryConflictsDropNoFactUnderComplete(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	c, err := catalog.New(pkgs...)
	require.NoError(t, err)
	// every summary rule of a callee, with its package's name
	type rule struct {
		pkg string
		s   *catalog.Summary
	}
	all := map[catalog.Callee][]rule{}
	for _, p := range pkgs {
		for i := range p.Entries {
			if e := &p.Entries[i]; e.Summary != nil {
				all[e.Callee] = append(all[e.Callee], rule{p.Name, e.Summary})
			}
		}
	}
	var lost []string
	seen := map[catalog.Callee]bool{}
	for _, x := range c.Conflicts {
		if x.Kind != "summary" || seen[x.Callee] {
			continue
		}
		seen[x.Callee] = true
		var kept *catalog.Summary
		for _, e := range c.Lookup(x.Callee) {
			if e.Summary != nil {
				kept = e.Summary
			}
		}
		if kept == nil || !kept.Complete {
			continue
		}
		for _, r := range all[x.Callee] {
			if r.s == kept {
				continue
			}
			var more []string
			if len(r.s.Invokes)+len(r.s.Callbacks) > len(kept.Invokes)+len(kept.Callbacks) {
				more = append(more, "invokes")
			}
			if len(r.s.Externals) > len(kept.Externals) {
				more = append(more, "externals")
			}
			if len(r.s.Writes) > len(kept.Writes) {
				more = append(more, "writes")
			}
			if len(more) > 0 {
				lost = append(lost, fmt.Sprintf("%s: kept %s (complete) drops %s's %v", x.Callee, x.Kept, r.pkg, more))
			}
		}
	}
	sort.Strings(lost)
	require.Empty(t, lost, "complete kept rules that drop stated facts")
}

// The rule kept of a callee (a hand-written one before a recorded one) replaces the others whole, so what a dropped rule
// established of the library's source is lost unless the kept one states it too. Two statements are asked after, whether or not
// the kept rule is Complete: each fact (a reader of the call relies on it), and that the call may panic, which a
// rule may instead say in words, with the source line, where that is one case the mark would overstate (PanicsOnly).
func TestSummaryConflictsDropNoFactAndNoPanic(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	c, err := catalog.New(pkgs...)
	require.NoError(t, err)
	stated := map[catalog.Callee][]*catalog.Entry{}
	for _, p := range pkgs {
		for i := range p.Entries {
			if e := &p.Entries[i]; e.Summary != nil {
				stated[e.Callee] = append(stated[e.Callee], e)
			}
		}
	}
	var lost []string
	seen := map[catalog.Callee]bool{}
	for _, x := range c.Conflicts {
		if x.Kind != "summary" || seen[x.Callee] {
			continue
		}
		seen[x.Callee] = true
		var kept []*catalog.Entry // one per range of versions
		for _, e := range c.Lookup(x.Callee) {
			if e.Summary != nil {
				kept = append(kept, e)
			}
		}
		for _, dropped := range stated[x.Callee] {
			for _, k := range kept {
				apart := !k.Versions.IsZero() && !dropped.Versions.IsZero() && (k.Module != dropped.Module || k.Versions != dropped.Versions)
				if k.Summary == dropped.Summary || apart { // a rule that states no version is of every one
					continue
				}
				for _, f := range dropped.Summary.Facts {
					if !slices.ContainsFunc(k.Summary.Facts, func(g catalog.Fact) bool { return reflect.DeepEqual(f, g) }) {
						lost = append(lost, fmt.Sprintf("%s: kept %s drops the fact %+v (compared with %+v)", x.Callee, x.Kept, f, f.Lit))
					}
				}
				if dropped.Summary.Panics && !k.Summary.Panics && k.Summary.PanicsOnly == "" {
					lost = append(lost, fmt.Sprintf("%s: kept %s drops that it may panic", x.Callee, x.Kept))
				}
			}
		}
	}
	sort.Strings(lost)
	lost = slices.Compact(lost)
	require.Empty(t, lost, "%d statements of dropped rules that the kept rule drops", len(lost))
}
