package conformance

import (
	"fmt"
	"go/ast"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// storedVersions are the versions of the stored layout and the model: what a generation was written by, never what
// decides whether a unit's work is redone ("Versions are the consumer's
// concern"). A unit's key holds its inputs and its own package's source (codeversion.Of), so a change to the model or
// the store alone redoes nothing.
var storedVersions = map[string]string{
	"github.com/corbulo-ai/scrinia/internal/model.ModelVersion":  "model.ModelVersion",
	"github.com/corbulo-ai/scrinia/internal/model.ShapeHash":     "model.ShapeHash",
	"github.com/corbulo-ai/scrinia/internal/store.FormatVersion": "store.FormatVersion",
	"github.com/corbulo-ai/scrinia/internal/store.LayoutHash":    "store.LayoutHash",
}

// versionsMayBeIn are the files that may name a stored version: the packages that define and stamp them, and the
// model generator. The language stub artifacts record the names their blobs are written in and are read by them
// (store.ParseNamed), never by a version.
var versionsMayBeIn = []string{"internal/model/", "internal/store/", "internal/internal/modelgen/"}

// checkNoStoredVersionInKeys reports every use of a stored version outside versionsMayBeIn, by file:line.
func checkNoStoredVersionInKeys(files []typedFile) []string {
	var out []string
	for _, f := range files {
		if isTest(f.rel) || mayNameVersions(f.rel) {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			obj := f.info.Uses[id]
			if obj == nil || obj.Pkg() == nil {
				return true
			}
			if name, ok := storedVersions[obj.Pkg().Path()+"."+obj.Name()]; ok {
				out = append(out, fmt.Sprintf("%s: %s (a unit key holds its inputs and its own source, never a stored version)", position(f, id), name))
			}
			return true
		})
	}
	return out
}

func mayNameVersions(rel string) bool {
	for _, p := range versionsMayBeIn {
		if strings.HasPrefix(rel, p) {
			return true
		}
	}
	return false
}

func TestNoStoredVersionInKeys(t *testing.T) {
	files, _ := loadTyped(t)
	require.Empty(t, checkNoStoredVersionInKeys(files))
}
