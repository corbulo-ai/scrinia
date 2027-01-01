package gql

import (
	"context"
	"math"
	"regexp"

	"github.com/corbulo-ai/scrinia/internal/spelling"
)

var nameSeparators = regexp.MustCompile(`\.|::`)

// nearest are the repository functions whose names are closest to text, for a name that matches none: by edit
// distance between text and as many of the name's last parts as text has, ties by name. It is help for a mistyped
// name, not an answer: the function field stays null.
func (e *Engine) nearest(ctx context.Context, text string) ([]string, error) {
	st, err := findStep([]string{"callable"}, when{"repo": "yes"})
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	return e.shortened(spelling.Nearest(spelledAs(text, wrap(s).results()), math.MaxInt)), nil
}
