package component

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// declaration is a field, by its own name and place, or a variable of the program, by its whole name.
type declaration struct{ name, place string }

// settling is what the graph says of the fields and variables that hold a lock or lead to one: whether each keeps one value
// for as long as others can read it.
type settling struct {
	of map[declaration]settled
	// through are the functions that go to a lock through the declaration.
	through map[declaration]map[string]bool
	asked   []declaration // those met that the graph was not asked for yet
	changed bool          // names were given that would not be given again
}

type settled struct {
	keeps  bool
	known  bool     // no other code than the graph knows may write it
	writes []Write  // that give it its value after the object, or the variable, is there
	in     []string // the functions of these
}

func newSettling() *settling {
	return &settling{of: map[declaration]settled{}, through: map[declaration]map[string]bool{}}
}

// is says whether the declaration, through which the function goes to a lock, keeps its value; for one the graph was not asked
// for that it does, so that all it leads to is met. In a function that also writes it, it does not: a lock may be taken
// through it before the write and given back after.
func (s *settling) is(d declaration, function string) bool {
	if s.through[d] == nil {
		s.through[d] = map[string]bool{}
	}
	before := s.keeps(d)
	s.through[d][function] = true
	after := s.keeps(d)
	s.changed = s.changed || before != after
	if _, ok := s.of[d]; !ok && !slices.Contains(s.asked, d) {
		s.asked = append(s.asked, d)
	}
	return after
}

func (s *settling) keeps(d declaration) bool {
	of, ok := s.of[d]
	return !ok || of.keeps && !slices.ContainsFunc(of.in, func(f string) bool { return s.through[d][f] })
}

// read asks who writes the declarations met, and says whether the names given so far may be others now.
func (s *settling) read(ctx context.Context, r *reader) (bool, error) {
	asked, changed := s.asked, s.changed
	s.asked, s.changed = nil, false
	slices.SortFunc(asked, func(a, b declaration) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.place, b.place)) })
	err := ordered(ctx, r, len(asked), func(i int) string { return asked[i].name },
		func(ctx context.Context, ask Ask, i int) (settled, error) { return readSettled(ctx, ask, asked[i]) },
		func(i int, of settled) { s.of[asked[i]] = of })
	return changed || len(asked) > 0, err
}

func readSettled(ctx context.Context, ask Ask, d declaration) (settled, error) {
	variables := given{Name: d.name, Match: "Exact"}
	if d.place != "" {
		variables = given{Name: d.name, Match: "EndsWith", File: d.place[:max(strings.LastIndex(d.place, ":"), 0)]}
	}
	var data struct {
		Fields list[declared] `json:"fields"`
	}
	if err := read(ctx, ask, "writers", variables, &data); err != nil {
		return settled{}, fmt.Errorf("the declaration %s: %w", d.name, err)
	}
	for _, f := range data.Fields.Rows {
		if d.place == "" || text(f.Place) == d.place {
			return f.settled(), nil
		}
	}
	return settled{}, nil
}

// settled says whether every write to it is an early one. One that cannot be written after its start has no other. A call that
// takes or gives back the lock in it is no write.
func (f *declared) settled() settled {
	if holds(f.ReadOnly) {
		return settled{keeps: true, known: true}
	}
	out := settled{keeps: f.Writers.whole(), known: f.Writers.Complete}
	for _, w := range f.Writers.Rows {
		if slices.ContainsFunc(w.Events, func(e event) bool { return takes(e.Kind) || e.Kind == lockRelease || e.Kind == readRelease }) {
			continue
		}
		i := slices.IndexFunc(earlyWrites, w.is)
		if i < 0 {
			return settled{known: out.known}
		}
		if earlyWrites[i].Making {
			continue
		}
		out.writes = append(out.writes, Write{Place: w.Place, Because: earlyWrites[i].Because})
		out.in = append(out.in, w.Owner.Name)
	}
	return out
}

//go:embed early.json
var earlyFile []byte

// early is a kind of write that comes before others can read what is written, by the facts of the graph that decide it. A
// fact that it leaves out may be any.
type early struct {
	Write       string `json:"write"`       // the operation
	Root        string `json:"root"`        // the operation that gives the object
	Owner       string `json:"owner"`       // the kind of the function
	OwnInstance bool   `json:"ownInstance"` // the object is the one the function is called on
	Making      bool   `json:"making"`      // the object is there for others, and for the function, only after the write
	Because     string `json:"because"`
}

var earlyWrites = func() []early {
	out, err := readEarly(earlyFile)
	if err != nil {
		panic(fmt.Sprintf("early.json: %v", err))
	}
	return out
}()

func readEarly(file []byte) ([]early, error) {
	var out []early
	d := json.NewDecoder(bytes.NewReader(file))
	d.DisallowUnknownFields()
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	for i, e := range out {
		if e.Write == "" || e.Because == "" || e.Root == "" && e.Owner == "" {
			return nil, fmt.Errorf("the entry %d does not say which write, by what, or because of what", i)
		}
	}
	return out, nil
}

// is says whether the write is one of the kind. What is said of the object holds for its own fields only: an object that one
// of them refers to may have been there before.
func (w writer) is(e early) bool {
	if w.Op != e.Write || e.Owner != "" && w.Owner.Kind != e.Owner {
		return false
	}
	if e.Root == "" && !e.OwnInstance {
		return true
	}
	return w.Access != nil && !strings.ContainsAny(w.Access.Path, ".[") &&
		(e.Root == "" || w.Access.Root.Op == e.Root) && (!e.OwnInstance || holds(w.Access.Root.OwnInstance))
}

// takes says whether the event is the taking of a lock.
func takes(event string) bool {
	return slices.Contains([]string{lockAcquire, readAcquire, lockTry, readTry}, event)
}
