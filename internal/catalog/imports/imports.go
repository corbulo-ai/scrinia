// Package imports says which packages of a repository the code of another can import, where the language itself decides that by how a
// package is named and where it stands.
package imports

import (
	"slices"
	"strings"
)

// standard are the first elements of the import paths of Go's standard library, and C, the package that cgo makes. A path with another one is
// of some module. plugin is not among them: what a program loads by it is of other modules.
var standard = map[string]bool{"C": true, "archive": true, "bufio": true, "bytes": true, "cmp": true, "compress": true, "container": true, "context": true,
	"crypto": true, "database": true, "debug": true, "embed": true, "encoding": true, "errors": true, "expvar": true, "flag": true, "fmt": true,
	"go": true, "hash": true, "html": true, "image": true, "index": true, "io": true, "iter": true, "log": true, "maps": true, "math": true,
	"mime": true, "net": true, "os": true, "path": true, "reflect": true, "regexp": true, "runtime": true, "simd": true, "slices": true, "sort": true,
	"strconv": true, "strings": true, "structs": true, "sync": true, "syscall": true, "testing": true, "text": true, "time": true, "unicode": true,
	"unique": true, "unsafe": true, "uuid": true, "weak": true}

// Standard reports whether the package of that import path comes with the language, so that it knows no module.
func Standard(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return standard[first]
}

// Program reports whether a file whose package clause declares name is of a program, which nobody imports.
func Program(name string) bool { return name == "main" }

// ProgramTest reports whether name is the package that the tests of a program may be in beside it.
func ProgramTest(name string) bool { return name == "main_test" }

// Hidden reports whether the package of that import path can be imported only from beside it: Go's rule for a folder named internal.
func Hidden(path string) bool { return slices.Contains(strings.Split(path, "/"), "internal") }
