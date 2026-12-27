package golang

import "github.com/corbulo-ai/scrinia/internal/codeversion"

// VersionSalt is mixed into the language's version; tests change it to stand for a change of the language's code.
var VersionSalt string

// sourceVersion is the language's code version (codeversion: the code its units run: codePackages, without comments), so a change here re-translates Go files and nothing else, and a comment edit re-translates nothing.
func sourceVersion() ([32]byte, error) {
	v, err := codeversion.OfPackages(codePackages...)
	return codeversion.Salted(v, VersionSalt), err
}
