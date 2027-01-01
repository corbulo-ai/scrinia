package main

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// neverBroken are the entries that no program is Broken by, with the reason.
var neverBroken = map[string]string{
	"Len":                 "which number it is stays open",
	"Cap":                 "which number it is stays open",
	"String":              "a text is no number, so a division by it fails in another way than by 0",
	"ConstructCollection": "a collection is no number, so a division by it fails in another way than by 0",
}

// TestBindings: each meaning that a model uses is tested by programs whose divisions fail or do not by that meaning alone.
// A line of a program says after "= " what comes out and which entry decides it; a place without a mark is one that has to
// be Safe. Every such entry has a program that is Safe and one that is Broken.
func TestBindings(t *testing.T) {
	engine(t)
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	var mu sync.Mutex
	seen := map[string][]string{} // by entry, what its programs are
	t.Run("programs", func(t *testing.T) {
		for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/bindings"), "*.txtar") {
			language := heldfixture.Name(path)
			t.Run(language, func(t *testing.T) {
				t.Parallel()
				a := heldfixture.Read(t, path)
				want := marks(language, a.Files)
				for _, p := range proofOf(t, language, a.Files).Places {
					said, err := json.Marshal(p)
					ok(t, err)
					mark, marked := want[p.Place]
					if !marked {
						mark = "Safe"
					}
					status, entry, _ := strings.Cut(mark, ": ")
					if string(p.Status) != status {
						t.Errorf("%s is %s, want %s: %s", p.Place, p.Status, mark, said)
					}
					delete(want, p.Place)
					if marked {
						mu.Lock()
						seen[entry] = append(seen[entry], status)
						mu.Unlock()
					}
				}
				for at, mark := range want {
					t.Errorf("%s is not verified, want %q", at, mark)
				}
			})
		}
	})
	for _, b := range bindings.Table() {
		is := seen[b.Entry]
		if b.Does == "" && b.OfTruths == "" && b.Is == "" {
			continue
		}
		slices.Sort(is)
		t.Logf("%-12s %-7s %s", b.List, b.Entry, strings.Join(is, ", "))
		if !slices.Contains(is, "Safe") {
			t.Errorf("%s of %s has no program that is Safe", b.Entry, b.List)
		}
		if reason := neverBroken[b.Entry]; (reason == "") != slices.Contains(is, "Broken") {
			t.Errorf("%s of %s: its programs are %v, and that none is Broken has the reason %q", b.Entry, b.List, is, reason)
		}
	}
}
