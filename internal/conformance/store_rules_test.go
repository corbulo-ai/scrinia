package conformance

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// onlyIn names the files allowed to import a package: unsafe only for zero-copy views;
// syscall for mapping blobs, the store's writer leases (flock), the command's signals and the
// executor's classifying an operating-system error as transient (run/execute_unit.go), a unit profile's CPU time
// per phase (run/profile.go: getrusage), the command's free disk space (statfs) and, on macOS, free memory (sysctl), and a
// growth test's CPU time on its own thread (testexec/threadcpu_linux.go: getrusage RUSAGE_THREAD, which no wall clock gives); both
// for the held graph's spill file (memgraph/spill.go: a generation that does not fit the claim keeps its arrays in
// a memory-mapped scratch file); golang.org/x/sys/unix for the run lease (an
// open-file-description lock a watcher can test without taking it), a mapped blob's read-ahead (madvise,
// which syscall has on Linux only) and macOS's clock of a thread's CPU time. cgo adds an
// import of unsafe to a file that calls C (indexer/resident_darwin.go: the kernel's count of resident memory).
var onlyIn = map[string][]string{"unsafe": {"internal/store/view.go", "internal/memgraph/spill.go", "indexer/resident_darwin.go"},
	"syscall": {"internal/store/dir.go", "internal/store/drop.go", "internal/store/pins.go", "cmd/scrinia/main.go", "internal/local/machine.go", "internal/local/machine_darwin.go",
		"internal/memgraph/spill.go", "internal/run/execute_unit.go", "internal/run/profile.go",
		"internal/testexec/threadcpu_linux.go"},
	"golang.org/x/sys/unix": {"internal/run/lease.go", "internal/run/lease_linux.go", "internal/store/dir.go", "internal/testexec/threadcpu_darwin.go"}}

// narrowFile is the one store file allowed to narrow integers (each conversion checked there).
const narrowFile = "internal/store/narrow.go"

var sizes = types.SizesFor("gc", "amd64")

// checkStoreRules reports imports of unsafe or syscall outside their file, and narrowing integer conversions in
// the store outside narrow.go.
func checkStoreRules(files []typedFile) []string {
	var out []string
	for _, f := range files {
		if isTest(f.rel) {
			continue
		}
		for _, im := range f.file.Imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				continue
			}
			if want, ok := onlyIn[p]; ok && !slices.Contains(want, f.rel) {
				out = append(out, fmt.Sprintf("%s imports %s (only %v may)", f.rel, p, want))
			}
		}
		if !strings.HasPrefix(f.rel, "internal/store/") || f.rel == narrowFile {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			c, ok := n.(*ast.CallExpr)
			if !ok || len(c.Args) != 1 {
				return true
			}
			fun, ok := f.info.Types[c.Fun]
			arg, ok2 := f.info.Types[c.Args[0]]
			if !ok || !ok2 || !fun.IsType() || arg.Value != nil {
				return true
			}
			to, ok := fun.Type.Underlying().(*types.Basic)
			from, ok2 := arg.Type.Underlying().(*types.Basic)
			if ok && ok2 && to.Info()&types.IsInteger != 0 && from.Info()&types.IsInteger != 0 &&
				sizes.Sizeof(to) < sizes.Sizeof(from) {
				out = append(out, fmt.Sprintf("%s: %s narrows %v to %v (use a checked helper of %s)",
					position(f, c), types.ExprString(c), from, to, narrowFile))
			}
			return true
		})
	}
	return out
}

func TestStoreRules(t *testing.T) {
	files, _ := loadTyped(t)
	require.Empty(t, checkStoreRules(files))
}
