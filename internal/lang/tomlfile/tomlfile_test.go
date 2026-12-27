package tomlfile

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

func TestParse(t *testing.T) {
	t.Parallel()
	in := "a = 1\r\n[programs.localnet]\nvault = \"x\"\n\"b-c\" = { address = 'y', on = true }\n[[t]]\nk = [\"p\", \"q\"]\n"
	root, err := Parse([]byte(in))
	require.NoError(t, err)
	var got []string
	var walk func(n *lang.DataNode, at string)
	walk = func(n *lang.DataNode, at string) {
		if n.Kind == lang.DataScalar {
			got = append(got, at+"="+n.Text+" | "+in[n.Site.Start:n.Site.End])
		}
		for _, m := range n.Members {
			walk(m, at+"/"+m.Key)
		}
	}
	walk(root, "")
	require.Equal(t, []string{
		"/a=1 | a = 1",
		"/programs/localnet/vault=x | vault = \"x\"",
		"/programs/localnet/b-c/address=y | \"b-c\" = { address = 'y', on = true }",
		"/programs/localnet/b-c/on=true | \"b-c\" = { address = 'y', on = true }",
	}, got[:4])
	require.Len(t, got, 6)

	_, err = Parse([]byte("a = 1\nsecret = k3y\n"))
	require.ErrorContains(t, err, "line 2")
	require.NotContains(t, err.Error(), "k3y")
}

func TestClaims(t *testing.T) {
	t.Parallel()
	f, err := New()
	require.NoError(t, err)
	for p, want := range map[string]bool{"Anchor.toml": true, "contracts/Anchor.toml": true, "Cargo.toml": false, "anchor.toml": false} {
		require.Equal(t, want, f.Claims(p), p)
	}
}
