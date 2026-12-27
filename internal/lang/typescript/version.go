package typescript

import (
	"crypto/sha256"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
)

// VersionSalt is mixed into the language's version; tests change it to stand for a change of the language's code.
var VersionSalt string

// sourceVersion mixes the language's code version (codeversion: the code its units run: codePackages, without comments)
// and the grammars' fingerprints (their generated sources, ABI and the runtime), so a change to any of them re-runs the
// language's units and a comment edit does not.
func sourceVersion(g *grammars) ([32]byte, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return [32]byte{}, err
	}
	code = codeversion.Salted(code, VersionSalt)
	h := sha256.New()
	h.Write([]byte("typescript\n"))
	h.Write(code[:])
	for _, gr := range g.all() {
		fp := gr.Fingerprint()
		h.Write([]byte("grammar " + gr.Name() + "\n"))
		h.Write(fp[:])
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}
