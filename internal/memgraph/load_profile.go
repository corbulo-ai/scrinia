package memgraph

import (
	"time"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
)

// LoadProfile is what a load cost.
type LoadProfile struct {
	Phases []PhaseCost
	Family map[graphaccess.Family]time.Duration // busy time emitting each family's rows (summed over units)
	Units  int                                  // build units held
	// CSRRows are the rows placed into the held adjacency, both directions summed: twice the edges when each row is
	// placed once per direction.
	CSRRows int
}

// PhaseCost is one load phase's wall time.
type PhaseCost struct {
	Name string
	Wall time.Duration
}
