package pipeline

import (
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// failureLog collects every unit of the run that failed alone, with what its failure leaves absent,
// for the manifest's failure table (store.FailureTable).
type failureLog struct{ rows []store.Failure }

// add records r when it failed: files are the checkout paths it would have published, units the published units
// (rows of the publication's units) whose portions it leaves absent.
func (l *failureLog) add(r run.Result, files []string, units []int) {
	if r.State == run.StateFailed {
		l.rows = append(l.rows, store.FailureOf(r, files, units))
	}
}

// checkoutPaths are the paths of paths that are the checkout's, in order: a held library's run paths
// (lang.LibraryOfRunPath) are left out.
func checkoutPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		if _, _, _, lib := lang.LibraryOfRunPath(p); !lib {
			out = append(out, p)
		}
	}
	return out
}

// translated records the translate sub-units of published unit i that failed alone (store.FailedRows): each names
// the file it translates and the unit, whose callables it leaves absent.
func (l *failureLog) translated(i int, u store.Unit) {
	f := &u.Rec.Failed
	at := u.Rec.Strings.At
	for k := range f.Name {
		l.rows = append(l.rows, store.Failure{Stage: model.StageTranslate, Class: f.Class[k], Reason: f.Reason[k], Unit: at(f.Name[k]),
			Message: at(f.Message[k]), Files: []string{at(f.Path[k])}, Units: []int{i}})
	}
}
