package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// A file with a declaration that does not parse makes the list of functions incomplete and is named by a gap, in every
// language: what it declares is not known. Go's parser reads most such declarations as sound ones and passes over the
// functions behind them.
func TestFunctions_brokenDeclarationIsAGap(t *testing.T) {
	goFile := func(broken string) map[string]string {
		return map[string]string{"go.mod": "module m\n\ngo 1.25\n", "a.go": "package m\n\nfunc Good() {}\n",
			"b.go": "package m\n\nfunc Before() {}\n\n" + broken + "\n\nfunc After() {}\n"}
	}
	for name, test := range map[string]struct {
		files map[string]string
		file  string
	}{
		"go, no name":         {goFile("func ) {\n\tGood()\n}"), "b.go"},
		"go, parameters":      {goFile("func Broken( {\n\tGood()\n}"), "b.go"},
		"go, receiver":        {goFile("func (x T {\n}"), "b.go"},
		"go, type":            {goFile("type T struct { a int b int }"), "b.go"},
		"go, value":           {goFile("var x ="), "b.go"},
		"go, no closing":      {goFile("func Broken() {\n\tif true {\n}"), "b.go"},
		"go, no declaration":  {goFile("foo bar"), "b.go"},
		"typescript, no name": {map[string]string{"package.json": `{"name":"m"}`, "a.ts": "export function good() {}\n", "b.ts": "import { good } from './a';\nfunction ) {\n  good();\n}\n"}, "b.ts"},
		"python, no name":     {map[string]string{"a.py": "def good():\n    pass\n", "b.py": "from a import good\ndef ):\n    good()\n"}, "b.py"},
		"rust, no name": {map[string]string{"Cargo.toml": "[package]\nname = \"m\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
			"src/lib.rs": "pub mod b;\npub fn good() {}\n", "src/b.rs": "fn ) {\n    crate::good();\n}\n"}, "src/b.rs"},
		"solidity, no name": {map[string]string{"A.sol": "pragma solidity ^0.8.0;\ncontract A { function good() public {} }\n",
			"B.sol": "pragma solidity ^0.8.0;\ncontract B { function ) public {} }\n"}, "B.sol"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.Hold(t, test.files)
			var v struct {
				Functions struct {
					Complete bool
					Gaps     []struct{ Reason, Read string }
				}
			}
			askGQL(context.Background(), t, h.Reader, newSession(t), `{ functions { complete gaps { reason read } } }`, &v)
			require.False(t, v.Functions.Complete)
			require.NotEmpty(t, v.Functions.Gaps)
			for _, g := range v.Functions.Gaps {
				require.Equal(t, "ParseRecovery", g.Reason)
				require.Contains(t, g.Read, test.file)
			}
		})
	}
}
