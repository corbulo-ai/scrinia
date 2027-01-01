package function

import (
	"strconv"
	"testing"

	"github.com/corbulo-ai/scrinia/verification"
)

// TestEach_ends: a place that fails for more numbers than one, as an index does for each past the end, is not asked for one after the
// other: it is asked once without the first. Of a truth both values are taken not to be so, one after the other.
func TestEach_ends(t *testing.T) {
	for name, c := range map[string]struct {
		is    func(asked int) string
		times int
	}{
		"numbers": {strconv.Itoa, 2},
		"below 0": {func(n int) string { return strconv.Itoa(-n) }, 2},
		"truths":  {func(n int) string { return strconv.FormatBool(n%2 == 0) }, 3},
	} {
		asked := 0
		x := &checking{}
		found, err := x.each(t.Context(), func() ([]verification.Found, *shut, error) {
			if asked++; asked > 10 {
				t.Fatalf("%s: it is asked again and again", name)
			}
			not := &verification.Taken{Of: "v", Why: "a call gives it", Is: c.is(asked)}
			return []verification.Found{{Way: []string{"a:1"}, Needs: []verification.Missing{{Kind: verification.LacksCall, Not: not}}}}, &shut{}, nil
		})
		if err != nil || asked != c.times || len(found) != 1 || len(x.perhaps) != c.times-1 {
			t.Errorf("%s: asked %d times, found %+v, before %+v, %v", name, asked, found, x.perhaps, err)
		}
	}
}
