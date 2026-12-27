package solidity

import (
	"crypto/sha256"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// sourceVersion mixes the language's code version (codeversion: the code its units run: codePackages, without comments)
// and the grammar's fingerprint (its generated sources, ABI and the runtime), so a change to any of them re-runs the
// language's units and a comment edit does not.
func sourceVersion(g *treesitter.Grammar) ([32]byte, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	h.Write([]byte("solidity\n"))
	h.Write(code[:])
	fp := g.Fingerprint()
	h.Write([]byte("grammar " + g.Name() + "\n"))
	h.Write(fp[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}
