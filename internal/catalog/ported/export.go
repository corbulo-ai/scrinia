package ported

import (
	"bytes"
	"compress/gzip"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/catalog/record"
)

// Records decodes the embedded vocabulary strictly, one record per library function, as its lines state them
// (before the ported repairs Load applies).
func Records() ([]record.Record, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("opening the ported catalogue: %w", err)
	}
	out, err := record.Decode(zr)
	if err != nil {
		return nil, fmt.Errorf("decoding the ported catalogue: %w", err)
	}
	return out, zr.Close()
}
