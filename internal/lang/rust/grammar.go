package rust

import (
	tsrust "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-rust/bindings/go"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// grammarSpec is the vendored tree-sitter-rust grammar (third_party/README.md: the lifetime-first trait-object fix).
var grammarSpec = treesitter.Spec{Name: "rust", Version: "tree-sitter-rust v0.24.2-local", Binding: tsrust.Language,
	Sources: []string{tsrust.ParserFingerprint(), tsrust.ScannerFingerprint()}}

// loadGrammar binds the Rust grammar to the runtime.
func loadGrammar() (*treesitter.Grammar, error) { return treesitter.NewGrammar(grammarSpec) }
