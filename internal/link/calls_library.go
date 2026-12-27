package link

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// standardModule is the module the standard library's slice units name (the library slice's selection reads it too).
const standardModule = "std"

// unseenLibraryCallers opens, with LibraryBodyNotImported, the caller sets of library callables that code the
// generation does not hold may call: a library callable's stored callers are only those in imported
// bodies, so without this a callable whose callers sit in a body the slice did not import would read as having none
// (wrong-closed). Code the generation does not hold is:
//   - a library unit's bodies (and initialisation) the slice did not import: they may call the unit's callables and
//     those of the units it imports, and any implementer of the interfaces those declare (openCallable);
//   - a package only such code imports (UnitRecord.NotImported), which the run never plans, and a package an import
//     resolves to with no unit (an external import: a dependency not held, served by declarations or by nothing): its
//     code may import any library package, so every library unit's callables are opened;
//   - the standard library's packages the slice reads as declarations only: they may call every unit of the standard
//     library's slice;
//   - a dispatch: a library slice's unit posts no implementer (portions.go), so an interface call never lists a library
//     method among its candidates, and an open one never opens it — every method of a library unit is opened
//     OpenDispatch (an interface call anywhere may run it).
//
// The repository's own units are never opened here: their callers are the repository's code and the stored rows.
func unseenLibraryCallers(ctx context.Context, in Input, scans []run.Result, ns *Nodes, ux *unitIndex, nl *nodeLookup,
	marks []*callsMarks) error {
	const why = model.ReasonLibraryBodyNotImported
	imports := ux.imports()
	library := func(i int) bool { return in.Units[i].Rec.Head.Origin == model.CodeOriginLibrary }
	everyLibrary := false
	for i := range in.Units {
		rec := &in.Units[i].Rec
		if len(rec.External.Path) > 0 {
			everyLibrary = true // code not in the generation: it may import any library package
		}
		if !library(i) {
			continue
		}
		if len(rec.NotImported) > 0 {
			everyLibrary = true
		}
		if rec.Strings.At(rec.Head.Library.Module) == standardModule {
			if err := openCallable(ns, ux, nl, marks, []int{i}, why); err != nil {
				return err
			}
		}
		partial := false
		if scans[i].State != run.StateFailed {
			err := withScan(ctx, in.Reader, scans[i].Output, func(sc *model.LinkScan) error {
				ex := &sc.Exports
				for r, f := range ex.Flags {
					if f&model.ExportBodyNotImported != 0 {
						partial = true
					}
					if ex.Kind[r] == model.DeclCallable && model.CallableKind(ex.Sub[r]) == model.CallableMethod {
						if _, has := marks[i].absentKeys[ex.Key[r]]; !has {
							marks[i].absentKeys[ex.Key[r]] = model.ReasonOpenDispatch
						}
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
		}
		if partial {
			if err := openCallable(ns, ux, nl, marks, append([]int{i}, imports[i]...), why); err != nil {
				return err
			}
		}
	}
	if everyLibrary {
		for i := range in.Units {
			if library(i) {
				if err := openCallable(ns, ux, nl, marks, []int{i}, why); err != nil {
					return err
				}
			}
		}
	}
	return ctx.Err()
}
