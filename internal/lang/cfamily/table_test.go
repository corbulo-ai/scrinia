package cfamily

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/translate"
)

// TestClassListMatchesClang: the embedded class list is the pinned clang's own (include/clang/AST/StmtNodes.inc of
// the llvm-config-14 on PATH), class for class and parent for parent, so every class clang can hand the emitter has
// a row.
func TestClassListMatchesClang(t *testing.T) {
	lc, err := exec.LookPath("llvm-config-14")
	require.NoError(t, err, "the pinned clang 14's llvm-config")
	inc, err := exec.Command(lc, "--includedir").Output()
	require.NoError(t, err)
	src, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(inc)), "clang", "AST", "StmtNodes.inc"))
	require.NoError(t, err)
	var want []string
	for _, m := range regexp.MustCompile(`(?m)^(ABSTRACT_STMT\()?[A-Z_]+\((\w+), *(\w+)\)\)?\s*$`).FindAllStringSubmatch(string(src), -1) {
		kind := "concrete"
		if m[1] != "" {
			kind = "abstract"
		}
		want = append(want, kind+" "+m[2]+" "+m[3])
	}
	var got []string
	for _, line := range strings.Split(classList, "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			got = append(got, line)
		}
	}
	require.Equal(t, want, got)
}

// TestBaseTableHasEveryClass: the base table has one row per concrete class, numbered from 1 in list order, every
// one not modelled until a dialect's row replaces it; a dialect's row keeps the class's number.
func TestBaseTableHasEveryClass(t *testing.T) {
	cs, _, err := classes()
	require.NoError(t, err)
	base, err := BaseTable()
	require.NoError(t, err)
	for i, c := range cs {
		r, ok := base.Row(c)
		require.True(t, ok, c)
		require.Equal(t, uint16(i+1), r.No, c)
		require.Equal(t, translate.StatusNotModeled, r.Status, c)
	}
	ext, err := base.With(Row{Class: "ReturnStmt"})
	require.NoError(t, err)
	r, _ := ext.Row("ReturnStmt")
	old, _ := base.Row("ReturnStmt")
	require.Equal(t, old.No, r.No)
	require.Equal(t, translate.StatusModeled, r.Status)
	require.Equal(t, translate.StatusNotModeled, old.Status, "With copies: the base table is unchanged")
	_, err = base.With(Row{Class: "NoSuchExpr"})
	require.ErrorContains(t, err, "no such clang class")
}
