package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// An address of which a part is withheld is known where that part is not of its host.
func TestStoredAddress(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://eth.example.org/v2/\x00":         "https://eth.example.org/v2/",
		"https://eth.example.org?key=\x00&a=b":    "https://eth.example.org?key=",
		"https://\x00@eth.example.org/x":          "https://eth.example.org/x",
		"https://me:\x00@eth.example.org/v2/\x00": "https://eth.example.org/v2/",
		"https://\x00":                  "",
		"https://eth\x00.example.org/x": "",
		"\x00":                          "",
	} {
		require.Equal(t, want, stored(catalog.CommandWord{Withheld: true, Stored: in}), "%q", in)
	}
}
