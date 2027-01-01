package gql_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const givenProgram = `package app

type Box struct{ Owner, Name string }

type Store struct{ boxes map[string]Box }

func (s *Store) Get(id string) Box { return s.boxes[id] }

type Object struct{ owner string }

func objectOf(owner string) Object { return Object{owner: owner} }

func allowed(user string, o Object) bool { return user == o.owner }

func open(user string) bool { return user != "" }

func about(s *Store, user, id string) string {
	b := s.Get(id) // given
	if !allowed(user, objectOf(b.Owner)) {
		return ""
	}
	return b.Name
}

func late(s *Store, user, id string) string {
	b := s.Get(id) // other
	if !open(user) {
		return ""
	}
	return b.Name
}

func early(s *Store, user, id string) string {
	if !open(user) {
		return ""
	}
	return s.Get(id).Name // before
}
`

// TestThen_givenToIt: of the reads that run before a check, those the check is about, whose value it is given, stand after those it has
// nothing to do with: the first ask whether one may see what was read, the others read what nobody had asked about yet.
func TestThen_givenToIt(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "a.go": givenProgram})
	var got struct {
		Ops struct {
			Then []struct {
				Key  string
				Rows []struct {
					Place, Reached string
					GivenToIt      *bool
				}
			}
		}
	}
	askHeld(t, h, `{ ops(callee: ["Store.Get"], op: [Call]) { then(callee: ["allowed", "open"], claim: SomePath, assume: [CallsReturn]) { key rows(first: 10) { place reached givenToIt } } } }`, &got)
	line := func(mark string) string {
		for i, l := range strings.Split(givenProgram, "\n") {
			if strings.HasSuffix(l, "// "+mark) {
				return "a.go:" + string(rune('0'+(i+1)/10)) + string(rune('0'+(i+1)%10))
			}
		}
		return ""
	}
	groups := map[string][]string{}
	for _, g := range got.Ops.Then {
		for _, r := range g.Rows {
			said := "unknown"
			if r.GivenToIt != nil {
				said = map[bool]string{true: "given", false: "not given"}[*r.GivenToIt]
			}
			groups[g.Key] = append(groups[g.Key], r.Place+" "+said)
		}
	}
	require.Equal(t, map[string][]string{"Holds": {line("other") + " not given", line("given") + " given"}, "Refuted": {line("before") + " unknown"}}, groups)
}

const sharedProgram = `package app

type Store struct{ names map[string]string }

func (s *Store) Get(id string) string { return s.names[id] }

func allowed(user string) bool { return user != "" }

func each(xs []string, run func(string)) {
	for _, x := range xs {
		run(x)
	}
}

func handler(user string) {
	each([]string{"a"}, func(string) { _ = allowed(user) })
}

func other(s *Store, id string) string {
	name := s.Get(id)
	each([]string{"a"}, func(string) {})
	return name
}

func late(s *Store, user, id string) string {
	name := s.Get(id)
	each([]string{"a"}, func(string) {})
	if !allowed(user) {
		return ""
	}
	return name
}

func never(s *Store, id string) string {
	return s.Get(id)
}
`

// TestThen_intoPassed: code that runs whatever it is given leads from each caller into what the others pass: other never checks, and
// comes to the check of handler. Asked to go past such a call, a row with a check of its own holds, and the one without is not known.
func TestThen_intoPassed(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "a.go": sharedProgram})
	ask := func(into string) map[string][]string {
		var got struct {
			Ops struct {
				Then []struct {
					Key  string
					Rows []struct{ Name string }
				}
			}
		}
		askHeld(t, h, `{ ops(callee: ["Store.Get"], op: [Call]) { then(callee: ["allowed"], claim: SomePath, assume: [CallsReturn]`+into+`) { key rows(first: 10) { name } } } }`, &got)
		groups := map[string][]string{}
		for _, g := range got.Ops.Then {
			for _, r := range g.Rows {
				groups[g.Key] = append(groups[g.Key], r.Name[strings.LastIndex(r.Name, ".")+1:])
			}
		}
		for _, names := range groups {
			slices.Sort(names)
		}
		return groups
	}
	require.Equal(t, map[string][]string{"Holds": {"late", "other"}, "Refuted": {"never"}}, ask(""))
	require.Equal(t, map[string][]string{"Holds": {"late"}, "Unresolved": {"other"}, "Refuted": {"never"}}, ask(", intoPassed: false"))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, _ := gql.Run(context.Background(), gql.Config{Reader: h.Reader, Session: sess},
		`{ ops(callee: ["Store.Get"]) { then(callee: ["allowed"], claim: EveryPath, intoPassed: false) { key } } }`, gql.JSON)
	require.Contains(t, out, "intoPassed: false is for claim SomePath")
}

const twoResultsProgram = `package app

type Box struct{ Owner, Name string }

func (b Box) Of() string { return b.Owner }

type Owned interface{ Of() string }

type Store struct{ boxes map[string]Box }

func (s *Store) Find(id string) (Box, error) { return s.boxes[id], nil }

func permitted(user string, o Owned) bool { return user == o.Of() }

func about(s *Store, user, id string) string {
	b, err := s.Find(id)
	if err != nil || !permitted(user, b) {
		return ""
	}
	return b.Name
}

func apart(s *Store, mine Box, user, id string) string {
	b, err := s.Find(id)
	if err != nil || !permitted(user, mine) {
		return ""
	}
	return b.Name
}
`

// TestThen_givenToItOfTwoResults: a call that gives several results goes nowhere itself: what it read is in what takes each of them.
func TestThen_givenToItOfTwoResults(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "a.go": twoResultsProgram})
	var got struct {
		Ops struct {
			Then []struct {
				Key  string
				Rows []struct {
					Name      string
					GivenToIt *bool
				}
			}
		}
	}
	askHeld(t, h, `{ ops(callee: ["Store.Find"], op: [Call]) { then(callee: ["permitted"], claim: SomePath, assume: [CallsReturn]) { key rows(first: 10) { name givenToIt } } } }`, &got)
	require.Len(t, got.Ops.Then, 1)
	given := map[string]bool{}
	for _, r := range got.Ops.Then[0].Rows {
		require.NotNil(t, r.GivenToIt, r.Name)
		given[r.Name[strings.LastIndex(r.Name, ".")+1:]] = *r.GivenToIt
	}
	require.Equal(t, map[string]bool{"about": true, "apart": false}, given)
}

// TestThen_intoPassedLambda: where calling a function that was passed is a call of an interface's method, as in Java, it is gone past
// too; the one implementation of an interface is not, be it a lambda.
func TestThen_intoPassedLambda(t *testing.T) {
	rd := languageReader(t, "java", map[string]string{"src/main/java/m/Service.java": `package m;

interface Task { void run(); }

interface Gate { void pass(String user); }

class Service {
    private final Gate gate = user -> allowed(user);

    static boolean allowed(String user) { return !user.isEmpty(); }

    String get(String id) { return id; }

    void each(Task task) { task.run(); }

    void handler(String user) { each(() -> allowed(user)); }

    String other(String id) {
        String name = get(id);
        each(() -> {});
        return name;
    }

    String late(String user, String id) {
        String name = get(id);
        each(() -> {});
        allowed(user);
        return name;
    }

    String gated(String user, String id) {
        String name = get(id);
        gate.pass(user);
        return name;
    }
}
`})
	ask := func(into string) map[string][]string {
		var got struct {
			Ops struct {
				Then []struct {
					Key  string
					Rows []struct{ Name string }
				}
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ ops(callee: ["Service.get"], op: [Call]) { then(callee: ["Service.allowed"], claim: SomePath, assume: [CallsReturn]`+into+`) { key rows(first: 10) { name } } } }`, &got)
		groups := map[string][]string{}
		for _, g := range got.Ops.Then {
			for _, r := range g.Rows {
				groups[g.Key] = append(groups[g.Key], r.Name[strings.LastIndex(r.Name, ".")+1:])
			}
			slices.Sort(groups[g.Key])
		}
		return groups
	}
	require.Equal(t, map[string][]string{"Holds": {"gated", "late", "other"}}, ask(""))
	require.Equal(t, map[string][]string{"Holds": {"gated", "late"}, "Unresolved": {"other"}}, ask(", intoPassed: false"))
}

// TestThen_firstLineSaysWhatIsNotKnown: the rows that hold would else be read as the whole.
func TestThen_firstLineSaysWhatIsNotKnown(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "a.go": sharedProgram})
	first := func(into string) string {
		out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: newSession(t)},
			`{ ops(callee: ["Store.Get"], op: [Call]) { total then(callee: ["allowed"], claim: SomePath, assume: [CallsReturn]`+into+`) { key count rows { place } } } }`, gql.Text)
		require.NoError(t, err)
		line, _, _ := strings.Cut(out, "\n")
		return line
	}
	require.Contains(t, first(", intoPassed: false"), `then: NOT KNOWN for 1 of 3, which is no "no"; `+"`rows { gaps }`"+` under Unresolved says why; where that is a function that was passed, ask that one row with intoPassed: true`)
	require.NotContains(t, first(""), "NOT KNOWN")
}
