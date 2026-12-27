package catalog

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// RequestMethodOfToken is the method a method-prefixed path's token names ("POST" in "POST /", PathMethodPrefixed):
// the upper-cased name of a model.RequestMethod; ok false for any other token.
func RequestMethodOfToken(token string) (model.RequestMethod, bool) {
	for _, m := range model.RequestMethodValues() {
		if m != model.MethodAny && m != model.MethodNone && strings.ToUpper(strings.TrimPrefix(m.String(), "Method")) == token {
			return m, true
		}
	}
	return model.MethodInvalid, false
}
