package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestPossibleWriters: a write of a field's name on an object of which it is not known what it is stands beside the field's writers, not among
// them. One on a row of another table, one on an object that is known to be no row and a question by the name are none.
func TestPossibleWriters(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"db/structure.sql": "CREATE TABLE identities (id bigint PRIMARY KEY, uid text, seen int);\nCREATE TABLE keys (id bigint PRIMARY KEY, uid text);\n",
		"m.rb": `class Identity < ActiveRecord::Base
end
class Key < ActiveRecord::Base
end
def one(identity, to)
  identity.update(uid: to)
end
def two(identity, to)
  identity.uid = to
end
def known(id, to) = Identity.find(id).update!(uid: to)
def other(id, to)
  rename(Key.find(id), to)
end
def rename(key, to)
  key.uid = to
end
def asked(list, to) = list.where(uid: to)
`})
	require.Empty(t, h.Failed)
	var got struct {
		StoreFields struct {
			Rows []struct {
				Writers             struct{ Rows []struct{ Place string } }
				PossibleWriters     []struct{ Place string }
				PossibleWriterCount int
				Namesakes           int
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ storeFields(named: ["identities.uid", "identities.seen"]) { rows { qualifiedName writers { rows { place } } possibleWriters { place } possibleWriterCount namesakes } } }`, &got)
	require.Len(t, got.StoreFields.Rows, 2)
	seen, uid := got.StoreFields.Rows[0], got.StoreFields.Rows[1]
	if seen.PossibleWriterCount > 0 {
		seen, uid = uid, seen
	}
	require.Empty(t, seen.PossibleWriters)
	require.Equal(t, 1, seen.Namesakes)
	require.Equal(t, []struct{ Place string }{{"m.rb:11"}}, uid.Writers.Rows)
	require.Equal(t, []struct{ Place string }{{"m.rb:6"}, {"m.rb:9"}}, uid.PossibleWriters)
	require.Equal(t, 2, uid.PossibleWriterCount)
	require.Equal(t, 2, uid.Namesakes)
}
