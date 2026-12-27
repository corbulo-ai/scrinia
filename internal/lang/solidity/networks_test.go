package solidity

import (
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/require"
)

// What foundry.toml states of the chains it names (foundry 1.1.0 crates/config/src/endpoints.rs): an address, or a table with one; no key of a provider is stored.
func TestFoundryNetworks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, file string
		want       map[string]string
	}{
		{"addresses, a variable and a table", `[profile.default]
eth_rpc_url = "main"
[rpc_endpoints]
main = "https://me:pw@eth.example.org/v2/AbCdEf"
own = "${OWN_URL}"
table = { endpoint = "http://127.0.0.1:9545/x", retries = 3 }
`, map[string]string{"": "", "eth_rpc_url": "main", "rpc_endpoints.main.url": "https://eth.example.org", "rpc_endpoints.own.url": "$OWN_URL", "rpc_endpoints.table.url": "http://127.0.0.1:9545"}},
		{"none", "[profile.default]\nsrc = \"src\"\n", map[string]string{"": ""}},
		{"of other kinds", "rpc_endpoints = 1\n[profile.default]\neth_rpc_url = 3\n", map[string]string{"": "", "eth_rpc_url": ""}},
	} {
		var f foundryFile
		require.NoError(t, toml.Unmarshal([]byte(tt.file), &f), tt.name)
		got := map[string]string{}
		for _, n := range foundryNetworks(&f) {
			got[n.name] = n.value
		}
		require.Equal(t, tt.want, got, tt.name)
	}
}
