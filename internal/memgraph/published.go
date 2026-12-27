package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// publishedSince is the first model version whose link rows state the names libraries publish their declarations under
// (model.LinkPublished).
const publishedSince = 260

// CopiesUnnamed counts the copies of library files a generation made before publishedSince holds (query.Reader
// CopiesUnnamed), from its coverage. A library that only a remapping names is in no coverage line, so it is not counted.
func (r *reader) CopiesUnnamed() int64 {
	if r.gr.g.Pointer.Model >= publishedSince {
		return 0
	}
	var n int64
	for _, c := range r.gr.Coverage() {
		if strings.HasSuffix(c.Label, model.CoverageSharedIdentity) { // the language's name stands before it
			n += c.N
		}
	}
	return n
}
