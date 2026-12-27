package solidity

import (
	tssol "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-solidity/bindings/go"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// grammarSpec is the vendored tree-sitter-solidity grammar (third_party/README.md: the precedence fix).
var grammarSpec = treesitter.Spec{Name: "solidity", Version: "tree-sitter-solidity v1.2.13-local", Binding: tssol.Language,
	Sources: []string{tssol.ParserFingerprint()}}

// loadGrammar binds the Solidity grammar to the runtime.
func loadGrammar() (*treesitter.Grammar, error) { return treesitter.NewGrammar(grammarSpec) }
