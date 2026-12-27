package registry

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// entryKindsOutsideTheCatalogue are the entry kinds something other than a catalogue rule produces.
var entryKindsOutsideTheCatalogue = map[model.EntryKind]string{
	model.EntryMain:      "the language's runner roles (derive across, role entries)",
	model.EntryInit:      "the language's runner roles",
	model.EntryTest:      "the language's runner roles and catalogue rules",
	model.EntryBenchmark: "the language's runner roles",
	model.EntryFuzz:      "the language's runner roles and catalogue rules",
	model.EntryExample:   "the language's runner roles",
	model.EntryHTTPRoute: "route and serve items (derive across)",
}

// entryKindsWithoutProducer are the entry kinds nothing produces yet, each with its reason.
var entryKindsWithoutProducer = map[model.EntryKind]string{
	model.EntryExported: "link's CallableOutside flag states it on the callable; no entry row",
	model.EntryMessage:  "framework recognisers: Cosmos message servers",
	model.EntryQuery:    "framework recognisers: Cosmos query servers, ABCI Query",
}

// TestEntryKinds: every entry kind has a producer — a rule of the shipped catalogue, or the language and route
// items listed above — or is listed with the reason it has none. A listed kind that gains a catalogue rule fails
// here, so the list stays current.
func TestEntryKinds(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	byRule := map[model.EntryKind]bool{}
	for _, p := range pkgs {
		for _, e := range p.Entries {
			for _, w := range e.Wiring {
				if w.Entry != model.EntryInvalid {
					byRule[w.Entry] = true
				}
			}
		}
		for _, f := range p.Files {
			if f.Entry != model.EntryInvalid {
				byRule[f.Entry] = true
			}
		}
	}
	for _, k := range model.EntryKindValues() {
		_, other := entryKindsOutsideTheCatalogue[k]
		reason, none := entryKindsWithoutProducer[k]
		switch {
		case none && (byRule[k] || other):
			t.Errorf("entry kind %v has a producer now; remove it from entryKindsWithoutProducer (%s)", k, reason)
		case !none && !byRule[k] && !other:
			t.Errorf("entry kind %v has no producer and no stated reason", k)
		}
	}
}
