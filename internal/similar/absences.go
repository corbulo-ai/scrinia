package similar

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Absence is a part of the generation whose facts a run unit that failed alone left out, as the held
// graph states its absences: a build unit (Dir: its directory, the scope it may hide members in), a file (Dir: its
// directory; Unit the unit publishing it, NoIndex when none), or the whole generation (All). A class whose scope it
// is in may miss members: it carries an absent break standing at the unit (NoIndex: the generation).
type Absence struct {
	Unit   uint32
	Dir    string
	All    bool
	Reason model.Reason
}

// within reports whether directory d is in the scope of an absence at directory at: the same directory or one below
// it (a unit's directory holds its files and its nested directories may hold other units; reading them as in scope
// only ever opens a class).
func within(d, at string) bool {
	return at == "" || at == "." || d == at || strings.HasPrefix(d, at+"/")
}
