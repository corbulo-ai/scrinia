package dotenv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// TestParse checks the syntax the dotenv loaders read, line by line (hand answers from godotenv's parser rules).
func TestParse(t *testing.T) {
	tests := []struct {
		name, in string
		want     []string // key=text quote commented
		err      string
	}{
		{name: "plain, export, colon, inline comment", in: "A=1\nexport B = two words # note\nC: 3\n\n# lone comment\n",
			want: []string{"A=1 0 false", "B=two words 0 false", "C=3 0 false"}},
		{name: "quotes: single literal, double with escapes over lines", in: "S='a $X'\nD=\"x\\ny\nz\"\nE=after\n",
			want: []string{"S=a $X 1 false", "D=x\ny\nz 2 false", "E=after 0 false"}},
		{name: "a commented assignment documents, a commented sentence does not", in: "# K=v\n# Note: read the docs\n#K2 = w x\n# Set A = 1 to enable\n",
			want: []string{"K=v 0 true", "K2=w x 0 true"}},
		{name: "a name alone is a member with no value; a byte-order mark is no part of the first key",
			in: "\ufeffFOO=BAR\n\nPUBLIC_URL\nexport TOKEN\nAPI = http://h/\n", want: []string{"FOO=BAR 0 false", "PUBLIC_URL bare", "TOKEN bare", "API=http://h/ 0 false"}},
		{name: "an unterminated quote fails with its line", in: "A=1\nB='x\n", err: "line 2: an unterminated ' quote in the value of B"},
		{name: "a line with no assignment fails", in: "A=1\njust words\n", err: "line 2: its text, withheld, is no KEY=VALUE assignment"},
		{name: "a key that is no name fails", in: "1A=x\n", err: "line 1: what it assigns to, withheld, is no variable name"},
		{name: "text after a quoted value fails", in: "A=\"x\" y\n", err: "line 1: text after the quoted value of A"},
		{name: "the lines of a key in PEM form are its value, in a comment too", in: "A=1\nK=-----BEGIN KEY-----\nabc\nd=\n-----END KEY-----\n# C=-----BEGIN KEY-----\n# e=\n# -----END KEY-----\nZ=1\nno name\n",
			err: "line 10: its text, withheld, is no KEY=VALUE assignment"},
		{name: "after a key in PEM form the next line is read", in: "K=-----BEGIN KEY-----\nabc\nd=\n-----END KEY-----\n# C=-----BEGIN KEY-----\n# e=\n# -----END KEY-----\nZ=1\n",
			want: []string{"K=-----BEGIN KEY-----\nabc\nd=\n-----END KEY----- 0 false", "C=-----BEGIN KEY-----\n# e=\n# -----END KEY----- 0 true", "Z=1 0 false"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, _, err := Parse([]byte(tt.in))
			if tt.err != "" {
				require.EqualError(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			var got []string
			for _, m := range root.Members {
				at := strings.TrimPrefix(tt.in[m.Site.Start:], "export ")
				require.True(t, strings.HasPrefix(at, m.Key), "site of %s", m.Key)
				if m.Kind == lang.DataBare {
					got = append(got, m.Key+" bare")
					continue
				}
				require.Equal(t, lang.DataScalar, m.Kind)
				require.True(t, strings.HasSuffix(tt.in[m.Site.Start:m.Site.End], m.Key), "the site of %s ends with it: it does not tell the length of the value", m.Key)
				got = append(got, fmt.Sprintf("%s=%s %d %v", m.Key, m.Text, m.Quote, m.Commented))
			}
			require.Equal(t, tt.want, got)
		})
	}
}

// TestParse_unread: a line that may be the rest of the unquoted value above it is no name: it is unread, with its line, and so is the last of such
// lines, which ends in = as a text in base 64 does. After a quoted or an empty value, a blank line or a comment a line of a name alone is one.
func TestParse_unread(t *testing.T) {
	for _, tt := range []struct {
		name, in     string
		names, lines string
	}{
		{"a wrapped value", "KEY=abc\ndef\nghi==\nNEXT=1\n", "KEY NEXT", "2 3"},
		{"ended by an assignment", "KEY=abc\ndef\nNEXT=1\nEMPTY=\nNAME\n", "KEY NEXT EMPTY NAME", "2"},
		{"no value that runs on", "NAME\nA='x'\nB\nC=1\n\nD\nE=1\n# note\nF\n", "NAME A B C D E F", ""},
		{"a name that is exported", "KEY=abc\nexport TOKEN\n", "KEY TOKEN", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, unread, err := Parse([]byte(tt.in))
			require.NoError(t, err)
			var names, lines []string
			for _, m := range root.Members {
				names = append(names, m.Key)
			}
			for _, s := range unread {
				lines = append(lines, fmt.Sprint(1+strings.Count(tt.in[:s.Start], "\n")))
			}
			require.Equal(t, tt.names, strings.Join(names, " "))
			require.Equal(t, tt.lines, strings.Join(lines, " "))
		})
	}
}

// TestClassify: a file named like an environment file is the format's by its content too. FRRouting's
// tests/topotests/bgp_flowspec/exabgp.env (reduced) is an INI file for ExaBGP: its sections are no dotenv syntax,
// so it is none of the format's (not read, not failed). An environment file, and one with an error before any
// section, stay the format's (Read reports the error).
func TestClassify(t *testing.T) {
	f, err := New()
	require.NoError(t, err)
	for _, tt := range []struct {
		name, in string
		ignored  lang.Ignored
	}{
		{name: "ExaBGP's INI file", in: "[exabgp.api]\nack = false\nsocket = ''\n\n[exabgp.bgp]\nopenwait = 60\n", ignored: lang.IgnoredNotLanguage},
		{name: "a section after comments and assignments", in: "# exabgp\nA = 1\n[exabgp.cache]\nB = 2\n", ignored: lang.IgnoredNotLanguage},
		{name: "an environment file", in: "A=1\nexport B=\"[x]\"\n", ignored: lang.NotIgnored},
		{name: "an error before any section stays the format's", in: "A=1\njust words\n[s]\n", ignored: lang.NotIgnored},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, err := f.Classify("tests/topotests/bgp_flowspec/exabgp.env", []byte(tt.in), nil)
			require.NoError(t, err)
			require.Equal(t, tt.ignored, c.Ignored)
		})
	}
}
