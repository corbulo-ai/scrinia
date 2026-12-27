package store

import (
	"encoding/hex"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// callLayerCode is the version of the code that computes the call layer from the generation's stored portions
// (BuildCallLayer): this package's own sources (codeversion), computed at init. Part of the call layer's record name
// (GenCallLayerName), and of the reach record's (GenReachName), computed from the call layer.
var callLayerCode = codeversion.Must(codeversion.Of(ownSource))

// modelCode is the version of the model's code (its own sources), computed at init: part of the name of a record whose
// keys the model's helpers write (GenSimilarityName).
var modelCode = codeversion.Must(codeversion.Of(model.Source()))

// codeName is a named record's name: its kind's name and the version of the code that computes it, so a record
// computed by other code is another record (the key lists every input) and never served.
func codeName(kind string, code [32]byte) string {
	return kind + "." + hex.EncodeToString(code[:codeChars/2])
}

// codeChars are the characters of a record name that state its code: what follows the kind and its dot.
const codeChars = 32
