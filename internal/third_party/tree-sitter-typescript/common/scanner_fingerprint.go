// Package common exposes the exact shared external scanner source compiled by
// the TypeScript and TSX Go bindings.
package common

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
)

// scannerSource is the same header included by typescript/src/scanner.c and
// tsx/src/scanner.c.
//
//go:embed scanner.h
var scannerSource embed.FS

// ScannerFingerprint returns the SHA-256 fingerprint of the scanner source
// compiled into both language bindings.
func ScannerFingerprint() string {
	contents, err := scannerSource.ReadFile("scanner.h")
	if err != nil {
		panic("reading embedded tree-sitter TypeScript scanner: " + err.Error())
	}
	digest := sha256.Sum256(contents)
	return hex.EncodeToString(digest[:])
}
