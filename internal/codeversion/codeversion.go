// Package codeversion is the version of the code a unit's work runs: the digest of the non-test Go sources of its
// packages, comments folded. A stage's version covers its own package and every package of this module
// its work imports (OfPackages), but the stored format (model, store), the runtime (run, capacity, boundary, config)
// and the catalogue, whose rules a unit's key holds by the lookups it made: a change to model, store or run moves no
// stage's version, a change to lang/golang moves Go's, and a change to the kit moves every language that translates
// through it. Each package of that code embeds its own sources (//go:embed *.go); nothing is generated or recorded
// in the tree.
package codeversion

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
)

// Embedded holds the version of each embedded source asked for (embed.FS → func() ([32]byte, error)). What a program
// embeds is fixed when it is compiled and an embed.FS cannot be written, so its version is worked out once per process:
// a run asks for the versions of the same packages at every stamp and key it makes. Only Of writes it; a test compares
// each version held with the one its files give.
var Embedded sync.Map

// Of is the code version of the package whose sources src embeds: its non-test .go files by name, each with its
// comments folded (stripComments), so a comment edit moves nothing. A source that is no embed.FS may change and is
// read at every call.
func Of(src fs.FS) ([32]byte, error) {
	e, ok := src.(embed.FS)
	if !ok {
		return digest(src)
	}
	v, ok := Embedded.Load(e)
	if !ok {
		v, _ = Embedded.LoadOrStore(e, sync.OnceValues(func() ([32]byte, error) { return digest(e) }))
	}
	return v.(func() ([32]byte, error))()
}

// digest is Of, worked out from the files.
func digest(src fs.FS) ([32]byte, error) {
	names, err := fs.Glob(src, "*.go")
	if err != nil {
		return [32]byte{}, fmt.Errorf("codeversion: listing sources: %w", err)
	}
	names = slices.DeleteFunc(names, func(n string) bool { return strings.HasSuffix(n, "_test.go") })
	if len(names) == 0 {
		return [32]byte{}, fmt.Errorf("codeversion: no sources embedded")
	}
	slices.Sort(names)
	h := sha256.New()
	for _, n := range names {
		b, err := fs.ReadFile(src, n)
		if err != nil {
			return [32]byte{}, fmt.Errorf("codeversion: reading %s: %w", n, err)
		}
		h.Write([]byte(n + "\n" + stripComments(string(b)) + "\n"))
	}
	var v [32]byte
	copy(v[:], h.Sum(nil))
	return v, nil
}

// Salted is v with salt mixed in (v itself for no salt): tests stand for a change of a stage's code with a salt.
func Salted(v [32]byte, salt string) [32]byte {
	if salt == "" {
		return v
	}
	return sha256.Sum256(append(v[:], []byte("salt "+salt)...))
}

// Must is Of for a package's own version computed at init: a package that embeds no sources is a build defect.
func Must(v [32]byte, err error) [32]byte {
	if err != nil {
		panic(err.Error())
	}
	return v
}

// Package is one package of the code a unit's work runs: its path in this module and its own sources (its embedded
// *.go).
type Package struct {
	Path   string
	Source fs.FS
}

// OfPackages is the code version of the code a unit's work runs: every package of it by path, each by its own
// version (Of). A stage lists its own package and every package of this module its work imports, directly or not,
// but the stored format, the runtime and the catalogue (conformance TestCodePackagesCoverTheImports): a change to the
// kit a language translates through redoes that language's units, as a change to the language does.
func OfPackages(pkgs ...Package) ([32]byte, error) {
	sorted := slices.Clone(pkgs)
	slices.SortFunc(sorted, func(a, b Package) int { return strings.Compare(a.Path, b.Path) })
	h := sha256.New()
	for i, p := range sorted {
		if i > 0 && sorted[i-1].Path == p.Path {
			return [32]byte{}, fmt.Errorf("codeversion: package %s listed twice", p.Path)
		}
		v, err := Of(p.Source)
		if err != nil {
			return [32]byte{}, fmt.Errorf("codeversion: %s: %w", p.Path, err)
		}
		h.Write([]byte(p.Path + "\n"))
		h.Write(v[:])
	}
	var v [32]byte
	copy(v[:], h.Sum(nil))
	return v, nil
}
