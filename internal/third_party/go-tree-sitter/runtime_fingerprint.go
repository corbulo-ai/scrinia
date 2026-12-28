package tree_sitter

// Local patch (PATCHES.md, "Runtime fingerprint").

// RuntimeFingerprint identifies the runtime's source as vendored here, local patches included: the SHA-256, in hex,
// over every non-test .go file except this one and every .c and .h file of the module, in sorted slash-path order,
// each written as its path and then its content, both prefixed by their length as a little-endian uint64. A
// grammar's fingerprint includes it, so a runtime change changes every tree-sitter language's version.
// internal/translate/treesitter's TestRuntimeFingerprint recomputes it from the files and reports the value
// to write here when they change.
func RuntimeFingerprint() string {
	return "18314aa92ee5952bc211db87bb5d91aa53b90ad1b427cba8b5d8f61e0efa8594"
}
