package tree_sitter_typescript

import "github.com/corbulo-ai/scrinia/internal/third_party/tree-sitter-typescript/common"

// ScannerFingerprint identifies the shared scanner source compiled into the
// TypeScript and TSX language bindings.
func ScannerFingerprint() string {
	return common.ScannerFingerprint()
}
