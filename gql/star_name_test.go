package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestName_ofAnyOwner: "*.name" and ".name" ask for a method whoever has it. A call on a value whose type is not known has the method's
// name alone for its callee: it was in no list, which said it was complete, and its function was listed as one that does not call it.
func TestName_ofAnyOwner(t *testing.T) {
	for lang, c := range map[string]struct {
		files    map[string]string
		name     string
		unknown  string // the place of the call on a value of no known type; "": it is a gap in this language
		one, two string
	}{
		"ruby": {files: map[string]string{"app.rb": "class Finder\n  def self.find_by(x)\n    x\n  end\nend\n\ndef one(x)\n  x.find_by(1)\nend\n\ndef two\n  Finder.find_by(2)\nend\n\ndef other(x)\n  x.not_find_by(1)\nend\n"},
			name: "find_by", unknown: "app.rb:8", one: "ruby/program.Object#one", two: "ruby/program.Object#two"},
		"python": {files: map[string]string{"app.py": "class Finder:\n    def find_by(self, x):\n        return x\n\ndef one(x):\n    return x.find_by(1)\n\ndef two():\n    return Finder().find_by(2)\n\ndef other(x):\n    return x.not_find_by(1)\n"},
			name: "find_by", unknown: "app.py:6", one: "python/program.app.one", two: "python/program.app.two"},
		"typescript": {files: map[string]string{"package.json": "{}", "app.ts": "class Finder { findBy(x: number) { return x } }\nexport function one(x: any) { return x.findBy(1) }\nexport function two() { return new Finder().findBy(2) }\nexport function other(x: any) { return x.notFindBy(1) }\n"},
			name: "findBy", two: "app.ts.two"},
	} {
		t.Run(lang, func(t *testing.T) {
			hold := heldfixture.Hold
			if lang == "ruby" {
				hold = heldfixture.HoldRuby
			}
			h := hold(t, c.files)
			type list struct {
				Complete bool
				Rows     []struct{ Name, Place string }
			}
			names := func(l list) (names, places []string) {
				for _, r := range l.Rows {
					names, places = append(names, r.Name), append(places, r.Place)
				}
				return names, places
			}
			var bare struct{ Ops, Calls, Not list }
			ask := func(name, more string, v any) {
				askHeld(t, h, `{ ops(callee: ["`+name+`"], op: [Call, OpaqueCall]`+more+`) { complete rows { place } }
					calls: functions(calls: ["`+name+`"]`+more+`) { complete rows { name } } not: functions(notCalls: ["`+name+`"]`+more+`) { complete rows { name } } }`, v)
			}
			ask(c.name, ", match: EndsWith", &bare)
			for _, name := range []string{"*." + c.name, "." + c.name} {
				for _, more := range []string{"", ", match: EndsWith"} {
					var got struct{ Ops, Calls, Not list }
					ask(name, more, &got)
					require.Equal(t, bare, got, name+more) // as the name alone at the end of one
				}
			}
			_, places := names(bare.Ops)
			calling, _ := names(bare.Calls)
			not, _ := names(bare.Not)
			require.Contains(t, calling, c.two)
			if c.unknown == "" {
				require.False(t, bare.Ops.Complete)
				return
			}
			require.Contains(t, places, c.unknown)
			require.Len(t, places, 2)
			require.ElementsMatch(t, []string{c.one, c.two}, calling)
			require.NotContains(t, not, c.one)
		})
	}
}
