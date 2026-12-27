package withheld

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSetting: what is stored of the value a file gives to a name, _ for what is withheld.
func TestSetting(t *testing.T) {
	t.Parallel()
	const published = "0xac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
	for _, c := range []struct{ name, text, want string }{
		{"DB_PASSWORD", "apple", "_"},
		{"DB_PASSWORD", "apple pear", "_"},
		{"DB_PASSWORD", "'apple'", "_"},
		{"token", "apple\npear\n", "_"},
		{"PRIVATE_KEY", published, "_"},
		// what says where it comes from stays, and what is written beside it does not
		{"DB_PASSWORD", "$(PW)", "$(PW)"},
		{"DB_PASSWORD", "$(A)-$(B)", "$(A)-$(B)"},
		{"DB_PASSWORD", "\"$(PW)\"", "\"$(PW)\""},
		{"DB_PASSWORD", "${A}:${B}", "${A}:${B}"},
		{"DB_PASSWORD", "apple$(PW)", "_$(PW)"},
		{"DB_PASSWORD", "$${PW}apple", "$${PW}_"},
		{"DB_PASSWORD", "pa$sword", "_"}, // no file says that it is a variable
		{"DB_PASSWORD", "${{ secrets.PW }}", "${{ secrets.PW }}"},
		{"DB_PASSWORD", "${{ secrets.PW || 'apple' }}", "${{ secrets.PW || '_' }}"},
		// the name an index of an expression takes is no value, in either quote; any other text of it is one, also in a function
		{"DB_PASSWORD", "${{ secrets['PW'] }}", "${{ secrets['PW'] }}"},
		{"DB_PASSWORD", "${{ secrets.A || secrets['PW'] }}", "${{ secrets.A || secrets['PW'] }}"},
		{"DB_PASSWORD", "${{ steps['a'].outputs[ \"b-c\" ] || needs.*['d'] }}", "${{ steps['a'].outputs[ \"b-c\" ] || needs.*['d'] }}"},
		{"DB_PASSWORD", "${{ inputs['a']['b'] || 'apple' }}", "${{ inputs['a']['b'] || '_' }}"},
		{"DB_PASSWORD", "${{ vars['a'] || \"apple\" }}", "${{ vars['a'] || \"_\" }}"},
		{"DB_PASSWORD", "${{ format('{0}', 'apple', env['a']) }}", "${{ format('_', '_', env['a']) }}"},
		{"DB_PASSWORD", "${{ secrets[format('{0}', 'apple')] }}", "${{ secrets[format('_', '_')] }}"},
		{"DB_PASSWORD", "${{ 'a['  || 'apple' }}", "${{ '_'  || '_' }}"},
		{"DB_PASSWORD", "${{ secrets['ghp_" + "0123456789abcdefghij'] }}", "${{ secrets['_'] }}"},
		{"DB_PASSWORD", "me:${{ secrets.PW }}", "_${{ secrets.PW }}"},
		{"secrets", "A=${{ secrets.A }}\nB=apple\n", "_${{ secrets.A }}_"},
		{"DB_PASSWORD", "$(shell vault read pw)", "$(shell vault read pw)"},
		{"DB_PASSWORD", "$(shell tool login -p apple)", "$(shell tool login -p _)"},
		{"DB_PASSWORD", "$(shell echo apple)", "_"},
		{"KEY_FILE", "./a.pem", "./a.pem"},
		{"USE_TOKEN", "true", "true"},
		{"MAX_TOKENS", "4096", "4096"},
		{"PASSWORD", "", ""},
		// a name that says nothing
		{"RPC", "https://host.example/v2/aB3dE5fG7hJ9kL1mN2pQ4rS6", "https://host.example/v2/_"},
		{"DB", "postgres://me:apple@db/x", "postgres://_@db/x"},
		{"FLAGS", "--private-key apple --slow", "--private-key _ --slow"},
		{"ARGS", "API_TOKEN=apple x", "API_TOKEN=_ x"},
		{"WORDS", "apple banana cherry orange lemon melon grape peach plum mango papaya fig", "_"},
		{"SEND", "tool login -p apple -H 'Authorization: Bearer pear' && run a", "tool login -p _ -H 'Authorization: Bearer _' && run a"},
		{"HASHES", published + " " + published, published + " " + published},
		{"config", "user: me\npassword: apple\n", "user: me\npassword: _"},
		{"cert", "-----BEGIN EC PRIVATE KEY-----\nabc\n", "_"},
		{"MODE", "fast and good", "fast and good"},
		{"GENESIS_HASH", published, published},
	} {
		got := someOptions.Setting(c.name, c.text)
		require.Equal(t, c.want, marks.Replace(got), "%s=%s", c.name, c.text)
		require.Equal(t, got, someOptions.Setting(c.name, got), "a value read again is the same: %s=%s", c.name, c.text)
	}
	require.Equal(t, Published, someOptions.Setting("PRIVATE_KEY", published))
}
