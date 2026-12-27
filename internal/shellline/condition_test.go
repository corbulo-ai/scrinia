package shellline

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestDecide: by hand, with the event push, the repository own and a head repository that is another one.
func TestDecide(t *testing.T) {
	t.Parallel()
	of := func(name string) (Known, bool) {
		v, is := map[string]Known{"github.event_name": {Text: "push"}, "github.repository": {Text: "own", Named: true}, "github.event.pull_request.head.repo.full_name": {Text: "other", Named: true},
			"github.event.none": {}, "github.fork": {Text: "true", Bool: true}}[name]
		return v, is
	}
	for expr, want := range map[string]Truth{
		"github.event_name == 'push'":                                        True,
		"${{ github.event_name == 'PUSH' }}":                                 True,
		"github.event_name != 'push'":                                        False,
		"!(github.event_name == 'push')":                                     False,
		"github.event.pull_request.head.repo.full_name == github.repository": False,
		"github.event.pull_request.head.repo.full_name != github.repository": True,
		"github.repository == 'a/b'":                                         Undecided,
		"github.actor == 'x'":                                                Undecided,
		"github.actor == 'x' && github.event_name == 'issues'":               False,
		"github.actor == 'x' || github.event_name == 'push'":                 True,
		"github.actor == 'x' || github.event_name == 'issues'":               Undecided,
		"always() && github.event_name == 'issues'":                          False,
		"always()": Undecided,
		"contains(fromJSON('[\"a)\"]')[0].b, 'x') && github.event_name == 'issues'":         False,
		"github.event_name == 'issues' || github.event_name == 'push' && github.event.none": False,
		"(github.event_name == 'issues' || github.event_name == 'push') && github.actor":    Undecided,
		"github.event.none":       False,
		"github.event.none == ''": True,
		"github.run_number > 3 && github.event_name == 'issues'": False,
		"'it''s' == 'it''s'":                     True,
		"github.event.none == github.repository": False,
		"github.event.none != github.repository": True,
		"github.fork == false":                   False,
		"!github.fork":                           False,
		"github.fork == 'true'":                  Undecided,
		"true":                                   True,
		"github.event_name == 'push' )":          Undecided,
		"github.event_name == 'push":             Undecided,
		"":                                       Undecided,
	} {
		assert.Equal(t, want, Decide(expr, of), expr)
	}
}

func TestAsksStatus(t *testing.T) {
	t.Parallel()
	names := []string{"always", "cancelled", "failure"}
	for expr, want := range map[string]bool{"always()": true, "!cancelled() && a": true, "${{ failure() }}": true, "success()": false, "github.always": false, "'always()' == a": false, "a == b": false} {
		assert.Equal(t, want, AsksStatus(expr, names), expr)
	}
}

func TestMentions(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{"A=1": true, "echo $A ${A} ${#A} ${{ env.A }}": false, "export A": true, "BA=1 A_B=2": false, "echo $A; read A": true, "cat x/A/b -A.": false, "x=1;A[1]=2": true, "(A+=(1))": true} {
		assert.Equal(t, want, Mentions(text, "A"), text)
	}
}

func TestArrayWords(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, word string
		want       []string
		known      bool
	}{
		{"f=()\nif x; then\n f=(--pre)\nfi\ng \"${f[@]}\"", "${f[@]}", []string{"--pre"}, true},
		{"f=(a)\nf+=(\"$b/$b\" c)\ng ${#f[@]} ${f[@]}", "${f[@]}", []string{"a", "$b/$b", "c"}, true},
		{"g \"${f[@]}\"", "${f[@]}", nil, false},
		{"f=($(cat x))", "${f[@]}", nil, false},
		{"f=(a); read -a f", "${f[@]}", nil, false},
		{"f=(\"a b\")", "${f[@]}", nil, false},
		{"f=(a)", "$f", nil, false},
		{"echo https://x/f/a.png\nf=(a)", "${f[@]}", []string{"a"}, true},
	} {
		words, known := ArrayWords(c.text, c.word)
		assert.Equal(t, c.known, known, c.text)
		assert.Equal(t, c.want, words, c.text)
	}
}
