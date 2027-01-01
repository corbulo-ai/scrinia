package indexer_test

import (
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
)

// TestTranslate_widths: the files of a program are translated side by side, and the graph is the same, part for part, as with
// one at a time: in each language of the kit, with files that share classes, one that does not parse and one with no code.
func TestTranslate_widths(t *testing.T) {
	t.Parallel()
	program := func(name string) string {
		p, err := exec.LookPath(name)
		require.NoError(t, err)
		p, err = filepath.EvalSymlinks(p)
		require.NoError(t, err)
		return p
	}
	repo := map[string]string{
		"py/__init__.py": "", "py/bad.py": "def (\n", "rb/bad.rb": "def (\n", "rb/none.rb": "# nothing\n", "java/Bad.java": "class {\n",
		"py/base.py":     "class Base:\n    def run(self, x: str) -> str:\n        return self.keep(x)\n    def keep(self, x):\n        return x\n",
		"rb/base.rb":     "class Base\n  def run(x) = keep(x)\n  def keep(x)\n    @x = x\n  end\nend\n",
		"java/Base.java": "package java;\npublic class Base {\n  protected String x;\n  public String run(String x) { return keep(x); }\n  String keep(String x) { this.x = x; return x; }\n}\n",
		"c/base.h":       "struct base { int x; };\nstatic inline int keep(struct base *b, int x) { b->x = x; return b->x; }\nint run0(struct base *b);\n",
	}
	for i := range 14 {
		repo[fmt.Sprintf("py/m%d.py", i)] = fmt.Sprintf("from py.base import Base\n\nclass M%[1]d(Base):\n    def keep(self, x):\n        for y in [x, 'm%[1]d']:\n            print(y)\n        return super().keep(x + '%[1]d')\n\ndef call%[1]d(x):\n    return M%[1]d().run(x)\n", i)
		repo[fmt.Sprintf("rb/m%d.rb", i)] = fmt.Sprintf("class M%[1]d < Base\n  def keep(x)\n    [x, :m%[1]d].each { |y| puts y }\n    super(\"#{x}%[1]d\")\n  end\nend\n\ndef call%[1]d(x) = M%[1]d.new.run(x)\n", i)
		repo[fmt.Sprintf("java/M%d.java", i)] = fmt.Sprintf("package java;\npublic class M%[1]d extends Base {\n  @Override String keep(String x) { for (String y : new String[]{x, \"m%[1]d\"}) System.out.println(y); return super.keep(x + %[1]d); }\n  static String call(String x) { return new M%[1]d().run(x); }\n}\n", i)
		repo[fmt.Sprintf("c/m%d.c", i)] = fmt.Sprintf("#include \"base.h\"\nint run%[1]d(struct base *b) { int s = 0; for (int i = 0; i < %[1]d; i++) s += keep(b, i); return s; }\n", i)
	}
	stored := func(width int) map[string]int64 {
		cfg := config(t, repo, "c1")
		cfg.Width, cfg.Claim = width, 1<<31
		cfg.Python, cfg.Java, cfg.Ruby = program("python3.13"), program("java"), program("ruby3.4")
		res, err := indexer.Index(t.Context(), cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.NotNil(t, res.Pointer, res.Report.Text)
		out := map[string]int64{}
		require.NoError(t, filepath.WalkDir(cfg.Store, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Base(filepath.Dir(filepath.Dir(p))) != "blob" {
				return err
			}
			at, err := d.Info()
			if err != nil {
				return err
			}
			out[d.Name()] = at.Size() // a part is named by its content
			return nil
		}))
		return out
	}
	one := stored(1)
	require.NotEmpty(t, one)
	for _, width := range []int{4, 16} {
		require.Equal(t, one, stored(width), "at width %d", width)
	}
}
