package gql

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// TestCommands_noTable: a reader that is not given the options of commands refuses to answer on commands, and shows no text of one.
func TestCommands_noTable(t *testing.T) {
	t.Parallel()
	e := &Engine{}
	_, err := e.commands(t.Context(), nil)
	require.ErrorIs(t, err, errNoCallRoles)
	_, err = e.programs(t.Context(), nil)
	require.ErrorIs(t, err, errNoCallRoles)
	_, err = e.managerSettings(t.Context(), nil)
	require.ErrorIs(t, err, errNoCallRoles, "which files it was not told of cannot be said")
	require.Equal(t, withheldWord, e.withoutKeys("tool -p a"))
	_, err = NewCallRoleTable(nil, nil)
	require.Error(t, err)
}

// TestProgramPublishes_marks: a stored command and a stored name of an environment hold a mark where a secret stood, and the answer the word for it.
func TestProgramPublishes_marks(t *testing.T) {
	t.Parallel()
	table, err := NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	e := &Engine{cfg: Config{CallRoles: table}}
	list := e.programPublishes(&query.Program{Publishes: []query.Publish{
		{What: "Transactions", At: "w.yml:7", Command: "forge script s.sol --private-key " + withheld.Unpublished, Environment: "at " + withheld.Mark},
		{What: "Image", At: "w.yml:9"},
	}})
	rows := list.vals["rows"].([]*obj)
	require.Equal(t, "forge script s.sol --private-key withheld", rows[0].vals["command"])
	require.Equal(t, "at withheld", rows[0].vals["environment"])
	require.Nil(t, rows[1].vals["command"], "one that runs nothing of the repository has none")
	require.Nil(t, rows[1].vals["environment"])
}

const unitKey = "0x1f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a79881f2e3d4c5b6a7988"

// commandEngine is a reader that knows forge's option for a key.
func commandEngine(t *testing.T) *Engine {
	t.Helper()
	table, err := NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}})
	require.NoError(t, err)
	return &Engine{cfg: Config{CallRoles: table}}
}

// TestPropertyRow_keys: of the properties of a program, a value the file gives a name to is withheld by that name, and no other is by its key: the right
// id-token is one, and secrets: inherit names none. A key in a condition is not shown.
func TestPropertyRow_keys(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ property, key, value, shown string }{
		{"Input", "with.password", "opensesame", withheldWord},
		{"Input", "with.token", "${{ github.token }}", "${{ github.token }}"},
		{"Input", "with.token", "${{ inputs.t || 'opensesame' }}", withheldWord},
		{"Input", "with.node-version", "20", "20"},
		{"Input", "with.url", "https://app:opensesame@h.example/x", "https://withheld@h.example/x"},
		{"Input", "secrets", "inherit", "inherit"},
		{"Varies", "matrix.token[0]", "opensesame", withheldWord},
		{"Varies", "matrix.os[0]", "linux", "linux"},
		{"Right", "permissions.id-token", "write", "write"},
		{"Condition", "if", "github.event_name == 'push'", "github.event_name == 'push'"},
	} {
		row := commandEngine(t).propertyRow(query.RunProperty{Property: c.property, Key: c.key, Value: c.value, Stated: true, Literal: true})
		require.Equal(t, c.shown, row.vals["value"], "%s %s", c.property, c.key)
		require.Equal(t, c.shown == c.value, row.vals["literal"], "%s %s", c.property, c.key)
	}
	row := commandEngine(t).propertyRow(query.RunProperty{Property: "Condition", Key: "if", Value: "inputs.word == '" + unitKey + "'", Stated: true})
	require.NotContains(t, row.vals["value"], unitKey[2:])
}

// TestSecretSetting: a text that states no secret is shown whatever its name says, and one is withheld by its name or by itself.
func TestSecretSetting(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "none", "None", "null", "NULL", "false", "no", "off", "0", "/run/secrets/token", "$OUTER", "${{ secrets.T }}"} {
		require.False(t, secretSetting("API_TOKEN", text), text)
	}
	for _, text := range []string{"opensesame", "none of it", "nonesuch", "${{ secrets.T || 'opensesame' }}", "a-${{ secrets.T }}", unitKey} {
		require.True(t, secretSetting("API_TOKEN", text), text)
	}
	require.True(t, secretSetting("SIGNER", unitKey), "by its form alone")
	require.True(t, secretSetting("data.db.password", "opensesame"), "by the last part of the key")
	require.False(t, secretSetting("password.length", "12"))
}
