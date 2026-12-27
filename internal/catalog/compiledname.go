package catalog

import (
	"path"
	"strings"
)

// CompiledName is what the text of a WireNamedCode call says, as forge v1.11.0 reads it (crates/cheatcodes/src/fs.rs,
// get_artifact_source): <file>.sol:<contract>, <file>.sol, <contract>, each with a compiler version or a build profile after
// it, or the path of the compiled file (<output directory>/<file>.sol/<contract>.json).
type CompiledName struct {
	File, Contract string // "" where the text does not say it
	Compiled       bool   // the text is the path of a compiled file
	MayBeProfile   bool   // Contract stands alone after a file: a profile where the file declares no such contract
}

// ReadCompiledName reads text; ok is false for a compiled file outside the compiler's layout, which does not say its source.
func ReadCompiledName(text string) (c CompiledName, ok bool) {
	if strings.HasSuffix(text, ".json") {
		c.Compiled, c.File = true, path.Base(path.Dir(text))
		c.Contract, _, _ = strings.Cut(path.Base(text), ".") // Vault.json, or Vault.0.8.23.json beside another version's
		return c, strings.HasSuffix(c.File, ".sol")
	}
	parts := strings.Split(text, ":")
	if !strings.Contains(parts[0], ".") {
		c.Contract = parts[0]
		return c, c.Contract != ""
	}
	c.File = parts[0]
	if len(parts) > 1 && !strings.Contains(parts[1], ".") { // with a dot it is a version
		c.Contract, c.MayBeProfile = parts[1], len(parts) == 2
	}
	return c, true
}

// Fits reports whether the source file at path p is the one the text names: its last parts are.
func (c CompiledName) Fits(p string) bool {
	return c.File == "" || p == c.File || strings.HasSuffix(p, "/"+c.File)
}
