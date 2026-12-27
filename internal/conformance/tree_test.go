package conformance

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const module = "github.com/corbulo-ai/scrinia/"

// backendRoot returns the directory holding go.mod (the module's root).
func backendRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found above the test directory")
		dir = parent
	}
}

// goFile is one Go source file of the tree under check, with its imports.
type goFile struct {
	rel     string // path relative to the module's root, slash-separated
	dir     string // its directory, relative to the module's root
	test    bool   // a _test.go file
	imports []string
}

// indexRoots are the trees the rules apply to.
var indexRoots = []string{"internal", "cmd", "indexer", "held", "gql", "libfetch", "scope", "fanout"}

// repofileDir is the tests' repository-file helper: it was backend-go's internal/platform/repofile, outside the
// index, until the module boundary kept the index from importing it, and no rule of the index applies to it.
const repofileDir = "internal/repofile"

// thirdPartyDir holds the foreign code kept in this module (the tree-sitter runtime and its grammars): it is not index
// code, and no rule of the index applies to it. Its own version is the grammar's fingerprint (translate/treesitter).
const thirdPartyDir = "internal/third_party"

// thirdParty reports whether the package or file at rel, a path from the module's root, is foreign code.
func thirdParty(rel string) bool {
	return rel == thirdPartyDir || strings.HasPrefix(rel, thirdPartyDir+"/")
}

// readTree parses the imports of every .go file under the index roots (every file, whatever its build tags).
func readTree(t *testing.T) []goFile {
	t.Helper()
	root := backendRoot(t)
	var files []goFile
	fset := token.NewFileSet()
	for _, r := range indexRoots {
		base := filepath.Join(root, r)
		if _, err := os.Stat(base); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "testdata" || path == filepath.Join(root, thirdPartyDir) || path == filepath.Join(root, repofileDir)) {
				return filepath.SkipDir
			}
			if d.IsDir() || filepath.Ext(path) != ".go" {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			gf := goFile{rel: rel, dir: filepath.ToSlash(filepath.Dir(rel)), test: strings.HasSuffix(rel, "_test.go")}
			for _, im := range f.Imports {
				p, err := strconv.Unquote(im.Path.Value)
				if err != nil {
					return err
				}
				gf.imports = append(gf.imports, p)
			}
			files = append(files, gf)
			return nil
		})
		require.NoError(t, err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	require.NotEmpty(t, files)
	return files
}

func isTest(path string) bool { return strings.HasSuffix(path, "_test.go") }
