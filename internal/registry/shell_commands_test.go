package registry

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog/shell"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/shellscript"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// TestShellOptions_commands: what is stored of each command of the file that the answers' reader is tested by too (detect, TestWithoutKeys_commands).
func TestShellOptions_commands(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(repofile.Path(t, "internal/withheld/testdata/commands.txt"))
	require.NoError(t, err)
	f, err := shellscript.New(shell.Options)
	require.NoError(t, err)
	marks := strings.NewReplacer(withheld.Published, "withheld (published)", withheld.Unpublished, "withheld", withheld.Mark, "withheld")
	quotes := strings.NewReplacer(`"`, "", `'`, "")
	for line := range strings.Lines(string(text)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		row := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		file, err := f.Read(lang.File{}, []byte(row[0]))
		require.NoError(t, err)
		commands, _ := file.Docs[0].Root.Member("commands")
		require.Len(t, commands.Members, 1, row[0])
		got := marks.Replace(commands.Members[0].Text)
		if len(row) == 2 {
			assert.Equal(t, quotes.Replace(row[1]), quotes.Replace(got), row[0])
			continue
		}
		require.Len(t, row, 4, row[0])
		assert.Equal(t, row[2], got, row[0])
		assert.NotEqual(t, quotes.Replace(row[1]), quotes.Replace(got), "no difference to explain: %s", row[0])
	}
}
