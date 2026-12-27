package gql

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// UnreadUses is how many operations of rd give a value to code of which it is not known what it syncs, when not are the
// library callables known so.
func UnreadUses(ctx context.Context, rd query.Reader, not []string) (int, error) {
	p := &stateRecipe{}
	s, err := newRunner(rd, nil).run(ctx, p.upTo(p.unreadUses(not)))
	if err != nil {
		return 0, err
	}
	return len(wrap(s).results()), nil
}

// PlaceImplementers sets whether implements: asks its find of the implementers' answer (placedImplementers), and
// restores the setting when the returned function is called: a test compares the placed answers with the
// intersection over the whole generation.
func PlaceImplementers(on bool) (restore func()) {
	was := placeImplementers
	placeImplementers = on
	return func() { placeImplementers = was }
}
