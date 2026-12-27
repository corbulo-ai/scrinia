package withheld

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLogins: what of an address is not stored, between bars; the values are made up here.
func TestLogins(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"https://|abc|@host/x",
		"https://|me:abc|@host:8443/x",
		"postgres://|me:a/b#c|@host/x?sslmode=off",
		"ssh://|git:abc|@host/x",
		"git+https://|abc|@host/x@v1",
		"a https://|abc|@host/x b http://|abc|@host/y",
		"https://|abc${A}|@host/x",
		"https%3A//|abc|@host/x",
		// what stays: no login, or one a variable gives
		"https://host/a@1.0",
		"https://host/@scope/x",
		"ssh://git@host/x",
		"git@host:x/y",
		"https://${TOKEN}@host/x",
		"https://${USER}:${PASSWORD}@host/x",
		"https://me:${PASSWORD}@host/x",
		"https://host/x?access_token=abc", // by the parameter's name (lang/shellscript)
	} {
		plain := strings.ReplaceAll(text, "|", "")
		parts := strings.Split(text, "|")
		var want []Span
		at := 0
		for i, p := range parts {
			if i%2 == 1 {
				want = append(want, Span{at, at + len(p)})
			}
			at += len(p)
		}
		require.Equal(t, want, Logins(plain), text)
		require.Equal(t, len(want) > 0, Value("", plain) != No, text)
	}
	require.Equal(t, "a https://@host/x b", Without("a https://abc@host/x b"))
}

// TestInAddresses: what of an address is not shown, between bars; the values are made up here.
func TestInAddresses(t *testing.T) {
	t.Parallel()
	const hash, key = "7c852118294e51e653712a81e05800f419141751be58f605c371e15141b007a6", "aB3dE5fG7hJ9kL1mN2pQ4rS6"
	for _, text := range []string{
		"https://|abc|@host/v2/|" + key + "|",
		"https://host/v2/|" + key + "|/x https://host/|" + hash + "|",
		"https://host/x?a=1&access_token=|abc|&b=2#c",
		"https://host/x?key=|" + key + "|",
		"https://me:$P@host/x?token=$T", "https://$USER:$PASS@host/x", "https://host/v2/$KEY", // a variable gives them
		"https://|me:p/w|@host", "https://|me:pa55|@host:8545/x", "http://127.0.0.1:8545",
		"https://host/tx/0x" + hash, "https://host/a/block/" + hash + "?a=1",
		"https://host/tx/0x" + hash + "/|" + key + "|",
		"https://host/address/0x4200000000000000000000000000000000000006", "https://host/v2/mainnet", "https://host/x?ref=v1",
	} {
		plain := strings.ReplaceAll(text, "|", "")
		var want []Span
		at := 0
		for i, p := range strings.Split(text, "|") {
			if i%2 == 1 && p != "" {
				want = append(want, Span{at, at + len(p)})
			}
			at += len(p)
		}
		require.Equal(t, want, InAddresses(plain), text)
	}
}
