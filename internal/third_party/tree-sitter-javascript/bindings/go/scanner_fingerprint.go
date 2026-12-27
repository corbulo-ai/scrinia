package tree_sitter_javascript

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
)

// scannerSource is the exact scanner source included by binding.go.
//
//go:embed scanner_source.inc
var scannerSource []byte

// ScannerFingerprint identifies the external scanner compiled into the Go binding.
func ScannerFingerprint() string {
	digest := sha256.Sum256(scannerSource)
	return hex.EncodeToString(digest[:])
}
