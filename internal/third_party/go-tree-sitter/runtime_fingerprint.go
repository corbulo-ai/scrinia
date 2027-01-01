package tree_sitter

// Local patch (PATCHES.md, "Runtime fingerprint").

// RuntimeFingerprint identifies the runtime's source as vendored here, local patches included: the SHA-256, in hex,
// over every non-test .go file except this one and every .c and .h file of the module, in sorted slash-path order,
// each written as its path and then its content, both prefixed by their length as a little-endian uint64. A
// grammar's fingerprint includes it, so a runtime change changes every tree-sitter language's version.
// internal/translate/treesitter's TestRuntimeFingerprint recomputes it from the files and reports the value
// to write here when they change.
func RuntimeFingerprint() string {
	return "c44cab2cf7ebfc1e2a15ca0d7a112954293fa251ceec887d52609ff5e35ccfde"
}
