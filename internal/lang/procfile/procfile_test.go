package procfile

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Each line of a name and a command is a process type, whatever the command holds, its site the line; a line of another
// form is none.
func TestParse(t *testing.T) {
	t.Parallel()
	in := "# run it\nweb: gunicorn app:app --log-config 'a: b' # c\r\n\nworker:python -m jobs  \nno command:\nnot a type: x\nweb-2:   node x.js"
	var got []string
	for _, m := range Parse([]byte(in)).Members {
		c, ok := m.Member("command")
		require.True(t, ok)
		require.Equal(t, m.Site, c.Site)
		got = append(got, m.Key+" | "+c.Text+" | "+in[m.Site.Start:m.Site.End])
	}
	require.Equal(t, []string{
		"web | gunicorn app:app --log-config 'a: b' # c | web: gunicorn app:app --log-config 'a: b' # c",
		"worker | python -m jobs | worker:python -m jobs",
		"web-2 | node x.js | web-2:   node x.js",
	}, got)
	require.Empty(t, Parse(nil).Members)
}

func TestClaims(t *testing.T) {
	t.Parallel()
	f, err := New()
	require.NoError(t, err)
	for p, want := range map[string]bool{"Procfile": true, "api/Procfile": true, "Procfile.dev": true, "Procfiles": false, "procfile": false, "x.Procfile": false} {
		require.Equal(t, want, f.Claims(p), p)
	}
}
