package lang

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitModule(t *testing.T) {
	for repository, want := range map[string]string{
		"https://github.com/ExampleOrg/example-contracts":     "github.com/ExampleOrg/example-contracts",
		"https://GitHub.com/ExampleOrg/example-contracts.git": "github.com/ExampleOrg/example-contracts",
		"https://gitlab.example.com/group/sub/repo.git/":      "gitlab.example.com/group/sub/repo",
		"http://127.0.0.1:8080/x/y":                           "127.0.0.1:8080/x/y",
		"git@github.com:a/b.git":                              "",
		"ssh://git@github.com/a/b":                            "",
		"file:///etc":                                         "",
		"../sibling":                                          "",
		"https://github.com":                                  "",
		"https://github.com/":                                 "",
		"https://github.com/a/../b":                           "",
		"https://github.com/a/%2e%2e/b":                       "",
		"https://github.com/a//b":                             "",
		"https://github.com/a/b?x=1":                          "",
		"https://github.com/a/b#main":                         "",
		"https://github.com/a/@v":                             "",
		"--upload-pack=x":                                     "",
		"":                                                    "",
	} {
		got, err := GitModule(repository)
		if want == "" {
			require.Error(t, err, repository)
			continue
		}
		require.NoError(t, err, repository)
		require.Equal(t, want, got)
	}
	_, err := GitModule("https://me:secret@github.com/a/b")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret")
	_, err = GitModule("https://me:secret@github.com:port/a")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "secret")
}

func TestGitHash(t *testing.T) {
	commit := strings.Repeat("0a", 20)
	h, ok := GitHash(commit)
	require.True(t, ok)
	require.Equal(t, "git-commit:"+commit, h)
	for _, v := range []string{"", "main", "v1.0.0", "abc1234", strings.ToUpper(commit), commit + "0", commit + "\n"} {
		_, ok := GitHash(v)
		require.False(t, ok, "%q", v)
	}
}
