package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGQL_AValueGivenToAStatementNotModelled: in Python a value can be put into an attribute that its class does not declare,
// which is a statement the graph does not model. Where a value goes is not complete then: neither for the value put there, nor
// for one in a dict that is, given as it is made or by a name.
func TestGQL_AValueGivenToAStatementNotModelled(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"m.py": `class Token:
    pass


class Config:
    pass


def itself() -> Token:
    return Token()


def in_a_dict() -> Token:
    return Token()


def in_a_named_dict() -> Token:
    return Token()


def use(c: Config):
    c.token = itself()
    c.tokens = {"rm": in_a_dict()}
    named = {}
    named["rm"] = in_a_named_dict()
    c.others = named
`})
	require.Empty(t, h.Failed)
	for _, made := range []string{"itself", "in_a_dict", "in_a_named_dict"} {
		var v struct {
			Ops struct {
				Rows []struct{ Reach struct{ Complete bool } }
			}
		}
		askGQL(context.Background(), t, h.Reader, newSession(t), `{ ops(callee: ["`+made+`"], match: EndsWith, op: [Call]) { rows { reach { complete } } } }`, &v)
		require.Len(t, v.Ops.Rows, 1, made)
		require.False(t, v.Ops.Rows[0].Reach.Complete, made)
	}
}
