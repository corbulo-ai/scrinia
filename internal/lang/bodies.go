package lang

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// NamedBody is one translated callable with its name in the unit.
type NamedBody struct {
	Name string
	Body *model.Body
	Row  uint32 // its row of the file's Callables table (set when read back from a stored fragment)
}

// AddBodies adds bodies to a translate sub-unit's fragment as sections keyed by their rows of the file's
// Callables table, from row on.
func AddBodies(b *store.Builder, row uint32, bodies []NamedBody) error {
	for i, nb := range bodies {
		if err := b.Add(store.SecBody, 0, row+uint32(i), nb.Body); err != nil {
			return fmt.Errorf("storing %s: %w", nb.Name, err)
		}
	}
	return nil
}
