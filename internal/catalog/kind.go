package catalog

import "fmt"

// PackageKind is where a package's rules come from. Its order is their precedence: per callee, kind of fact and version range, the rule of the lowest kind that states the fact wins; a rule of
// a higher kind stating it too is not applied and is recorded as a Conflict.
type PackageKind uint8

// Package kinds, from the highest precedence to the lowest.
const (
	PackageHand    PackageKind = iota // hand-written: reviewed knowledge
	PackagePorted                     // converted from the old index's reviewed tables (catalog/ported)
	PackageHunted                     // written from a library's documentation and source by the hunt (catalog/hunted)
	PackageSummary                    // a run's library summaries: one entry per summarised callee no other rule states
)

func (k PackageKind) String() string {
	switch k {
	case PackageHand:
		return "hand"
	case PackagePorted:
		return "ported"
	case PackageHunted:
		return "hunted"
	case PackageSummary:
		return "summary"
	}
	return fmt.Sprintf("PackageKind(%d)", uint8(k))
}
