package withheld

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWithoutCredentials(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://s3cret@host/x", "https://host/x"},
		{"https://user:s3cret@host/x", "https://host/x"},
		{"https://user:s3cret@host:8443/x.git#v1", "https://host:8443/x.git#v1"},
		{"HTTPS://user:s3cret@host/x", "HTTPS://host/x"},
		{"https://s3cret@host", "https://host"},
		{"ssh://user:s3cret@host/x", "ssh://host/x"},
		{"git+https://s3cret@host/x.git#main", "git+https://host/x.git#main"},
		// git over ssh: the user says how the host is asked
		{"ssh://git@host/o/r", "ssh://git@host/o/r"},
		{"git+ssh://git@host/o/r.git", "git+ssh://git@host/o/r.git"},
		{"ssh://git:s3cret@host/o/r", "ssh://git@host/o/r"},
		{"git@host:org/repo", "git@host:org/repo"},
		// the query
		{"https://host/x?access_token=s3cret", "https://host/x"},
		{"https://host/x?private_token=s3cret&ref=v1#f", "https://host/x?ref=v1#f"},
		{"https://host/x?ref=v1&access%5Ftoken=s3cret", "https://host/x?ref=v1"},
		{"https://host/x?ref=v1", "https://host/x?ref=v1"},
		// no address by its form, and an '@' that belongs to no host
		{"https://user:s3/cret@host/x", "https://host/x"},
		{"https://user:s3#cret@host/x", "https://host/x"},
		{"https://user:s3?cret@host/x", "https://host/x"},
		{"https://user:s3@cret@host/x", "https://host/x"},
		{"https://s3#cret@host/x", "https://host/x"},
		{"https://host/@scope/pkg/-/pkg-1.0.0.tgz", "https://host/@scope/pkg/-/pkg-1.0.0.tgz"},
		{"https://host:8443/a@1.0.0", "https://host:8443/a@1.0.0"},
		{"https://[::1]:8443/a@1.0.0", "https://[::1]:8443/a@1.0.0"},
		// addresses inside a text
		{"pkg @ git+https://s3cret@host/x.git@v1 ; os_name == 'nt'", "pkg @ git+https://host/x.git@v1 ; os_name == 'nt'"},
		{"@s/n@https://user:s3cret@host/x.tgz", "@s/n@https://host/x.tgz"},
		{"x@patch:x@https%3A//user%3As3cret@host/x.tgz#./a.patch", "x@patch:x@https%3A//host/x.tgz#./a.patch"},
		{"dep 1.0.0 (git+https://s3cret@host/x?branch=b#0a1b)", "dep 1.0.0 (git+https://host/x?branch=b#0a1b)"},
		{"https://s3cret@a/x https://s3cret@b/y", "https://a/x https://b/y"},
		// what is no address
		{"", ""}, {"^1.2.3", "^1.2.3"}, {"alias:@s/n@1.0.0", "alias:@s/n@1.0.0"}, {"../lib/a@b", "../lib/a@b"}, {"github:o/r#v1", "github:o/r#v1"},
	} {
		got := WithoutCredentials(c.in)
		require.Equal(t, c.want, got, c.in)
		require.Equal(t, got, WithoutCredentials(got), "a second time changes nothing: %s", c.in)
		require.False(t, strings.Contains(got, "s3cret"), c.in)
	}
}
