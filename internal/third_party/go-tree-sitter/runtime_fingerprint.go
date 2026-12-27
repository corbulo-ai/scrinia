package tree_sitter

// Local patch (PATCHES.md, "Runtime fingerprint").

// RuntimeFingerprint identifies the runtime's source as vendored here, local patches included: the SHA-256, in hex,
// over every non-test .go file except this one and every .c and .h file of the module, in sorted slash-path order,
// each written as its path and then its content, both prefixed by their length as a little-endian uint64. A
// grammar's fingerprint includes it, so a runtime change changes every tree-sitter language's version.
// internal/translate/treesitter's TestRuntimeFingerprint recomputes it from the files and reports the value
// to write here when they change.
func RuntimeFingerprint() string {
	return "f5735487d50097cbac183008462a2fd587b22921538de218e76bab950a4b412b"
}
