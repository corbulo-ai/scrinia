package across

import (
	"sync"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
)

// Version is the code version of derive across (codeversion: the code its units run: codePackages, without comments): a change here redoes every function group, and a comment edit redoes nothing. It is computed once
// per process: every function group's key reads it (groupInputs), and computing it strips the comments of every source
// of those packages (192.8s of CPU over a Sentry head's 5,000 groups for this package's sources alone, when it was
// computed per group).
var Version = sync.OnceValues(func() ([32]byte, error) { return codeversion.OfPackages(codePackages...) })
