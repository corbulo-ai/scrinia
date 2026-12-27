package fixture

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/scope"
)

// Archive is a fixture archive's files (path → content) and its comment (the archive's text before its first
// file: where a fixture states the answer it expects).
type Archive struct {
	Comment string
	Files   map[string]string
}

// ReadArchive reads the txtar archive at path. A Go archive with no go.mod gets module example.com/m. An archive
// naming one file twice is an error.
func ReadArchive(path string) (Archive, error) {
	ar, err := txtar.ParseFile(path)
	if err != nil {
		return Archive{}, fmt.Errorf("reading %s: %w", path, err)
	}
	a := Archive{Comment: string(ar.Comment), Files: map[string]string{}}
	hasGo := false
	for _, f := range ar.Files {
		if _, dup := a.Files[f.Name]; dup {
			return Archive{}, fmt.Errorf("%s names file %s twice", path, f.Name)
		}
		a.Files[f.Name] = string(f.Data)
		hasGo = hasGo || filepath.Ext(f.Name) == ".go"
	}
	if _, ok := a.Files["go.mod"]; hasGo && !ok {
		a.Files["go.mod"] = "module example.com/m\n\ngo 1.25\n"
	}
	return a, nil
}

// ParseBlocked is the index gap a fixture's comment states it waits on ("blocked: <gap> <why>"; "" for none): its
// answer is the source's, and the index does not give it yet.
func ParseBlocked(comment string) string {
	for _, l := range strings.Split(comment, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "blocked:"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// ParityScope is the scope a parity program is read under when detection states no tree: its one component's
// settled defaults (scope.OfRepository), so a fixture's third_party/ tree is third-party code there as in production.
func ParityScope(l string) scope.Scope {
	c := scope.Analyzed{Path: ".", Language: l, KindsStated: true, Defaults: scope.SettledDefaults()}
	return scope.Scope{Repositories: []scope.Repository{scope.OfRepository("", []scope.Analyzed{c}, nil)}}
}
