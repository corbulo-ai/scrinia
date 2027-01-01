// Package pyemit holds the code index's Python emitter (src/pyemit.py) and the interpreter it runs in. The script
// only parses (ast, symtable): it never imports, compiles to bytecode or runs the file it reads.
package pyemit

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed src/pyemit.py
var script []byte

// Interpreter is the Python the emitter runs in, with its identity: the script and the interpreter's version.
type Interpreter struct {
	Path     string
	Identity [32]byte
}

// Versions are the Pythons the emitter and the construct table (lang/python's class list) are written for: their
// parsers' node classes are the table's rows (3.11 adds TryStar, 3.12 TypeAlias, 3.14 TemplateStr and Interpolation), and the emitter reads their scopes
// alike (3.12's inlined comprehensions and type parameter scopes, 3.14's annotation scopes, src/pyemit.py). A newer parser may hold classes no
// row names, and is refused.
var Versions = []string{"3.10", "3.11", "3.12", "3.13", "3.14"}

// New is interpreter path, its version read once: it must be one of Versions.
func New(ctx context.Context, path string) (Interpreter, error) {
	if path == "" {
		return Interpreter{}, fmt.Errorf("python interpreter: a path is required")
	}
	cmd := exec.CommandContext(ctx, path, "-I", "-S", "-B", "-c", "import sys; print(sys.version)")
	cmd.Dir = string(filepath.Separator) // not the checkout: a version manager's python3 is chosen by a file of the directory
	ver, err := cmd.Output()
	if err != nil {
		return Interpreter{}, fmt.Errorf("%s: reading its version: %w", path, err)
	}
	if !Supported(string(ver)) {
		return Interpreter{}, fmt.Errorf("%s is Python %s; the emitter and its construct table are Python %s to %s's", path,
			strings.TrimSpace(strings.SplitN(string(ver), " ", 2)[0]), Versions[0], Versions[len(Versions)-1])
	}
	return Interpreter{Path: path, Identity: sha256.Sum256(append(append([]byte(nil), script...), ver...))}, nil
}

// Supported reports whether a version as sys.version prints it ("3.12.16 (main, …)") is one of Versions.
func Supported(ver string) bool {
	for _, v := range Versions {
		if strings.HasPrefix(ver, v+".") {
			return true
		}
	}
	return false
}

// Script is the emitter's source, fed to the interpreter on stdin.
func Script() []byte { return script }
