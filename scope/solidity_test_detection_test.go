package scope

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsTestName_Solidity(t *testing.T) {
	assert.True(t, IsTestName("vault.t.sol", "Vault.t.sol"), "Foundry test suffix")
	assert.False(t, IsTestName("vault.sol", "Vault.sol"), "plain contract")
	assert.False(t, IsTestName("default.sol", "default.sol"), "no bare-suffix false positive")
}
