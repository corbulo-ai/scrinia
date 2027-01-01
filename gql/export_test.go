package gql

import (
	"context"
	"regexp"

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

// FlowListing is the flow of the function of the full name given, where a flow lists the kinds given and no other.
func FlowListing(ctx context.Context, rd query.Reader, function string, kinds []string) (*query.Section, error) {
	w := when{}
	names(w, nameOf("callable", "^"+regexp.QuoteMeta(function)+"$"))
	of, err := findStep([]string{"callable"}, w)
	if err != nil {
		return nil, err
	}
	flow, err := queryStep(flowQueryOf(kinds), nil, false)
	if err != nil {
		return nil, err
	}
	flow.Do, flow.Args = doFrom, []int{0}
	return newRunner(rd, nil).run(ctx, recipe{of, flow})
}

// WaysOf is what Block.succs says of the ways of a block, given as the rows the index stores.
func WaysOf(s *query.Section) (kinds []string, err error) {
	ways, err := (&Engine{}).flowEdges(wrap(s), false)
	for _, w := range ways {
		kinds = append(kinds, w.ed.EdgeKind)
	}
	return kinds, err
}
