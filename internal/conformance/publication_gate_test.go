package conformance

import (
	"bufio"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Publication never asks the one traversal a question per object: the publication runs (below, reach,
// wiring, similarity, network, sync, the closer run and persisted data) are set-based passes over stored rows, and a
// question asked of each start is the question's tabulation computed once for all of them. TestPublicationGate finds,
// in the files of those runs, the calls that enter the traversal: Graph.Run, RunCode, runRec, runOn,
// newRun, a run's sub, the share a run tabulates into, and wholeTab.
//
// Today's callers are the ratchet (publicationGateFile), one "file:func" per enclosing function: the test fails on a
// caller it does not list and on a listed caller that no longer calls the traversal, so the list only shrinks. Each
// publication relation that replaces a run's questions removes that run's entries.

// publicationGateFile lists today's publication callers of the traversal, one "file:func" per line.
const publicationGateFile = "testdata/publication_gate.allow"

// publicationDir holds the publication runs' files.
const publicationDir = "internal/memgraph"

// publicationFiles are the glob patterns of the publication runs' files in publicationDir.
var publicationFiles = []string{"below*.go", "reach*.go", "wiring*.go", "similarity*.go", "network*.go", "sync*.go",
	"closer_run.go", "persist*.go"}

// traversalCalls are the names whose call enters the traversal.
var traversalCalls = map[string]bool{"Run": true, "RunCode": true, "runRec": true, "runOn": true,
	"newRun": true, "share": true, "wholeTab": true, "sub": true}

func TestPublicationGate(t *testing.T) {
	root := backendRoot(t)
	got := publicationCallers(t, filepath.Join(root, publicationDir), publicationDir)
	allowed := readPublicationGate(t, filepath.Join(root, "internal/conformance", publicationGateFile))

	var added, gone []string
	for site, call := range got {
		if !allowed[site] {
			added = append(added, site+" ("+call+")")
		}
	}
	for site := range allowed {
		if _, ok := got[site]; !ok {
			gone = append(gone, site)
		}
	}
	sort.Strings(added)
	sort.Strings(gone)
	require.Empty(t, added, "publication code calls the traversal per object; compute a relation once for every start "+
		"instead:\n%s", strings.Join(added, "\n"))
	require.Empty(t, gone, "%s lists callers that no longer call the traversal; delete their lines:\n%s",
		publicationGateFile, strings.Join(gone, "\n"))
}

// TestPublicationGateFlags: the gate finds a publication run's call of Graph.Run, and leaves the run's other calls
// and its test files alone.
func TestPublicationGateFlags(t *testing.T) {
	dir := filepath.Join(backendRoot(t), "internal/conformance/testdata/publication_gate/memgraph")
	got := publicationCallers(t, dir, "memgraph")
	var sites []string
	for site := range got {
		sites = append(sites, site)
	}
	sort.Strings(sites)
	require.Equal(t, []string{"memgraph/below_fixture.go:(*fixtureRun).values"}, sites)
}

// publicationCallers returns, for the publication runs' files in dir (named rel in the results), each enclosing
// function that calls the traversal, keyed "file:func", with its first such call ("line: callee").
func publicationCallers(t *testing.T, dir, rel string) map[string]string {
	t.Helper()
	var paths []string
	for _, pat := range publicationFiles {
		m, err := filepath.Glob(filepath.Join(dir, pat))
		require.NoError(t, err)
		paths = append(paths, m...)
	}
	sort.Strings(paths)
	require.NotEmpty(t, paths, "no publication run files in %s", dir)
	got := map[string]string{}
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		name := rel + "/" + filepath.Base(path)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			site := name + ":" + funcKey(fd)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				var callee string
				switch f := call.Fun.(type) {
				case *ast.SelectorExpr:
					callee = f.Sel.Name
				case *ast.Ident:
					callee = f.Name
				}
				if traversalCalls[callee] {
					if _, seen := got[site]; !seen {
						got[site] = sprintf("line %d: %s", fset.Position(call.Pos()).Line, callee)
					}
				}
				return true
			})
		}
	}
	return got
}

// funcKey names a function declaration: "name", or "(*T).name" / "T.name" for a method.
func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	recv := fd.Recv.List[0].Type
	star := ""
	if s, ok := recv.(*ast.StarExpr); ok {
		star, recv = "*", s.X
	}
	switch r := recv.(type) {
	case *ast.IndexExpr:
		recv = r.X
	case *ast.IndexListExpr:
		recv = r.X
	}
	id, _ := recv.(*ast.Ident)
	if id == nil {
		return fd.Name.Name
	}
	if star != "" {
		return "(" + star + id.Name + ")." + fd.Name.Name
	}
	return id.Name + "." + fd.Name.Name
}

// readPublicationGate reads the ratchet: one "file:func" per line; blank lines and "#" comments are skipped.
func readPublicationGate(t *testing.T, path string) map[string]bool {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	allowed := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		require.False(t, allowed[line], "%s lists %s twice", path, line)
		allowed[line] = true
	}
	require.NoError(t, sc.Err())
	return allowed
}
