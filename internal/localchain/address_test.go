package localchain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAddress(t *testing.T) {
	const key = "AbCdEf0123456789AbCdEf0123456789"
	for text, want := range map[string]string{
		"https://eth.example.org/v2/" + key:         "https://eth.example.org",
		"https://me:pa55@node.example.org:8545/x?y": "https://node.example.org:8545",
		"https://$USER:$PASS@node.example.org/x":    "https://node.example.org",
		"https://node.example.org?key=" + key:       "https://node.example.org",
		"HTTP://127.0.0.1:8545":                     "http://127.0.0.1:8545",
		"localhost:8545":                            "http://localhost:8545",
		"http://127.0.0.1:${PORT}":                  "http://127.0.0.1:$PORT",
		"$RPC_URL":                                  "$RPC_URL",
		"${RPC_URL}":                                "$RPC_URL",
		"$(RPC_URL)":                                "$RPC_URL",
		"${{ secrets.RPC_URL }}":                    "$secrets.RPC_URL",
		"wss://eth.example.org/ws/v3/" + key:        "wss://eth.example.org",
		"https://eth.example.org/v2/$KEY":           "https://eth.example.org",
		"mainnet":                                   "",
		"/tmp/anvil.ipc":                            "",
		"":                                          "",
		"https://":                                  "",
	} {
		got, ok := Address(text)
		require.Equal(t, want, got, text)
		require.Equal(t, want != "", ok, text)
	}
}

func TestReachOf(t *testing.T) {
	for address, want := range map[string]Reach{
		"http://127.0.0.1:8545": Machine, "http://localhost": Machine, "http://0.0.0.0:1": Machine, "http://[::1]:8545": Machine, "http://127.0.0.1:$PORT": Machine,
		"https://eth.example.org": Outside, "http://8.8.8.8:8545": Outside, "https://$CHAIN.example.org": Unsaid,
		"$RPC_URL": Unsaid, "http://anvil:8545": Unsaid, "http://10.0.0.7:8545": Unsaid, "http://node.internal:8545": Unsaid, "http://host.docker.internal:8545": Unsaid,
	} {
		require.Equal(t, want, ReachOf(address), address)
	}
}

func TestSame(t *testing.T) {
	for _, tt := range []struct {
		a, b        string
		same, known bool
	}{
		{"http://localhost:8545", "http://127.0.0.1:8545", true, true},
		{"ws://127.0.0.1:8545", "http://0.0.0.0:8545", true, true},
		{"http://localhost:9545", "http://127.0.0.1:8545", false, true},
		{"https://eth.example.org:8545", "http://127.0.0.1:8545", false, true},
		{"http://127.0.0.1:$PORT", "http://127.0.0.1:$PORT", true, true},
		{"http://127.0.0.1:$PORT", "http://127.0.0.1:8545", false, false},
		{"http://127.0.0.1:$X", "http://127.0.0.1:$X", false, false}, // two values that are not known
		{"$RPC_URL", "http://127.0.0.1:8545", false, false},
		{"http://anvil:8545", "http://127.0.0.1:8545", false, true},
	} {
		same, known := Same(tt.a, tt.b)
		require.Equal(t, [2]bool{tt.same, tt.known}, [2]bool{same, known}, tt.a+" "+tt.b)
	}
}

func TestBlock(t *testing.T) {
	for text, want := range map[string][2]string{
		"https://eth.example.org/v2/k@1400000": {"https://eth.example.org/v2/k", "1400000"},
		"https://me@eth.example.org":           {"https://me@eth.example.org", ""},
		"https://eth.example.org":              {"https://eth.example.org", ""},
		"$RPC_URL@15":                          {"$RPC_URL", "15"},
	} {
		address, block := Block(text)
		require.Equal(t, want, [2]string{address, block}, text)
	}
}
