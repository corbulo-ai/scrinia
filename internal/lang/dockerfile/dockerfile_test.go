package dockerfile

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// flat prints a tree's leaves: their path, text, and " literal" for a value no reference is read in.
func flat(n *lang.DataNode, at string) []string {
	switch n.Kind {
	case lang.DataScalar:
		s := at + "=" + n.Text
		if n.Quote == lang.QuoteSingle {
			s += " literal"
		}
		return []string{s}
	case lang.DataBare:
		return []string{at}
	}
	var out []string
	for i, m := range n.Members {
		k := m.Key
		if n.Kind == lang.DataList {
			k = fmt.Sprint(i)
		}
		out = append(out, flat(m, strings.TrimPrefix(at+"."+k, "."))...)
	}
	return out
}

// TestParse checks the syntax against BuildKit's reader (frontend/dockerfile/parser and shell), worked out by hand.
func TestParse(t *testing.T) {
	const from = "FROM a\n"
	for _, tt := range []struct {
		name, in string
		want     []string // below the only stage, "stages.0.", when the file starts with from
		err      string
	}{
		{name: "quotes and escapes are decoded", in: from + `ENV A="x y" B=z\ w C='q"r' D="a\nb\"c"`,
			want: []string{"ENV.0.A=x y", "ENV.0.B=z w", `ENV.0.C=q"r`, `ENV.0.D=a\nb"c`}},
		{name: "the form of one key takes the rest of the line", in: from + "env A  b = c  \n", want: []string{"ENV.0.A=b = c"}},
		{name: "a dollar that is text", in: from + `ENV A='$x' B=\$x C="$x \$y" D=a\\$x E=5$`,
			want: []string{"ENV.0.A=$x literal", "ENV.0.B=$x literal", `ENV.0.C=$x \$y`, `ENV.0.D=a\\$x`, "ENV.0.E=5$ literal"}},
		{name: "a reference inside a default", in: from + "ENV A=${x:-${y}}z\n", want: []string{"ENV.0.A=${x:-${y}}z"}},
		{name: "continued lines, over a comment and an empty line, with CRLF", in: "FROM a\r\nENV A=1 \\\r\n# c\r\n\r\n  B=2\r\nARG C\r\n",
			want: []string{"ENV.0.A=1", "ENV.0.B=2", "ARG.0.C"}},
		{name: "an escaped escape continues nothing", in: from + "ENV A=x\\\\\nENV B=1\n", want: []string{`ENV.0.A=x\`, "ENV.1.B=1"}},
		{name: "arguments, with and without a default", in: from + "ARG A B=1\n", want: []string{"ARG.0.A", "ARG.0.B=1"}},
		{name: "here-documents are passed over", in: from + "RUN cat <<A <<-\"B\" > f\nENV X=1\nA\n\tENV X=2\n\tB\nRUN cat <<<x\nENV Y=1\n", want: []string{"RUN.0.words.0=cat literal", "RUN.0.into.0=f literal", "RUN.0.prints=f literal", "RUN.1.words.0=cat literal", "ENV.0.Y=1"}},
		{name: "a trigger of another build is passed over", in: from + "ONBUILD ENV A=1\n", want: nil},
		{name: "the last command counts, and only the words of its list are words", in: from + "CMD [\"a\"]\nCMD [\"b c\", \"$X\"]\nENTRYPOINT ['b']\n",
			want: []string{"CMD.0=b c literal", "CMD.1=$X literal", "ENTRYPOINT=['b'] literal"}},
		{name: "a relative directory is below the one before", in: from + "WORKDIR /a/\nWORKDIR b\nWORKDIR $C\nWORKDIR 'd e'\nUSER app\n",
			want: []string{"WORKDIR=$C/d e", "USER=app"}},
		{name: "a check with its options, and none", in: from + "HEALTHCHECK --retries=3 CMD curl x || exit 1\nEXPOSE 80 $P\n",
			want: []string{"HEALTHCHECK.retries=3 literal", "HEALTHCHECK.test=curl x || exit 1 literal", "EXPOSE.0=80", "EXPOSE.1=$P"}},
		{name: "the commands of a step, each with its directory", in: from + "WORKDIR /a\nRUN --mount=type=cache,target=/c X=1 go build -o /b/ \\\n  ./$P && cd c && \"ls\"\nRUN [\"go\", \"$X\"]\n",
			want: []string{"WORKDIR=/a", "RUN.0.dir=/a literal", "RUN.0.words.0=go literal", "RUN.0.words.1=build literal", "RUN.0.words.2=-o literal",
				"RUN.0.words.3=/b/ literal", "RUN.0.words.4=./$P", "RUN.0.sets.0=X=1 literal", "RUN.1.dir=/a/c literal", "RUN.1.words.0=ls literal",
				"RUN.2.dir=/a literal", "RUN.2.words.0=go literal", "RUN.2.words.1=$X literal"}},
		{name: "a step of another shell", in: from + "SHELL [\"cmd\"]\nRUN dir\n", want: []string{"RUN.0.perhaps=true literal"}},
		{name: "a step whose commands a here-document holds", in: from + "RUN <<E\nmake\nE\n", want: []string{"RUN.0.perhaps=true literal"}},
		{name: "a command that runs or not", in: from + "RUN a || b\n", want: []string{"RUN.0.words.0=a literal", "RUN.1.words.0=b literal", "RUN.1.perhaps=true literal"}},
		{name: "a command a substitution runs", in: from + "RUN a \\\n $(b c)\n", want: []string{"RUN.0.words.0=b literal", "RUN.0.words.1=c literal", "RUN.0.perhaps=true literal",
			"RUN.1.words.0=a literal", "RUN.1.words.1=$(b c)"}},
		{name: "what the build brings, and where to", in: from + "WORKDIR /a\nCOPY --link --from=Build /b/x y.go c/\nADD [\"d e\", \"/f\"]\nCOPY . .\nCOPY $P /g\nWORKDIR $D\nCOPY h i\n",
			want: []string{"WORKDIR=$D", "COPY.0.source=/b/x literal", "COPY.0.to=/a/c/ literal", "COPY.0.from=Build literal",
				"COPY.1.source=y.go literal", "COPY.1.to=/a/c/ literal", "COPY.1.from=Build literal", "COPY.2.source=d e literal", "COPY.2.to=/f literal",
				"COPY.3.source=. literal", "COPY.3.to=/a/ literal", "COPY.4.source=$P", "COPY.4.to=/g literal", "COPY.5.source=h literal", "COPY.5.to=i"}},
		{name: "no check", in: from + "HEALTHCHECK CMD a\nHEALTHCHECK none\n", want: []string{"HEALTHCHECK=NONE literal"}},
		{name: "a check that is no command", in: from + "HEALTHCHECK hush\n", err: "line 2: HEALTHCHECK takes options and CMD with a command, or NONE"},
		{name: "an unterminated quote", in: from + "\nENV A='hush\n", err: "line 3: an unterminated quote"},
		{name: "an unterminated reference", in: from + "ENV A=${hush\n", err: "line 2: an unterminated ${"},
		{name: "an unterminated here-document", in: from + "RUN <<EOF\nhush\n", err: "line 2: an unterminated here-document"},
		{name: "ENV with no value", in: from + "ENV hush\n", err: "line 2: ENV states a name with no value"},
		{name: "ENV mixing its forms", in: from + "ENV A=1 hush\n", err: "line 2: ENV mixes KEY=VALUE with a word that is none"},
		{name: "a line that is no instruction", in: from + "hush hush\n", err: "line 2: a line that starts with no instruction"},
		{name: "a stage instruction before a stage", in: "ENV A=hush\n", err: "line 1: an instruction before the first FROM"},
		{name: "FROM with stray words", in: "FROM a b\n", err: "line 1: FROM takes an image, or an image AS a name"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, err := Parse([]byte(tt.in))
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			var got []string
			for _, l := range flat(root, "") {
				if l != "stages.0.FROM=a" {
					got = append(got, strings.TrimPrefix(l, "stages.0."))
				}
			}
			require.Equal(t, tt.want, got)
		})
	}
}

// TestParse_escapeDirective: a file for Windows may name the backtick the escape; a backslash is then text.
func TestParse_escapeDirective(t *testing.T) {
	root, err := Parse([]byte("# syntax=docker/dockerfile:1\n# escape=`\n\nFROM --platform=$P a AS Base\nENV A=C:\\x `\n  B=1\n"))
	require.NoError(t, err)
	require.Equal(t, []string{"stages.base.FROM=a", `stages.base.ENV.0.A=C:\x`, "stages.base.ENV.0.B=1"}, flat(root, ""))
}

// TestParse_stageOfAStage: a stage that starts from another of the file starts in the directory that one ends in.
func TestParse_stageOfAStage(t *testing.T) {
	root, err := Parse([]byte("FROM a AS Base\nWORKDIR /b\nFROM base\nCOPY c d\nFROM z\nCOPY c d\n"))
	require.NoError(t, err)
	require.Equal(t, []string{"stages.base.FROM=a", "stages.base.WORKDIR=/b", "stages.1.FROM=base", "stages.1.COPY.0.source=c literal",
		"stages.1.COPY.0.to=/b/d literal", "stages.2.FROM=z", "stages.2.COPY.0.source=c literal", "stages.2.COPY.0.to=d"}, flat(root, ""))
}

// TestClaims: the names the build tools and their users give build files, and the neighbours that are none.
func TestClaims(t *testing.T) {
	f, err := New()
	require.NoError(t, err)
	for p, want := range map[string]bool{"Dockerfile": true, "a/Dockerfile.dev": true, "a/api.Dockerfile": true, "a/api.dockerfile": true,
		"dockerfile": true, "Containerfile": true, ".github/Dockerfile-release": true, "Dockerfile.dockerignore": false, "Dockerfile.j2": false, "Dockerfiles": false, "a/dockerfile.py": false} {
		require.Equal(t, want, f.Claims(p), p)
	}
}

// TestClassify: a file named after a build file that holds none is not the format's; the build file itself always is.
func TestClassify(t *testing.T) {
	f, err := New()
	require.NoError(t, err)
	for _, tt := range []struct {
		path, in string
		ignored  lang.Ignored
	}{
		{"Dockerfile.nanorc", "## Syntax highlighting\nsyntax \"Dockerfile\"\n", lang.IgnoredNotLanguage},
		{"Dockerfile.dev", "# escape=`\n\n# dev\nfrom a\nhush\n", lang.NotIgnored},
		{"Dockerfile", "syntax\n", lang.NotIgnored},
	} {
		c, err := f.Classify(tt.path, []byte(tt.in), nil)
		require.NoError(t, err)
		require.Equal(t, tt.ignored, c.Ignored, tt.path)
	}
}
