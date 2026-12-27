package lang

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAccount(t *testing.T) {
	t.Parallel()
	b, ok := Account("4vJ9JU1bJJE96FWSJKvHsmmFADCg4gpZQff4P3bkLKi")
	require.True(t, ok)
	require.Equal(t, bytes.Repeat([]byte{1}, 32), b)
	b, ok = Account(strings.Repeat("1", 32)) // the system program
	require.True(t, ok)
	require.Equal(t, make([]byte, 32), b)
	b, ok = Account("ComputeBudget111111111111111111111111111111")
	require.True(t, ok)
	require.Equal(t, []byte{3, 6, 70, 111, 229, 33, 23, 50}, b[:8])
	for _, none := range []string{"", "0", "4vJ9JU1bJJE96FWSJKvHsmmFADCg4gpZQff4P3bkLK", "EWn7dE93GeQJu72WEkEmC5MZpm5FhiJzkcJEf1xpRdWP1", strings.Repeat("z", 1000), "0x1111111111111111111111111111111111111111"} {
		_, ok = Account(none)
		require.False(t, ok, none)
	}
}
