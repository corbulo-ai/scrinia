package memgraph

import "github.com/corbulo-ai/scrinia/internal/codeversion"

// reachCode is the version of the code a stored record of the held graph is computed through (the reach, below, wiring,
// network, sync and similarity runs): the code it runs (codeversion, codePackages), so it names each
// record (store.GenReachName and the others) and a record another version computed is never read.
var reachCode = codeversion.Must(codeversion.OfPackages(codePackages...))

// ReachCode is the version of the code that computes the reach run (the code it runs, codePackages).
func ReachCode() [32]byte { return reachCode }
