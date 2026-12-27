package solidity

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// TestBasesResultTypes: the arguments of an `is` list are returned for the most derived base first (solc's order: TestBaseArgumentOrder), and
// each result's type is that of the parameter it is for: Label's string before Count's number, though Count is written first.
func TestBasesResultTypes(t *testing.T) {
	t.Parallel()
	tr := langtest.Translate(t, sharedLanguage(t), map[string]string{"src/V.sol": `pragma solidity ^0.8.20;
abstract contract Count { uint256 internal count; constructor(uint256 a) { count = a; } }
abstract contract Label { string internal label; constructor(string memory b) { label = b; } }
contract Listing is Count(5), Label("five") { }
`}, viewRecord)
	require.Empty(t, tr.Errs)
	var buf bytes.Buffer
	require.NoError(t, translate.PrintFile(&buf, tr.Files["src/V.sol"]))
	var types []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "<bases>") {
			types = append(types, regexp.MustCompile(`\b(string|uint256)\b`).FindAllString(line, -1)...)
		}
	}
	require.Equal(t, []string{"string", "uint256"}, types, buf.String())
}
