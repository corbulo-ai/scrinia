package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestForget(t *testing.T) {
	t.Parallel()
	require.Empty(t, forget(""), "the value itself stays itself")
	require.Equal(t, pathUnknown, forget(pathEnter("Progress", "")))
	require.Equal(t, pathUnknown, forget(pathUnknown))
}

func TestPathHead(t *testing.T) {
	t.Parallel()
	nested := pathEnter("In", pathEnter("F", ""))
	tests := []struct {
		name       string
		path       string
		head, rest string
		ok, valid  bool
	}{
		{name: "empty", path: ""},
		{name: "one member", path: pathEnter("Progress", ""), head: "Progress", ok: true, valid: true},
		{name: "two members", path: nested, head: "In", rest: pathEnter("F", ""), ok: true, valid: true},
		{name: "length past the end", path: "\x05ab"},
		{name: "a place not known", path: pathUnknown, ok: true, valid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			head, rest, ok := pathHead(tt.path)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.head, head)
			require.Equal(t, tt.rest, rest)
			require.Equal(t, tt.valid, pathValid(tt.path))
		})
	}
}

// TestMemberFactHandle: a member fact names its path alone in a handle, and the text names the same fact again; the
// value itself carries no member fact.
func TestMemberFactHandle(t *testing.T) {
	t.Parallel()
	gr := &Graph{}
	require.Equal(t, noRead, gr.memberFact(""))
	id := gr.memberFact(pathEnter("In", pathEnter("F", "")))
	c, ok := gr.cellAt(id)
	require.True(t, ok)
	require.Equal(t, cellMember, c.role)
	require.Equal(t, noRead, gr.readOf(id))
	back, err := gr.cellOfText(gr.cellText(c))
	require.NoError(t, err)
	require.Equal(t, id, back)
	for _, bad := range []string{
		cellPrefix + "-|0|0|00000000000000000000000000000000|0|4|-|-|0|-|0|-|0|0|-",
		cellPrefix + "-|1|0|00000000000000000000000000000000|0|4|-|-|0|-|0|-|0|0|02496e",
	} {
		_, err := gr.cellOfText(bad)
		require.Error(t, err, bad)
	}
}
