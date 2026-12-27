package gql_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestJSON_compact: a JSON answer is written compact, its data in selection order: JSON is the programs' format, and
// indenting it cost a second copy of the answer, 1.33–1.38 times its bytes on a flat answer and more on a nested one.
// An invalid document's errors are compact too.
func TestJSON_compact(t *testing.T) {
	t.Parallel()
	pin := pinned(t, relationFiles(3))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
		`{ files { total relations { total rows { to from count } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var compact bytes.Buffer
	require.NoError(t, json.Compact(&compact, []byte(out)))
	require.Equal(t, compact.String(), out)
	require.Regexp(t, `^\{"data":\{"files":\{"total":\d+,"relations":\{"total":\d+,"rows":\[\{"to":`, out)

	out, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ nosuchfield }`, gql.JSON)
	require.ErrorIs(t, err, gql.ErrInvalid)
	compact.Reset()
	require.NoError(t, json.Compact(&compact, []byte(out)))
	require.Equal(t, compact.String(), out)
}
