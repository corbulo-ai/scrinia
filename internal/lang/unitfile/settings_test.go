package unitfile

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// TestParse_asTheServiceManagerReadsIt: each file with what systemd 249 (systemd --user --test) makes of it: what is left, and
// the lines it warns of.
func TestParse_asTheServiceManagerReadsIt(t *testing.T) {
	t.Parallel()
	const s, u = "/units/a.service/Service/", "/units/a.service/Unit/"
	for _, c := range []struct {
		name, src string
		want      []string
		skipped   []int
	}{
		{"a carriage return and a NUL end a line", "[Service]\nEnvironment=A=1\rUser=foo\x00Restart=always\r\nKillSignal=INT\n",
			[]string{s + "Environment = A=1", s + "User = foo", s + "Restart = always", s + "KillSignal = INT"}, nil},
		{"a byte order mark, and a line that goes on at the end of the file", "\ufeff[Service]\nEnvironment=A=1 B=2\\",
			[]string{s + "Environment = A=1", s + "Environment = B=2"}, nil},
		{"two backslashes at the end go on in no line", "[Service]\nEnvironment=A=1\\\\\nEnvironment=B=2\n",
			[]string{s + "Environment = A=1\\", s + "Environment = B=2"}, nil},
		{"a text that is none of its setting leaves the one before", "[Service]\nRestart=on-failure\nRestart=Always\nRestartSec=9\nRestartSec=5x\nKillSignal=HUP\nKillSignal=\n" +
			"LimitNOFILE=77\nLimitNOFILE=20:10\nMemoryMax=1G\nMemoryMax=0\nTasksMax=5\nTasksMax=1K\n",
			[]string{s + "Restart = on-failure", s + "RestartSec = 9", s + "KillSignal = HUP", s + "LimitNOFILE = 77", s + "MemoryMax = 1G", s + "TasksMax = 5"},
			[]int{3, 5, 7, 9, 11, 13}},
		{"what an empty value takes back", "[Unit]\nAfter=a.service\nAfter=\nAfter=b.service\n[Service]\nUser=a\nUser=\nWorkingDirectory=/x\nWorkingDirectory=\n" +
			"MemoryMax=1G\nMemoryMax=\nEnvironment=A=1\nEnvironment=\nEnvironment=B=1\nEnvironmentFile=/x\nEnvironmentFile=\n",
			[]string{u + "After = a.service", u + "After = b.service", s + "Environment = B=1"}, nil},
		{"of two assignments of one variable the last counts", "[Service]\nEnvironment=A=1 B=1 A=2\nEnvironment=B=3\n",
			[]string{s + "Environment = A=2", s + "Environment = B=3"}, nil},
		{"every line of a setting nothing is made of", "[Service]\nExecStartPre=/a\nExecStartPre=/b\nGroup=g\n",
			[]string{s + "ExecStartPre = /a", s + "ExecStartPre = /b", s + "Group = g"}, nil},
		{"a path, cleaned, that may be missing", "[Service]\nWorkingDirectory=-//a//b/\nEnvironmentFile=-/a//b\nEnvironmentFile=x\n",
			[]string{s + "WorkingDirectory = /a/b", s + "EnvironmentFile = /a/b"}, []int{4}},
		{"marks before a quoted path, and dollars after a colon", "[Service]\nExecStart=\":-/bin/a\" $$x $X %%\n",
			[]string{s + "ExecStart = /bin/a", s + "ExecStart = $$x", s + "ExecStart = $X", s + "ExecStart = %"}, nil},
		{"a command marked with a minus that names no program", "[Service]\nExecStart=/bin/a\nExecStart=-a/b\nExecStart=-\n",
			[]string{s + "ExecStart = /bin/a"}, []int{3, 4}},
		{"a percent before no letter", "[Service]\nExecStart=/bin/a 5% %-x\n", []string{s + "ExecStart = /bin/a", s + "ExecStart = 5%", s + "ExecStart = %-x"}, nil},
		{"which instance of a template is meant depends on the unit", "[Unit]\nAfter=d@.service d@x.service\n[Service]\n",
			[]string{u + "After = d@.service ?", u + "After = d@x.service"}, nil},
		{"a user made when it starts, and none", "[Service]\nDynamicUser=on\n", []string{s + "DynamicUser = yes"}, nil},
		{"no such user", "[Service]\nDynamicUser=yes\nDynamicUser=off\n", nil, nil},
		{"two commands of a service that is not oneshot: it is not started", "[Service]\nExecStart=/a\nExecStart=/b\n",
			[]string{s + "ExecStart = /a", s + "ExecStart = /b"}, []int{3}},
		{"a variable taken out again, and one assignment of another", "[Service]\nUnsetEnvironment=A \"B=1\" C=2 D\nEnvironment=A=1 B=1 C=1\nPassEnvironment=D E\n",
			[]string{s + "UnsetEnvironment = A", s + "UnsetEnvironment = B=1", s + "UnsetEnvironment = C=2", s + "UnsetEnvironment = D",
				s + "Environment = C=1", s + "PassEnvironment = E"}, nil},
		{"a backslash in a list of names stands for no character", "[Service]\nPassEnvironment=A\\x42 \\u00e9\n",
			[]string{s + "PassEnvironment = Ax42", s + "PassEnvironment = u00e9"}, nil},
		{"the longest run of a service that is a run: none", "[Service]\nType=oneshot\nRuntimeMaxSec=5\n", []string{s + "Type = oneshot"}, []int{3}},
		{"nor is a oneshot service that is always started again", "[Service]\nType=oneshot\nExecStart=/a\nRestart=always\n",
			[]string{s + "Type = oneshot", s + "ExecStart = /a", s + "Restart = always"}, []int{4}},
		{"what only a later version reads stands, and its line is a gap", "[Unit]\nSuccessAction=soft-reboot\n[Service]\nType=notify-reload\nExecStart=/a %d\n" +
			"Environment=A=%D B=%%d C=%c\nRestartSec=1\nRestartSteps=3\nRestartMaxDelaySec=9\nExitType=cgroup\nRuntimeRandomizedExtraSec=2\nDescription=%d\n",
			[]string{u + "SuccessAction = soft-reboot", s + "Type = notify-reload", s + "ExecStart = /a", s + "ExecStart = %d ?", s + "Environment = A=%D ?",
				s + "Environment = B=%d", s + "Environment = C=%c ?", s + "RestartSec = 1", s + "RestartSteps = 3", s + "RestartMaxDelaySec = 9",
				s + "ExitType = cgroup", s + "RuntimeRandomizedExtraSec = 2", s + "Description = %d ?"}, []int{2, 4, 5, 6, 8, 9, 10, 11}},
		{"a type of version 249", "[Service]\nType=notify\nExecStart=/a\n", []string{s + "Type = notify", s + "ExecStart = /a"}, nil},
	} {
		root, skipped, err := Parse("a.service", []byte(c.src))
		require.NoError(t, err, c.name)
		require.Equal(t, c.want, shown(root, ""), c.name)
		var at []int
		for _, s := range skipped {
			at = append(at, lineAt(c.src, int(s.Start)))
		}
		require.Equal(t, c.skipped, at, c.name)
	}
	for _, line := range []string{"User=a:b", "DynamicUser=2", "WorkingDirectory=x/y", "ExecStart=a/b", "ExecStart=/bin/", "ExecStart=@/bin/a", "ExecStart=/a %!\xff",
		"ExecStart=/a ; |/b", "ExecStart=/a %z", `ExecStart=/a\d x`, `ExecStart="/a\tb"`} {
		_, _, err := Parse("a.service", []byte("[Service]\n"+line+"\n"))
		require.ErrorContains(t, err, "line 2: ", line)
		require.ErrorContains(t, err, "does not load the unit", line)
	}
	root, skipped, err := Parse("a.service.d/x.conf", []byte("[Service]\nDynamicUser=no\nExecStart=/a\nExecStart=/b\n"))
	require.NoError(t, err)
	require.Empty(t, skipped, "the service it changes may be a oneshot")
	require.Equal(t, []string{s + "DynamicUser = no", s + "ExecStart = /a", s + "ExecStart = /b"}, shown(root, ""))
	root, _, err = Parse("a.timer", []byte("[Timer]\nOnClockChange=1\nOnTimezoneChange=off\n"))
	require.NoError(t, err)
	require.Equal(t, []string{"/units/a.service/Timer/OnClockChange = yes"}, shown(root, ""))
	root, _, err = Parse("a.timer", []byte("[Timer]\nOnCalendar=daily\nOnBootSec=5\nOnCalendar=\nOnBootSec=6\nOnCalendar=*:*/5\n"))
	require.NoError(t, err)
	require.Equal(t, []string{"/units/a.service/Timer/OnBootSec = 6"}, shown(root, ""), "an empty event takes back those of every kind")
}

// TestRead_whyAServiceIsNotStarted: of each service its own file does not let systemd 249 start, the gap is at the setting that
// is the reason; and those that need no command, or have what their type asks for, have none.
func TestRead_whyAServiceIsNotStarted(t *testing.T) {
	t.Parallel()
	f, err := New()
	require.NoError(t, err)
	for src, at := range map[string][]int{
		"[Unit]\nAfter=a.service\n[Service]\nUser=a\n":                                       {3},
		"[Service]\nExecStop=/a\n":                                                           {1},
		"[Service]\nRemainAfterExit=yes\n":                                                   {1},
		"[Service]\nExecStop=/a\nRemainAfterExit=yes\n":                                      nil,
		"[Service]\nType=simple\nExecStop=/a\nRemainAfterExit=yes\n":                         {1},
		"[Service]\nBusName=a.b\nExecStop=/a\nRemainAfterExit=yes\n":                         {1},
		"[Unit]\nSuccessAction=reboot\n[Service]\n":                                          nil,
		"[Unit]\nSuccessAction=none\n[Service]\n":                                            {3},
		"[Service]\nExecStart=/a\nExecStart=\n":                                              {1},
		"[Service]\nExecStart=-a/b\n":                                                        {1, 2},
		"[Service]\nExecStop=/a\nRemainAfterExit=yes\nRestart=always\n":                      {4},
		"[Service]\nType=oneshot\nExecStart=/a\nRestartForceExitStatus=3\n":                  {4},
		"[Service]\nExecStart=/a\nRestartForceExitStatus=3\n":                                nil,
		"[Service]\nType=oneshot\nExecStart=/a\nMemoryMax=1\nRestartForceExitStatus=x 256\n": {5},
		"[Service]\nType=dbus\nExecStart=/a\n":                                               {2},
		"[Service]\nType=dbus\nBusName=a.b\nExecStart=/a\n":                                  nil,
		"[Service]\nExecStart=/a\nPAMName=x\nKillMode=process\n":                             {4},
		"[Service]\nExecStart=/a\nPAMName=x\nKillMode=mixed\n":                               nil,
		"[Service]\nExecStart=/a\nMemoryMax=x\nExecStart=/b\n":                               {3, 4},
		"[Service]\nExecStart=/a\nExecStartPre=-a/b\nExecStopPost=-/c \"x\n":                 {3, 4},
	} {
		file, err := f.Read(lang.File{Path: "a.service"}, []byte(src))
		require.NoError(t, err, src)
		var got []int
		for _, s := range file.Skipped {
			got = append(got, lineAt(src, int(s.Start)))
		}
		require.Equal(t, at, got, src)
	}
	for _, line := range []string{"ExecStop=a/b", "ExecStartPre=/a \"b", "Group=a:b"} {
		_, err := f.Read(lang.File{Path: "a.service"}, []byte("[Service]\nExecStart=/a\n"+line+"\n"))
		require.ErrorContains(t, err, "line 3: ", line)
	}
	file, err := f.Read(lang.File{Path: "a.service.d/x.conf"}, []byte("[Service]\nUser=a\n"))
	require.NoError(t, err)
	require.Empty(t, file.Skipped, "the service it changes has the command")
}

// TestCalendar: events systemd 249 takes and events it skips.
func TestCalendar(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"daily", "Weekly", "Mon *-*-* 02:00", "Mon..Fri 9:30", "*-02~03", "*:0/15", "2026-*-01", "26-1-1", "00:00 Europe/Berlin", "12:00 UTC", "@1395716396", "Sat,Sun", "*:*:0.5"} {
		require.True(t, isCalendar(s), s)
	}
	for _, s := range []string{"", "never", "*:*/5", "24:00", "Fri..Mon", "13-01", "1969-1-1", "*-*-32", "02", "Foo 1:00", "*", "9/19:00", "@1.5"} {
		require.False(t, isCalendar(s), s)
	}
}

// FuzzParse: any bytes give a tree or an error, and every place is in the file.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"[Service]\nExecStart=-@/x a \"b\\x41\" ; /y ${Z} %i \\\n# c\n d\nEnvironment=A=1 'B=2'\n", "\ufeff[Unit]\r\nAfter=a@.service\x00[Service]\rUser=u\\",
		"[Timer]\nOnCalendar=Mon..Fri *-*~1/3 0/2:00 UTC\nOnBootSec=1h 5min\nUnit=x.service\n", "[Service]\nLimitNOFILE=0x10:20\nMemoryMax=1G 5M\nKillSignal=RTMIN+3\nWorkingDirectory=-~\nDynamicUser=y\nUser=\n",
		"[Service\n", "{{ x }}", "<a>", "=\n[]\n[A]\nb=\\", "[Service]\nEnvironment=\\u00e9\\U0001F600\\777\\x"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, p := range []string{"a.service", "a.timer", "a@.service.d/x.conf"} {
			root, skipped, err := Parse(p, b)
			if err != nil {
				continue
			}
			inside := func(s model.Site, what string) {
				if s.Start > s.End || int(s.End) > len(b) {
					t.Fatalf("%s: %s at %d to %d of %d bytes", p, what, s.Start, s.End, len(b))
				}
			}
			for _, s := range skipped {
				inside(s, "a skipped line")
				if strings.Trim(string(b[s.Start:s.End]), blank+"\x00") == "" {
					t.Fatalf("%s: an empty line is skipped", p)
				}
			}
			var each func(n *lang.DataNode)
			each = func(n *lang.DataNode) {
				inside(n.Site, n.Key)
				if utf8.Valid(b) && !utf8.ValidString(n.Key) {
					t.Fatalf("%s: a name cut in a character: %q", p, n.Key)
				}
				for _, m := range n.Members {
					each(m)
				}
			}
			each(root)
		}
	})
}

// TestParse_growth: reading eight times the file takes about eight times the work, whatever there is much of: the CPU time
// (testexec.ThreadCPUGrowth) and the bytes allocated. A cost with the square, each line looked for among those before or a
// value put together anew at each of its parts, is sixty-four times. The bounds are between them: 28 and 20.
func TestParse_growth(t *testing.T) {
	many := func(format string) func(n int) string {
		return func(n int) string {
			var b strings.Builder
			b.WriteString("[Service]\nType=oneshot\n")
			for i := range n {
				fmt.Fprintf(&b, format, i)
			}
			return b.String()
		}
	}
	one := func(open, part, end string) func(n int) string {
		return func(n int) string { return "[Service]\n" + open + strings.Repeat(part, n) + end + "\n" }
	}
	for name, c := range map[string]struct {
		of func(n int) string
		n  int
	}{
		"settings of as many names":   {many("X%d=1\n"), 1250},
		"lines of one setting":        {many("X=%d\n"), 1250},
		"variables, a line each":      {many("Environment=A%d=1\n"), 1250},
		"one variable, over and over": {many("Environment=A=%d\n"), 1250},
		"sections":                    {many("[S%d]\nA=b\n"), 1250},
		"commands":                    {many("ExecStart=/bin/x %d\n"), 1000},
		"commands of one line":        {one("Type=oneshot\nExecStart=/a", " ; /b", ""), 1250},
		"lines skipped":               {many("x%d\n"), 1250},
		"a line that goes on":         {one("ExecStart=/a", " \\\n b", ""), 1250},
		"comments in it":              {one("ExecStart=/a \\\n", "# x\n", "b"), 1250},
		"one value":                   {one("ExecStart=/a ", "x", ""), 1 << 17},
		"a value of escapes":          {one("Environment=A=", "\\x41", ""), 1 << 15},
		"backslashes":                 {one("ExecStart=/a ", "\\\\", ""), 1 << 16},
		"braces of no template":       {one("ExecStart=/a ", "{{", ""), 1 << 16},
	} {
		t.Run(name, func(t *testing.T) {
			read := func(n int) func() {
				src := []byte(c.of(n))
				return func() {
					_, _, err := Parse("a.service", src)
					require.NoError(t, err)
				}
			}
			small, large := read(c.n), read(8*c.n-64)
			allocated := func(op func()) uint64 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				op()
				runtime.ReadMemStats(&after)
				return after.TotalAlloc - before.TotalAlloc
			}
			few, many := allocated(small), allocated(large)
			t.Parallel() // the bytes are the process's, the CPU time this thread's
			growth := testexec.ThreadCPUGrowth(t, small, large)
			t.Logf("%d bytes, eight times %d; %.1f times the CPU", few, many, growth)
			require.LessOrEqual(t, many, 20*few, "bytes")
			require.Less(t, growth, 28.0, "CPU")
		})
	}
}
