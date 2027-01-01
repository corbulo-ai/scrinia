package textcalls

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPatternIgnoresCase: a pattern says that case does not count in front of its text or behind a literal, and nowhere else.
func TestPatternIgnoresCase(t *testing.T) {
	for text, want := range map[string]bool{"(?i)^/a": true, "^(?i)/a": true, "(?si)a": true, "(?i:a)": true, "(?-i)a": false, "(?s-i)a": false, "^/a": false, "(?:i)": false, "(?P<i>a)": false, "(?=i)": false, "a(?": false} {
		require.Equal(t, want, PatternIgnoresCase(text, false), text)
	}
	for text, want := range map[string]bool{"/^a/i": true, "/^a/gi": true, "/^a/": false, "/i/": false, "/a/g": false, "/(?i)a/": true, "//c/d/mx": false} {
		require.Equal(t, want, PatternIgnoresCase(text, true), text)
	}
}

// TestIgnoresCase: a flag is read as its language means it: 2 is IGNORECASE in Python and Java and EXTENDED in Ruby.
func TestIgnoresCase(t *testing.T) {
	for _, c := range []struct {
		language, flags string
		want            bool
	}{
		{"Java", "2", true}, {"Java", "8", false}, {"Java", "10", true}, {"Python", "2", true}, {"Python", "re.IGNORECASE", true}, {"Python", "re.I", true}, {"Python", "re.MULTILINE", false},
		{"Ruby", "1", true}, {"Ruby", "2", false}, {"Ruby", "5", true}, {"JavaScript", "i", true}, {"JavaScript", "gi", true}, {"JavaScript", "g", false}, {"JavaScript", "", false},
		{"Java", "java.util.regex.Pattern.CASE_INSENSITIVE", true}, {"JavaScript", "insensitive", false},
	} {
		require.Equal(t, c.want, IgnoresCase(c.language, c.flags), "%s %q", c.language, c.flags)
	}
}

// TestOf: an overload is found without its parameter types, a method known by its name alone is marked so, and no call is both a
// comparison and a change.
func TestOf(t *testing.T) {
	c, ok := Of([]string{"java:java.lang.String.startsWith(java.lang.String,int)"})
	require.True(t, ok)
	require.Equal(t, Prefix, c.Compares.How)
	require.False(t, c.ByName)
	c, ok = OfMethod("Ruby", "casecmp?")
	require.True(t, ok)
	require.True(t, c.ByName)
	require.Equal(t, Ignored, c.Compares.Case)
	for _, unknown := range []string{"get", "replace", "find"} {
		_, ok = OfMethod("Python", unknown)
		require.False(t, ok, "%s may be anything's", unknown)
	}
	_, ok = Of([]string{"strings.NewReader"})
	require.False(t, ok)
	for name, c := range calls {
		require.NotEqual(t, c.Compares == nil, c.Changes == nil, name)
	}
}
