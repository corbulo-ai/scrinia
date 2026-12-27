package link

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// unitRoots are the callable flags that load their unit: the program's entry, a test the language's runner calls,
// a callable code outside the repository can call (that code imports the unit).
const unitRoots = model.CallableMain | model.CallableTest | model.CallableOutside

// loadedUnits reports per unit whether it is loaded by an entry, so that its initialisers run (RoleInit is
// "runs when its build unit is loaded"; an initialiser is reached from the entries through imports, not a root of
// its own — for Go, a package linked into a program; for TypeScript, a module an entry or a loaded module imports).
// A unit is loaded when it holds an entry (unitRoots), a test file's initialiser (the test runner loads the file),
// or a file a catalogue file rule's convention routes (the framework loads it, routedFiles), and every unit it
// imports is loaded, through any chain of imports. Only a loaded unit's initialisers keep the CallableInit entry flag
// in the call layer; the scan keeps every initialiser's flag (a unit-local fact).
//
// A missing fact authorises no "not loaded", so a unit is also taken as loaded when its record states no import
// list (its language stores none: no row of UnitRecord.Imports; whoever imports such a unit states nothing either,
// so whether it is loaded is unknown) or its link scan failed (it states no flags). A unit that states its list is
// imported only by units the import rows name, so its loading is decided by the rows. The record has no separate
// "imports stated" fact: a unit that states an empty list (a package importing no repository unit) is taken as
// stating none, and its initialisers keep the flag — an over-statement, never a wrong "not loaded".
func loadedUnits(ctx context.Context, in Input, scans []run.Result, ux *unitIndex) ([]bool, error) {
	n := len(in.Units)
	loaded := make([]bool, n)
	var stack []int
	for p := range in.Units {
		root := scans[p].State == run.StateFailed || len(in.Units[p].Rec.Imports.ImportPath) == 0 ||
			len(routedFiles(in, p)) > 0
		if !root {
			err := withScan(ctx, in.Reader, scans[p].Output, func(sc *model.LinkScan) error {
				for _, f := range sc.Callables.Flags {
					if f&unitRoots != 0 || f&model.CallableInit != 0 && f&model.CallableTestFile != 0 {
						root = true
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
		if root {
			loaded[p] = true
			stack = append(stack, p)
		}
	}
	imports := ux.imports()
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, q := range imports[p] {
			if !loaded[q] {
				loaded[q] = true
				stack = append(stack, q)
			}
		}
	}
	return loaded, nil
}
