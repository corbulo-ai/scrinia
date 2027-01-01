package gql_test

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
)

// headerSets are the two sets of C library headers a test that reads C runs under, by name: this system's own, and the
// fixture headers that state the forms of Apple's (internal/lang/c/testdata/apple-headers), which stand on CPATH before the
// system's. The same program has the same answer under both wherever the truth is the same (docs/languages.md, "Rules for
// libraries"): Apple's keep the standard streams in variables of its own and make the names macros for them, define the copies
// and the text builders as the compiler's checked forms (_FORTIFY_SOURCE, on by default in its headers), and make htons a
// macro that ends in a call of libkern's inline byte swap.
var headerSets = []struct {
	name string
	set  func(t *testing.T)
}{
	{"this system's headers", nil},
	{"Apple's headers", func(t *testing.T) { t.Setenv("CPATH", repofile.Path(t, "internal/lang/c/testdata/apple-headers")) }},
}

// underBoth runs body under each set of headers (headerSets), as a subtest named for it.
func underBoth(t *testing.T, body func(t *testing.T)) {
	t.Helper()
	for _, h := range headerSets {
		t.Run(h.name, func(t *testing.T) {
			if h.set != nil {
				h.set(t)
			}
			body(t)
		})
	}
}

// What the functions of the C and C++ standard libraries and of POSIX do beyond the program, and what a program puts into and takes
// out of them.

type cOp struct {
	Place                 string
	Effect, Writes, Reads []string
	Callee                []struct{ Name string }
	Origins               struct {
		Complete bool
		Rows     []struct {
			Kind   string
			Inputs []string
			At     struct{ Place, Op, Literal, Local string }
		}
		Gaps []struct{ Reason, Place, Read string }
	}
}

type cOps struct {
	Total    int
	Complete bool
	Gaps     []struct{ Kind, Reason, Place, Read string }
	Rows     []cOp
}

func (l cOps) callees() (out []string) {
	for _, r := range l.Rows {
		out = append(out, r.Callee[0].Name)
	}
	return out
}

func cOpsOf(t *testing.T, h *heldfixture.Held, where string, argument int) cOps {
	t.Helper()
	var got struct{ Ops cOps }
	askHeld(t, h, fmt.Sprintf(`{ ops(%s) { total complete gaps { kind reason place read } rows(first: 200) { place effect writes reads callee { name }
		origins(argument: %d) { complete rows { kind inputs at { place op literal local } } gaps { reason place read } } } } }`, where, argument), &got)
	return got.Ops
}

// from are the origins of the asked argument: a literal by its text, an input by its source, a parameter by its name.
func (o cOp) from() string {
	var out []string
	for _, r := range o.Origins.Rows {
		switch {
		case len(r.Inputs) > 0:
			out = append(out, strings.Join(r.Inputs, "|"))
		case r.At.Literal != "":
			out = append(out, r.At.Literal)
		default:
			out = append(out, r.Kind+" "+r.At.Local)
		}
	}
	return strings.Join(out, "; ")
}

const twoOfC = `#include <stdio.h>
#include <stdlib.h>
FILE *a(const char *name) { char p[256]; snprintf(p, sizeof p, "/data/%s", name); return fopen(p, "r"); }
int b(const char *branch) { char c[256]; snprintf(c, sizeof c, "git checkout %s", branch); return system(c); }
int main(int argc, char **argv) { a(argv[1]); return b(getenv("BRANCH")); }
`

// TestCLibraryFilesAndPrograms: opening a file and running a command are effects, and their argument has the text it is put together from:
// the fixed form and what is put into it. The text is put together by snprintf, which Apple's headers define as the compiler's
// checked form of it: under both, the copy is followed.
func TestCLibraryFilesAndPrograms(t *testing.T) {
	underBoth(t, cLibraryFilesAndPrograms)
}

func cLibraryFilesAndPrograms(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": twoOfC})
	files, programs := cOpsOf(t, h, `effect: [File]`, 0), cOpsOf(t, h, `effect: [ProcExec]`, 0)
	require.Equal(t, []string{"c.fopen"}, files.callees())
	require.Equal(t, []string{"File"}, files.Rows[0].Reads)
	require.Equal(t, []string{"c.system"}, programs.callees())
	for text, op := range map[string]cOp{"/data/%s": files.Rows[0], "git checkout %s": programs.Rows[0]} {
		require.Contains(t, op.from(), text)
		require.False(t, op.Origins.Complete)
	}
	require.Contains(t, files.Rows[0].from(), "argv")
	require.Contains(t, programs.Rows[0].from(), "Env")
	require.True(t, files.Complete, files.Gaps)
	require.True(t, programs.Complete, programs.Gaps)
}

// TestCTextGivenByItsAddress: what an argument points at is asked for with it, however the text came to be there. The copies are
// strcpy, memcpy and strcat, which Apple's headers define as the compiler's checked forms of themselves: under both, the text
// is followed.
func TestCTextGivenByItsAddress(t *testing.T) {
	underBoth(t, cTextGivenByItsAddress)
}

func cTextGivenByItsAddress(t *testing.T) {
	const head = "#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\n#include <unistd.h>\n#include <sys/socket.h>\n" +
		"struct t { char buf[64]; };\nstatic void put(char *d, const char *f) { strcpy(d, f); }\n"
	for name, c := range map[string]struct{ body, want string }{
		"copied into a variable":           {`char p[64]; strcpy(p, n); fopen(p, "r");`, "EntryInput n"},
		"a character at a time":            {`char p[64]; p[0] = n[0]; p[1] = 0; fopen(p, "r");`, "EntryInput n"},
		"added to what it began with":      {`char p[64] = "begin"; strcat(p, n); fopen(p, "r");`, "EntryInput n"},
		"what it began with":               {`char p[64] = "begin"; strcat(p, n); fopen(p, "r");`, "begin"},
		"by its address":                   {`char p[64]; strcpy(&p[0], n); fopen(p, "r");`, "EntryInput n"},
		"by the address of the array":      {`char p[64]; memcpy(&p, n, 9); fopen(p, "r");`, "EntryInput n"},
		"of a length not fixed":            {`char p[k]; strcpy(p, n); fopen(p, "r");`, "EntryInput n"},
		"in memory asked for":              {`char *p = malloc(64); strcpy(p, n); fopen(p, "r");`, "EntryInput n"},
		"in a record":                      {`struct t x; strcpy(x.buf, n); fopen(x.buf, "r");`, "EntryInput n"},
		"in a list of records":             {`struct t x[2]; strcpy(x[1].buf, n); fopen(x[1].buf, "r");`, "EntryInput n"},
		"in a list of texts":               {`char x[2][64]; strcpy(x[1], n); fopen(x[1], "r");`, "EntryInput n"},
		"by a function of the program":     {`char p[64]; put(p, n); fopen(p, "r");`, "EntryInput n"},
		"copied again":                     {`char p[64]; strcpy(p, n); fopen(strdup(p), "r");`, "EntryInput n"},
		"read from standard input or file": {`char p[64]; fgets(p, 64, stdin); fopen(p, "r");`, "File|Stdin"},
		"received":                         {`char p[64]; recv(k, p, 64, 0); fopen(p, "r");`, "Message"},
	} {
		t.Run(name, func(t *testing.T) {
			got := cOpsOf(t, heldfixture.Hold(t, map[string]string{"a.c": head + "void f(const char *n, int k) { " + c.body + " }\n"}), `callee: ["c.fopen"], op: [Call]`, 0)
			require.Len(t, got.Rows, 1)
			require.Contains(t, got.Rows[0].from(), c.want, got.Rows[0].Origins.Gaps)
		})
	}
}

// TestCLibraryByEffect: what each group of functions does, with the direction where a call says it.
func TestCLibraryByEffect(t *testing.T) {
	const head = "#define _GNU_SOURCE\n#include <stdio.h>\n#include <stdlib.h>\n#include <fcntl.h>\n#include <unistd.h>\n#include <time.h>\n#include <dirent.h>\n" +
		"#include <sys/stat.h>\n#include <sys/socket.h>\n#include <sys/random.h>\n#include <spawn.h>\n#include <dlfcn.h>\n#include <syslog.h>\n"
	for body, want := range map[string]struct{ effect, writes, reads []string }{
		`open(n, O_WRONLY | O_CREAT, 0600);`:               {[]string{"File"}, []string{"File"}, nil},
		`open(n, O_RDONLY);`:                               {[]string{"File"}, nil, []string{"File"}},
		`open(n, k);`:                                      {[]string{"File"}, nil, nil},
		`fopen(n, "a+");`:                                  {[]string{"File"}, []string{"File"}, nil},
		`struct stat s; stat(n, &s);`:                      {[]string{"File"}, nil, []string{"File"}},
		`unlink(n);`:                                       {[]string{"File"}, []string{"File"}, nil},
		`rename(n, "x");`:                                  {[]string{"File"}, []string{"File"}, nil},
		`opendir(n);`:                                      {[]string{"File"}, nil, []string{"File"}},
		`execl("/bin/sh", "sh", "-c", n, (char *)0);`:      {[]string{"ProcExec"}, nil, nil},
		`char *v[] = {0}; execve(n, v, v);`:                {[]string{"ProcExec"}, nil, nil},
		`popen(n, "r");`:                                   {[]string{"ProcExec"}, nil, nil},
		`char *v[] = {0}; posix_spawnp(0, n, 0, 0, v, v);`: {[]string{"ProcExec"}, nil, nil},
		`dlopen(n, RTLD_NOW);`:                             {[]string{"File", "ProcExec"}, nil, []string{"File"}},
		`connect(k, 0, 0);`:                                {[]string{"Blocking", "Network"}, nil, nil},
		`send(k, n, 3, 0);`:                                {[]string{"Blocking", "Network"}, nil, nil},
		`time(0);`:                                         {[]string{"TimeRead"}, nil, nil},
		`random();`:                                        {[]string{"RandomRead"}, nil, nil},
		`usleep(3);`:                                       {[]string{"Blocking", "Sleep"}, nil, nil},
		`fprintf(stderr, "%s", n);`:                        {[]string{"Log"}, nil, nil},
		`FILE *o = fopen("x", "w"); fputs(n, o);`:          {[]string{"File"}, []string{"File"}, nil},
		`fputs(n, stdout);`:                                {[]string{"Log"}, nil, nil},
		`char b[9]; fread(b, 1, 9, stdin);`:                {nil, nil, nil},
		`syslog(3, "%s", n);`:                              {[]string{"Log"}, nil, nil},
	} {
		t.Run(body, func(t *testing.T) {
			got := cOpsOf(t, heldfixture.Hold(t, map[string]string{"a.c": head + "void f(const char *n, int k) { " + body + " }\n"}), `op: [Call]`, 0)
			require.NotEmpty(t, got.Rows)
			require.True(t, slices.ContainsFunc(got.Rows, func(o cOp) bool {
				slices.Sort(o.Effect)
				return slices.Equal(o.Effect, want.effect) && slices.Equal(o.Writes, want.writes) && slices.Equal(o.Reads, want.reads)
			}), "%+v", got.Rows)
		})
	}
}

// TestCStandardStreamsWithoutTheirHeader: the names of the standard streams are the C library's, whether or not its header was found.
func TestCStandardStreamsWithoutTheirHeader(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": "#include <event.h>\ntypedef struct _IO_FILE FILE;\nextern int fprintf(FILE *, const char *, ...);\n" +
		"static void f(FILE *o) { fprintf(stderr, \"a\"); fprintf(o, \"b\"); }\nint main(void) { f(LOG); return 0; }\n"})
	require.Len(t, cOpsOf(t, h, `effect: [Log]`, 0).Rows, 1)
	require.Len(t, cOpsOf(t, h, `effect: [File]`, 0).Rows, 1)
}

// TestCStandardStreamOfACallNotRead: a call with an argument that is not read keeps the stream it writes to.
func TestCStandardStreamOfACallNotRead(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": "#include <event.h>\n#include <stdio.h>\n" +
		"struct c { int fd; struct event ev; };\nstatic void g(struct c *x) { fprintf(stderr, \"c %d\", x->fd, event_pending(&x->ev, EV_WRITE, NULL)); }\nint main(void) { struct c x; g(&x); return 0; }\n"})
	require.Len(t, cOpsOf(t, h, `effect: [Log]`, 0).Rows, 1)
	require.Empty(t, cOpsOf(t, h, `effect: [File]`, 0).Rows)
}

// TestCStandardStreamUnderApplesHeaders: a read of stderr is a read of the C library's stderr under Apple's headers too, where
// stdio.h keeps the stream in a variable named __stderrp and stderr is a macro for it: the stream is named as the program
// names it (C11 7.21.1), on every system, so the question of TestGQL_OpVariable has the same answer there.
func TestCStandardStreamUnderApplesHeaders(t *testing.T) {
	t.Setenv("CPATH", repofile.Path(t, "internal/lang/c/testdata/apple-headers"))
	rd := languageReader(t, "c", variableFixtures["c"])
	type op struct {
		Op, Place string
		Field     *struct{ Name, Place string }
	}
	var d struct{ Ops struct{ Rows []op } }
	askGQL(context.Background(), t, rd, newSession(t), `{
		ops(op: [GlobalRead, GlobalWrite, AddrGlobal], tests: true) { rows(first: 100) { op place field { name place } } } }`, &d)
	var got []string
	for _, o := range d.Ops.Rows {
		is := "null"
		if o.Field != nil {
			is = o.Field.Name + " " + o.Field.Place
		}
		got = append(got, fmt.Sprintf("%s %s: %s", o.Op, o.Place, is))
	}
	sort.Strings(got)
	require.Equal(t, []string{
		"AddrGlobal a.c:6: c-family/program.own a.c:3",
		"GlobalRead a.c:7: c.stderr ",
		"GlobalRead a.c:8: c-family/program.total a.c:2",
		"GlobalWrite a.c:3: c-family/program.own a.c:3",
		"GlobalWrite a.c:5: c-family/program.total a.c:2",
	}, got)
}

// TestCLibraryNoneIsTrue: "none" of an effect is complete where every function called is known to have none, and only there.
// Under Apple's headers memset is the compiler's checked form of itself and htons a call of libkern's _OSSwapInt16: both
// known to only compute, so "functions that only compute" is complete there too.
func TestCLibraryNoneIsTrue(t *testing.T) {
	underBoth(t, cLibraryNoneIsTrue)
}

func cLibraryNoneIsTrue(t *testing.T) {
	for name, c := range map[string]struct {
		body     string
		complete bool
		reason   string
	}{
		"functions that only compute":                {`char b[9]; memset(b, 0, 9); return strlen(b) + htons(3) + strcmp(b, "a");`, true, ""},
		"a function nothing is known of":             {`return ext_open("/etc/x");`, false, "ext_open"},
		"a write to a descriptor of whichever kind":  {`return write(3, "a", 1);`, false, "1 call"},
		"a write to standard error":                  {`return fprintf(stderr, "a");`, true, ""},
		"a function of the program with a C library": {`return strlcpy_own("a");`, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := heldfixture.Hold(t, map[string]string{"a.c": "#include <stdio.h>\n#include <string.h>\n#include <unistd.h>\n#include <arpa/inet.h>\nint ext_open(const char *);\n" +
				"static int strlcpy_own(const char *a) { return a[0]; }\nint main(void) { " + c.body + " }\n"})
			for _, effect := range []string{"File", "Network"} {
				got := cOpsOf(t, h, "effect: ["+effect+"]", 0)
				require.Zero(t, got.Total)
				require.Equal(t, c.complete, got.Complete, got.Gaps)
				if !c.complete {
					require.Len(t, got.Gaps, 1)
					require.Equal(t, "no_rule", got.Gaps[0].Kind)
				}
			}
		})
	}
}

// TestCxxLibraryFiles: the file streams, the file system library and std::system.
func TestCxxLibraryFiles(t *testing.T) {
	const head = "#include <cstdlib>\n#include <filesystem>\n#include <fstream>\n#include <iostream>\n#include <string>\n"
	for body, want := range map[string]struct {
		callee, writes, from string
		none                 bool
	}{
		`std::ofstream o(n); o << 1;`:                                                {"c++.std::basic_ofstream.basic_ofstream", "File", "EntryInput n", false},
		`std::ifstream i; i.open(n);`:                                                {"c++.std::basic_ifstream.open", "", "EntryInput n", false},
		`std::ifstream i; std::cout << 1;`:                                           {none: true},
		`std::filesystem::path p = "/data"; p /= n; std::filesystem::remove_all(p);`: {"c++.std::filesystem::remove_all", "File", "EntryInput n; /data", false},
		`std::filesystem::exists(std::filesystem::path("/data") / n);`:               {"c++.std::filesystem::exists", "", "EntryInput n", false},
		`std::string s = "/data/"; s += n; std::ofstream o(s.c_str());`:              {"c++.std::basic_ofstream.basic_ofstream", "File", "/data/", false},
		`std::system((std::string("git ") + n).c_str());`:                            {"c.system", "", "EntryInput n", false},
	} {
		t.Run(body, func(t *testing.T) {
			got := cOpsOf(t, heldfixture.Hold(t, map[string]string{"a.cc": head + "void f(const char *n) { " + body + " }\n"}), `effect: [File, ProcExec]`, 0)
			require.True(t, got.Complete, got.Gaps)
			if want.none {
				require.Zero(t, got.Total)
				return
			}
			require.Equal(t, []string{want.callee}, got.callees())
			require.Equal(t, want.writes, strings.Join(got.Rows[0].Writes, ""))
			for _, from := range strings.Split(want.from, "; ") {
				require.Contains(t, got.Rows[0].from(), from)
			}
		})
	}
}

// TestCBytesWrittenThroughAnUnknownPointerAreNoAddress: a text written behind the start of a buffer is in the buffer, and in no list of
// addresses: where an argument of the program comes from doesn't lead to what some function logs.
func TestCBytesWrittenThroughAnUnknownPointerAreNoAddress(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"a.c": `#include <stdio.h>
struct state { const char *name; long read; } state;
static FILE *check(const char *path) { return fopen(path, "r"); }
static int run(int argc, const char **argv) { return check(argv[1]) != 0; }
static void report(const char *what) {
  char msg[99];
  int len = snprintf(msg, 99, "at %ld: ", state.read);
  snprintf(msg + len, 99 - len, "%s", what);
  puts(msg);
  const char *argv[2] = {"", state.name};
  run(2, argv);
}
int main(int argc, char **argv) { state.name = argv[1]; report("begin"); return 0; }
`})
	got := cOpsOf(t, h, "callee: [\"c.fopen\"], op: [Call]", 0)
	require.Len(t, got.Rows, 1)
	require.Empty(t, got.Rows[0].from())
	require.False(t, got.Rows[0].Origins.Complete) // what a function is given in a list of addresses is not followed in C
}
