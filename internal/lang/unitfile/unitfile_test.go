package unitfile

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// shown is the tree below n, one line per scalar: its path and text, a question mark after one the service manager
// completes.
func shown(n *lang.DataNode, at string) []string {
	if n.Kind == lang.DataScalar {
		s := at + " = " + n.Text
		if n.Quote == lang.QuoteNone {
			s += " ?"
		}
		return []string{s}
	}
	var out []string
	for _, m := range n.Members {
		p := at + "/" + m.Key
		if n.Kind == lang.DataList {
			p = at
		}
		out = append(out, shown(m, p)...)
	}
	return out
}

// TestParse: each file, and by hand what systemd.syntax(7) says it states.
func TestParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src string
		want      []string
	}{
		{"a service", "# x\n[Unit]\nAfter=db.service net.target\n[Service]\nExecStart=-/bin/api -c \"a b\" $$x\nUser = api\n",
			[]string{"/units/a.service/Unit/After = db.service", "/units/a.service/Unit/After = net.target", "/units/a.service/Service/ExecStart = /bin/api",
				"/units/a.service/Service/ExecStart = -c", "/units/a.service/Service/ExecStart = a b", "/units/a.service/Service/ExecStart = $x", "/units/a.service/Service/User = api"}},
		{"the last one counts, a list grows, an empty value takes back",
			"[Service]\nUser=a\nUser=b\nEnvironment=A=1 \"B=x y\"\nEnvironment=C=$D\nExecStart=/x\nExecStart=\nExecStart=/y\n",
			[]string{"/units/a.service/Service/User = b", "/units/a.service/Service/Environment = A=1", "/units/a.service/Service/Environment = B=x y",
				"/units/a.service/Service/Environment = C=$D", "/units/a.service/Service/ExecStart = /y"}},
		{"a value of several lines, a comment between them", "[Service]\nExecStart=/x \\\n# no\n  -a \\\n  -b\nUser=u\n",
			[]string{"/units/a.service/Service/ExecStart = /x", "/units/a.service/Service/ExecStart = -a", "/units/a.service/Service/ExecStart = -b", "/units/a.service/Service/User = u"}},
		{"what the service manager completes", "[Service]\nExecStart=/x %i ${PORT} 5%%\nUser=%u\n",
			[]string{"/units/a.service/Service/ExecStart = /x", "/units/a.service/Service/ExecStart = %i ?", "/units/a.service/Service/ExecStart = ${PORT} ?",
				"/units/a.service/Service/ExecStart = 5%", "/units/a.service/Service/User = %u ?"}},
		{"a file that is no unit's: XML", "<?xml version=\"1.0\"?>\n<service><short>x</short></service>\n", nil},
		{"quotes inside a word", "[Service]\nEnvironment=A=\"b c\" 'D=e \"f'\n",
			[]string{"/units/a.service/Service/Environment = A=b c", "/units/a.service/Service/Environment = D=e \"f"}},
		{"escapes, and one that stands for nothing", "[Service]\nEnvironment=A\\x3d1\\x20\\u00e9\\s\\101\\t \"B=\\\"\"\nExecStart=/x \\d\n",
			[]string{"/units/a.service/Service/Environment = A=1 \u00e9 A\t", "/units/a.service/Service/Environment = B=\"",
				"/units/a.service/Service/ExecStart = /x", "/units/a.service/Service/ExecStart = \\d"}},
		{"a dollar that names no variable", "[Service]\nExecStart=/x ^a$ a$b $c a${d}\n",
			[]string{"/units/a.service/Service/ExecStart = /x", "/units/a.service/Service/ExecStart = ^a$", "/units/a.service/Service/ExecStart = a$b",
				"/units/a.service/Service/ExecStart = $c ?", "/units/a.service/Service/ExecStart = a${d} ?"}},
		{"the time of starting and of stopping in one", "[Service]\nTimeoutSec=7\n",
			[]string{"/units/a.service/Service/TimeoutStartSec = 7", "/units/a.service/Service/TimeoutStopSec = 7"}},
		{"the name a program is given is no argument, and a semicolon in a word ends no command", "[Service]\nExecStart=-@/bin/x name a\\;b \\; c\n",
			[]string{"/units/a.service/Service/ExecStart = /bin/x", "/units/a.service/Service/ExecStart = a\\;b", "/units/a.service/Service/ExecStart = ;",
				"/units/a.service/Service/ExecStart = c"}},
		{"no service", "[D-BUS Service]\nName=org.x\n", []string{"/D-BUS Service/Name = org.x"}},
		{"nothing", "", nil},
		{"a name of a unit has no quotes, and its backslash is its own", "[Unit]\nAfter=dev-a\\x2db.device %i.mount\n[Service]\nUser=u\n",
			[]string{"/units/a.service/Unit/After = dev-a\\x2db.device", "/units/a.service/Unit/After = %i.mount ?", "/units/a.service/Service/User = u"}},
		{"a template of a command's own is text", "[Service]\nExecStart=/x --format {{.Names}}\n",
			[]string{"/units/a.service/Service/ExecStart = /x", "/units/a.service/Service/ExecStart = --format", "/units/a.service/Service/ExecStart = {{.Names}}"}},
	} {
		root, skipped, err := Parse("a.service", []byte(c.src))
		require.NoError(t, err, c.name)
		require.Empty(t, skipped, c.name)
		require.Equal(t, c.want, shown(root, ""), c.name)
	}
}

// TestParse_unitOfTheFile: which service each file speaks of (systemd.unit(5), systemd.timer(5)), and which it claims.
func TestParse_unitOfTheFile(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		at, src string
		want    []string
	}{
		{"d/api.timer", "[Timer]\nOnCalendar=Mon *-*-* 02:00\nOnCalendar=daily\nOnBootSec=5min\n", []string{"/units/api.service/Timer/OnCalendar = Mon *-*-* 02:00",
			"/units/api.service/Timer/OnCalendar = daily", "/units/api.service/Timer/OnBootSec = 5min"}},
		{"d/api.timer", "[Timer]\nOnCalendar=daily\nUnit=other.service\n",
			[]string{"/units/other.service/Timer/OnCalendar = daily", "/units/other.service/Timer/Unit = other.service"}},
		{"d/api.timer", "[Other]\nA=b\n", []string{"/Other/A = b"}},
		{"d/api.service.d/10-x.conf", "[Service]\nRestart=always\n", []string{"/units/api.service/Service/Restart = always"}},
		{"d/w@.service", "[Service]\nUser=u\n", []string{"/units/w@.service/Service/User = u"}},
	} {
		root, skipped, err := Parse(c.at, []byte(c.src))
		require.NoError(t, err, c.at)
		require.Empty(t, skipped, c.at)
		require.Equal(t, c.want, shown(root, ""), c.at)
	}
	f, err := New()
	require.NoError(t, err)
	for p, claimed := range map[string]bool{"a.service": true, "a.timer": true, "a.service.d/b.conf": true, "a.timer.d/b.conf": false,
		"nginx.conf": false, "conf.d/a.conf": false, ".d/a.conf": false, "a.service.d/README": false, "a.socket": false} {
		require.Equal(t, claimed, f.Claims(p), p)
	}
}

// TestParse_severalCommands: each command is a list of its words, in the order they run, whether one line states them or
// several.
func TestParse_severalCommands(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"ExecStart=/a 1 ; /b\nExecStart=/c\n", "ExecStart=/a 1\nExecStart=/b\nExecStart=/c\n"} {
		root, _, err := Parse("a.service", []byte("[Service]\nType=oneshot\n"+src))
		require.NoError(t, err)
		units, _ := root.Member(unitsKey)
		s, _ := units.Members[0].Member("Service")
		list, _ := s.Member("ExecStart")
		var got [][]string
		for _, c := range list.Members {
			require.Equal(t, lang.DataList, c.Kind)
			var ws []string
			for _, w := range c.Members {
				ws = append(ws, w.Text)
			}
			got = append(got, ws)
		}
		require.Equal(t, [][]string{{"/a", "1"}, {"/b"}, {"/c"}}, got)
	}
}

// TestParse_whatTheServiceManagerSkips: each place systemd 249 (systemd-analyze verify) warns of and goes on after, by the
// line it is in, and what is left; and each file it does not load, or that is no unit yet.
func TestParse_whatTheServiceManagerSkips(t *testing.T) {
	t.Parallel()
	const at = "/units/a.service/"
	for _, c := range []struct {
		name, src string
		skipped   []string
		want      []string
	}{
		{"before a section", "User=a\n[Service]\nUser=b\n", []string{"User=a\n"}, []string{at + "Service/User = b"}},
		{"no equals sign, no name", "[Service]\nUser\nUser=b\n=c\n", []string{"User\n", "=c\n"}, []string{at + "Service/User = b"}},
		{"words of Environment that assign nothing", "[Service]\nEnvironment=x A=1 1B=2 C=3\n", []string{"Environment=x A=1 1B=2 C=3\n"},
			[]string{at + "Service/Environment = A=1", at + "Service/Environment = C=3"}},
		{"a quote that does not end, and what follows it", "[Service]\nEnvironment=A=1 \"B=2 C=3\nUser=u\n", []string{"Environment=A=1 \"B=2 C=3\n"},
			[]string{at + "Service/Environment = A=1", at + "Service/User = u"}},
		{"an escape of nothing in Environment", "[Service]\nEnvironment=A=\\d B=1\nUser=u\n", []string{"Environment=A=\\d B=1\n"}, []string{at + "Service/User = u"}},
		{"PassEnvironment takes names", "[Service]\nPassEnvironment=A B=1\n", []string{"PassEnvironment=A B=1\n"}, []string{at + "Service/PassEnvironment = A"}},
		{"After takes whole names without quotes", "[Unit]\nAfter=network \"x.service\" y.service\n[Service]\nUser=u\n",
			[]string{"After=network \"x.service\" y.service\n"}, []string{at + "Unit/After = y.service", at + "Service/User = u"}},
		{"a command marked with a minus", "[Service]\nExecStart=/x\nExecStart=-/y \"a\n", []string{"ExecStart=-/y \"a\n"}, []string{at + "Service/ExecStart = /x"}},
		{"the path of a command", "[Service]\nExecStart=/x\nExecStart=\"/y a\n", []string{"ExecStart=\"/y a\n"}, []string{at + "Service/ExecStart = /x"}},
	} {
		root, skipped, err := Parse("a.service", []byte(c.src))
		require.NoError(t, err, c.name)
		var got []string
		for _, s := range skipped {
			got = append(got, c.src[s.Start:s.End])
		}
		require.Equal(t, c.skipped, got, c.name)
		require.Equal(t, c.want, shown(root, ""), c.name)
	}
	for src, says := range map[string]string{
		"[Service\n":                           "line 1: a section's name does not end",
		"[Service]\nExecStart=/x \"a\n":        "line 2: a quote of a command does not end",
		"[Service]\n{% if x == 1 %}\nUser=a\n": "line 2: a template",
		"[Service]\nUser={{ user }}\n":         "line 2: a template",
		"{{- if .Values.x }}\n[Service]\n":     "line 1: a template",
		"<% x %>\n[Service]\n":                 "line 1: a template",
	} {
		_, _, err := Parse("a.service", []byte(src))
		require.ErrorContains(t, err, says, "%q", src)
	}
}
