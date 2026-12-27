package derive

import "github.com/corbulo-ai/scrinia/internal/codeversion"

// VersionSalt is mixed into the derive version; tests change it to stand for a change of derive's logic.
var VersionSalt string

// Version is the code version of derive (codeversion: the code its units run: codePackages, without comments): a change here redoes the derive step, and a comment edit redoes nothing.
func Version() ([32]byte, error) {
	v, err := codeversion.OfPackages(codePackages...)
	return codeversion.Salted(v, VersionSalt), err
}
