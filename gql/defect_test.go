package gql

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// An aggregate row's key attribute is its value where stored; a row without one is a stored defect for that field,
// never "".
func TestKeyAttr(t *testing.T) {
	t.Parallel()
	o := newObj("TagKey")
	keyAttr(o, "key", &query.Node{Name: "k1", Attrs: []query.Attr{{Name: "tagText", Value: "json"}}}, "tagText")
	require.Equal(t, "json", o.vals["key"])

	o = newObj("TagKey")
	keyAttr(o, "key", &query.Node{Name: "k2"}, "tagText")
	require.NotContains(t, o.vals, "key")
	_, err := o.lazy["key"](context.Background(), call{})
	var d *storedDefect
	require.ErrorAs(t, err, &d)
	require.ErrorContains(t, err, "TagKey row k2: no tagText")
}

// The overview states the pinned generation's commit and number only when the answer was read from the manifest the
// pin names; otherwise they would be another generation's, and the field fails as a stored defect.
func TestSamePin(t *testing.T) {
	t.Parallel()
	require.NoError(t, samePin("m1", "m1"))
	err := samePin("m1", "m2")
	var d *storedDefect
	require.ErrorAs(t, err, &d)
	require.ErrorContains(t, err, "m1")
	require.ErrorContains(t, err, "m2")
}
