package gql_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestOrigins_otherObject: a struct read whole through a pointer, and a field of the copy asked: what was written before into a struct of a
// type that neither holds the one read nor lies in it is no origin. What was written into the struct read, into one that lies in
// it, or by one that it lies in, is.
func TestOrigins_otherObject(t *testing.T) {
	t.Parallel()
	const head = `package m

type conf struct{ Name string }
type group struct{ Tag string }
type as struct {
	Config *conf
	Group  *group
}
type box struct{ in group }
type deep struct{ parts [2]box }
type outer struct{ c conf }

func sink(s string) {}
func Start() { Run(&as{Config: &conf{Name: "own"}, Group: &group{}}, 4) }
`
	for name, tc := range map[string]struct {
		run  string
		want []string
	}{
		"another object": {`a.Group.Tag = "other"
	c := *a.Config
	sink(c.Name)`, []string{"a.go:14"}},
		"another object, the time before in a loop": {`for range n {
		c := *a.Config
		sink(c.Name)
		a.Group.Tag = "other"
	}`, []string{"a.go:14"}},
		"the same object": {`a.Config.Name = "set"
	c := *a.Config
	sink(c.Name)`, []string{"a.go:16"}},
		"one that lies in it": {`b := &box{}
	g := &b.in
	g.Tag = "set"
	c := *b
	sink(c.in.Tag)`, []string{"a.go:18"}},
		"one that lies deep in it": {`d := &deep{}
	g := &d.parts[0].in
	g.Tag = "set"
	c := *d
	sink(c.parts[0].in.Tag)`, []string{"a.go:18"}},
		"by one it lies in": {`o := &outer{}
	p := &o.c
	o.c = conf{Name: "set"}
	c := *p
	sink(c.Name)`, []string{"a.go:18"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := sinkOrigins(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": head + "func Run(a *as, n int) {\n\t" + tc.run + "\n}\n"})
			require.Equal(t, tc.want, got["Run"].Places)
		})
	}
}

// TestReach_otherObject: the same forwards: a text written into one struct does not reach what is read of a struct of another type, of
// the whole of it or of a field that has the same name.
func TestReach_otherObject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		written, read string
		reaches       bool
	}{
		{"a.Group.Tag", "c := *a.Config\n\tsink(c.Name)", false},
		{"a.Group.Name", "c := *a.Config\n\tsink(c.Name)", false},
		{"a.Group.Name", "sink(a.Config.Name)", false},
		{"a.Config.Name", "c := *a.Config\n\tsink(c.Name)", true},
		{"a.Config.Name", "sink(a.Config.Name)", true},
	} {
		rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo 1.22\n", "a.go": fmt.Sprintf(`package m

import "os"

type conf struct{ Name string }
type group struct{ Name, Tag string }
type as struct {
	Config *conf
	Group  *group
}

func sink(s string) { os.Remove(s) }

func Run(a *as, s string) {
	%s = s
	%s
}
`, tc.written, tc.read)})
		var got struct {
			Functions struct {
				Rows []struct {
					Ops struct {
						Rows []struct {
							Parameter struct{ Name string }
							Reach     struct{ Rows []struct{ Place string } }
						}
					}
				}
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ functions(named: "Run") { rows { ops(op: [Param]) { rows { parameter { name } reach { rows { place } } } } } } }`, &got)
		found := false
		for _, p := range got.Functions.Rows[0].Ops.Rows {
			for _, r := range p.Reach.Rows {
				found = found || p.Parameter.Name == "s" && r.Place == "a.go:12"
			}
		}
		require.Equal(t, tc.reaches, found, "%s, then %s", tc.written, tc.read)
	}
}

// TestOrigins_otherObjectInC: where nothing checks what memory an access reaches, two struct types that do not hold each other may still
// be one object, as the members of a union are: what was written by the one is among the origins of what is read by the other.
func TestOrigins_otherObjectInC(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"a.c": `struct one { const char *name; };
struct two { const char *tag; };
union both { struct one a; struct two b; };
struct held { struct one *x; struct two *y; };

void sink(const char *s) { (void)s; }

void run(struct held *h) {
	h->y->tag = "written by the other";
	struct one c = *h->x;
	sink(c.name);
}

int main(void) {
	union both u;
	struct held h = {&u.a, &u.b};
	run(&h);
	return 0;
}
`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops struct {
			Rows []struct {
				Origins struct {
					Rows []struct{ At *struct{ Place string } }
				}
			}
		}
	}
	askHeld(t, h, `{ ops(op: [Call], callee: ["sink"]) { rows { origins(argument: 0) { rows { at { place } } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	var places []string
	for _, o := range got.Ops.Rows[0].Origins.Rows {
		if o.At != nil {
			places = append(places, o.At.Place)
		}
	}
	require.Contains(t, places, "a.c:9")
}
