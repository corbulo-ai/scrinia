package yaml

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// flat lists the scalars of a tree as path=text, with the source text of each member's site.
func flat(src, at string, n *lang.DataNode) []string {
	switch n.Kind {
	case lang.DataMap, lang.DataList:
		var out []string
		for i, m := range n.Members {
			p := at + "." + m.Key
			if n.Kind == lang.DataList {
				p = fmt.Sprintf("%s[%d]", at, i)
			}
			out = append(out, flat(src, strings.TrimPrefix(p, "."), m)...)
		}
		return out
	case lang.DataNull:
		return []string{at + " null @" + src[n.Site.Start:n.Site.End]}
	}
	return []string{at + "=" + n.Text + " @" + src[n.Site.Start:n.Site.End]}
}

// TestParse checks the trees of the YAML syntax the tools' files use, each answer worked out from the YAML 1.2 rules.
func TestParse(t *testing.T) {
	for _, tt := range []struct {
		name, in string
		want     []string
		err      string
	}{
		{name: "documents, null, quotes and a character of two bytes", in: "a: é \nb: \"x\\ty\"  # note\nc:\n---\nd: 'it''s'\n",
			want: []string{"a=é @a: é", "b=x\ty @b: \"x\\ty\"", "c null @c:", "d=it's @d: 'it''s'"}},
		{name: "a block scalar ends at its first line's end; flow collections", in: "s: |\n  one\n  two\nl: [1, {k: v}]\n",
			want: []string{"s=one\ntwo\n @s: |", "l[0]=1 @1", "l[1].k=v @k: v"}},
		{name: "an alias is the anchored content where it is written; a merge gives what is not stated",
			in:   "base: &b {A: 1, B: 2}\nuse:\n  <<: *b\n  B: 3\nsame: *b\n",
			want: []string{"base.A=1 @A: 1", "base.B=2 @B: 2", "use.B=3 @B: 3", "use.A=1 @A: 1", "same.A=1 @A: 1", "same.B=2 @B: 2"}},
		{name: "an empty file and an empty document state nothing", in: "---\n# only a comment\n"},
		{name: "a key stated twice", in: "a: 1\na: 2\n", err: "line 2: the key a is stated twice in one mapping"},
		{name: "a key that is no scalar", in: "? [a, b]\n: 1\n", err: "line 1: a mapping key that is no scalar"},
		{name: "an alias inside its own anchor", in: "a: &x\n  b: *x\n", err: "line 2: an alias is inside its own anchor"},
		{name: "aliases that multiply", in: "a: &a [1,1,1,1,1,1,1,1]\nb: &b [*a,*a,*a,*a,*a,*a,*a,*a]\nc: &c [*b,*b,*b,*b,*b,*b,*b,*b]\n",
			err: "line 1: the file's aliases expand to more nodes than it has bytes"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			docs, err := Parse([]byte(tt.in))
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			var got []string
			for _, d := range docs {
				got = append(got, flat(tt.in, "", d.Root)...)
			}
			require.Equal(t, tt.want, got)
		})
	}
}

type tree map[string]bool

func (t tree) Exists(p string) bool { return t[p] }

// TestClassify: a Helm chart's template is no YAML until it is rendered; a template directory of no chart, and a
// chart's file with no template action, are YAML.
func TestClassify(t *testing.T) {
	f, err := New()
	require.NoError(t, err)
	charts := tree{"charts/api/Chart.yaml": true}
	for _, tt := range []struct {
		path, in string
		ignored  lang.Ignored
	}{
		{"charts/api/templates/web/deploy.yaml", "a: {{ .Values.a }}\n", lang.IgnoredNotLanguage},
		{"charts/api/templates/plain.yaml", "a: 1\n", lang.NotIgnored},
		{"charts/api/values.yaml", "a: '{{ x }}'\n", lang.NotIgnored},
		{"mail/templates/a.yaml", "a: '{{ x }}'\n", lang.NotIgnored},
	} {
		c, err := f.Classify(tt.path, []byte(tt.in), charts)
		require.NoError(t, err)
		require.Equal(t, tt.ignored, c.Ignored, tt.path)
	}
}

// TestErrorsQuoteNoValue: a failure's message is stored, and a value that is no valid YAML may be a secret: no error
// holds the text of one. Every value below is the marker hush, written so that the parser, or this reader, rejects it.
func TestErrorsQuoteNoValue(t *testing.T) {
	for _, c := range []string{"k: *hush\n", "k: @hush\n", "k: `hush\n", "k: %hush\n", "k: !hush! x\n", "k: hush: 1\n", "k: \"hush\n",
		"k: \"hush\\q\"\n", "k: 'hush\n", "k: {{ hush }}\n", "k: [hush\n", "k: hush\n---\n\tx: 1\n", "k: 1\n<<: hush\n", "k: &hush [*hush]\n"} {
		_, err := Parse([]byte("kind: Secret\n" + c))
		require.Error(t, err, "%q", c)
		require.NotContains(t, err.Error(), "hush", "%q", c)
	}
}
