package ruby

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/ruby/rbemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// rubyOutput runs the machine's Ruby of the emitter's release (ruby3.4 on PATH) with no gem and no inherited
// environment (as the emitter runs it).
func rubyOutput(t *testing.T, args ...string) string {
	t.Helper()
	ruby, err := exec.LookPath("ruby" + rbemit.Versions[0])
	require.NoError(t, err, "the tests run the Ruby %s on PATH as ruby%s", rbemit.Versions[0], rbemit.Versions[0])
	cmd := exec.Command(ruby, append([]string{"--disable-gems"}, args...)...)
	cmd.Env = []string{"LANG=C.UTF-8"}
	out, err := cmd.Output()
	require.NoError(t, err, "the Ruby %s", ruby)
	return string(out)
}

// TestCoreList: core.txt is what core.rb writes on the pinned Ruby, so the constants, the methods every object
// answers and the object constants the translation resolves are the interpreter's own.
func TestCoreList(t *testing.T) {
	want, err := os.ReadFile("core.txt")
	require.NoError(t, err)
	require.Equal(t, string(want), rubyOutput(t, "core.rb"), "regenerate: ruby --disable-gems core.rb > core.txt")
	c, err := readCore()
	require.NoError(t, err)
	require.Equal(t, "Thread::Mutex", c.consts["Mutex"], "an alias is read as the class it names")
	require.Equal(t, "Object", c.values["ENV"])
	require.Equal(t, "Kernel", c.object["puts"])
}

// TestNodeTypes: the construct table's rows are the pinned Prism's node classes, every one of them.
func TestNodeTypes(t *testing.T) {
	got := rubyOutput(t, "-e", `require "prism"; puts Prism.constants.reject { |c| Prism.autoload?(c) }.map(&:to_s).`+
		`select { |c| k = Prism.const_get(c); k.is_a?(Class) && k < Prism::Node }.sort`)
	tb, err := newTable()
	require.NoError(t, err)
	require.Equal(t, strings.Fields(got), tb.types)
}

// TestClassify: test files by the runners' rules; every other file is source.
func TestClassify(t *testing.T) {
	var l *Language
	for p, want := range map[string]model.CodeClass{
		"lib/a.rb": model.CodeClassSource, "app/models/user.rb": model.CodeClassSource, "Rakefile": model.CodeClassSource,
		"spec/models/user_spec.rb": model.CodeClassTest, "test/test_helper.rb": model.CodeClassTest,
		"lib/a_test.rb": model.CodeClassTest, "lib/test_a.rb": model.CodeClassTest, "spec/factories/users.rb": model.CodeClassTest,
		"lib/testing.rb": model.CodeClassSource,
	} {
		c, err := l.Classify(p, nil)
		require.NoError(t, err)
		require.Equal(t, want, c.Class, p)
	}
}
