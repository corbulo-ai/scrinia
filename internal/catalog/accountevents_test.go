package catalog_test

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/sha3"

	"github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestEventTopics: an event's topic is the Keccak-256 of its signature (Solidity documentation, "Events").
func TestEventTopics(t *testing.T) {
	t.Parallel()
	for _, e := range catalog.AccountEvents() {
		h := sha3.NewLegacyKeccak256()
		h.Write([]byte(e.Signature))
		require.Equal(t, "0x"+hex.EncodeToString(h.Sum(nil)), e.Topic, e.Signature)
	}
}
