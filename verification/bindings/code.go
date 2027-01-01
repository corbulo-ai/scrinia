package bindings

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// errNoFlow is that of a function of which the graph has no steps: its text is not in the index, or was not worked out.
var errNoFlow = errors.New("the graph has no steps of it")

// unknownWord is the error of a word that the graph gives and the table does not have: what it says would be lost.
func unknownWord(list, entry, place string) error {
	return fmt.Errorf("the graph gives %q of %s, and the table has no line for it (%s)", entry, list, place)
}

// Code is what the graph says of the code of one generation, as far as models have asked for it. Each thing is asked once,
// whoever asks first; it is safe for several that make models at one time, each with an Ask of its own.
type Code struct {
	Making     Making
	generation int
	facts      []languageFacts
	mu         sync.Mutex
	functions  map[string]*once[*function]
	names      map[string]named // of the functions that lead to one, by key
	ofObject   map[string]bool  // of names, those that who has an object may run
	callers    map[string]*once[*callersRow]
	leads      map[string]*once[map[string]bool]
	calls      map[string]*once[*callsRow]
	touchers   map[string]*once[*touchers]
	objects    map[string]*once[map[string]*touchers]
	below      map[string]*once[*belowRow]
	unread     *unread                  // what is left out of the answers; nil where nothing is
	methods    map[string]*once[ofType] // of a type
	waiting    map[string]*once[*waitsRow]
	startsAt   map[string]*once[*startsRow]
	belows     map[string]*once[*below]
	declares   map[string]*once[*declaredType]
	meanwhiles map[string]*once[*meanwhile]
	backs      map[string]*once[*back]
	ledBack    map[string]*back                  // of backs, those that are made
	reached    map[string]*once[map[string]bool] // of a function, the calls on a way by which an entry comes to it (waysTo)
}

// Making is how Models makes models where its caller does not wait for all of them.
type Making struct {
	RowTime time.Duration               // the most time the model of one row may take; 0: as long as it takes
	Ready   func(models []*model.Model) // is given the models of a row as soon as they are made, one row at a time; nil: nobody waits for them
}

// once is something that the first who needs it makes; done is closed when it is made.
type once[T any] struct {
	done  chan struct{}
	value T
	err   error
	rests others // what it was taken for whole in
	late  bool   // it was not made, for the time of who asked first was over
}

// touchers are who reads and who writes a state, and whether these are all.
type touchers struct {
	readers, writers []touch
	whole            bool // all writers are known
	all              bool // and all readers
	gaps             []gap
	write            map[string]bool // of a lock, the functions of writers by their keys
}

// ReadCode asks what is the same for every model: the facts of the languages.
func ReadCode(ctx context.Context, ask Ask, generation int) (*Code, error) {
	var data struct {
		Overview struct {
			LanguageProfile []languageFacts `json:"languageProfile"`
		} `json:"overview"`
	}
	if err := read(ctx, ask, "facts", nil, &data); err != nil {
		return nil, err
	}
	return newCode(data.Overview.LanguageProfile, generation), nil
}

func newCode(facts []languageFacts, generation int) *Code {
	return &Code{generation: generation, facts: facts, names: map[string]named{}, ofObject: map[string]bool{}, functions: map[string]*once[*function]{},
		callers: map[string]*once[*callersRow]{}, leads: map[string]*once[map[string]bool]{}, calls: map[string]*once[*callsRow]{}, touchers: map[string]*once[*touchers]{},
		objects: map[string]*once[map[string]*touchers]{}, below: map[string]*once[*belowRow]{}, methods: map[string]*once[ofType]{}, waiting: map[string]*once[*waitsRow]{}, startsAt: map[string]*once[*startsRow]{}, belows: map[string]*once[*below]{}, declares: map[string]*once[*declaredType]{}, meanwhiles: map[string]*once[*meanwhile]{}, backs: map[string]*once[*back]{}, ledBack: map[string]*back{}, reached: map[string]*once[map[string]bool]{}}
}

// made is what is made once under the key; whoever comes later waits for it. What was not made because its time was over is not
// there: the next one makes it.
func made[T any](ctx context.Context, c *Code, of map[string]*once[T], key string, by func(ctx context.Context) (T, error)) (T, error) {
	c.mu.Lock()
	o, there := of[key]
	if !there {
		o = &once[T]{done: make(chan struct{}), err: errors.New(key + ": whoever asked first did not come to an end")}
		of[key] = o
	}
	c.mu.Unlock()
	if !there {
		defer close(o.done)
		o.value, o.err = by(o.rests.in(ctx))
		restsOnOthers(ctx, o.rests.all())
		if o.err != nil && ctx.Err() != nil {
			o.late = true
			c.mu.Lock()
			delete(of, key)
			c.mu.Unlock()
		}
		return o.value, o.err
	}
	select {
	case <-o.done:
		if o.late {
			return made(ctx, c, of, key, by)
		}
		restsOnOthers(ctx, o.rests.all())
		return o.value, o.err
	case <-ctx.Done():
		var none T
		return none, fmt.Errorf("waiting for %s: %w", key, ctx.Err())
	}
}

// one is the row of that function.
func one[T any](rows []T, f named, of func(*T) named) (*T, error) {
	i := slices.IndexFunc(rows, func(r T) bool { return of(&r).key() == f.key() })
	if i < 0 {
		return nil, fmt.Errorf("the graph has no function %s at %s", f.Name, f.Place)
	}
	return &rows[i], nil
}

func (c *Code) function(ctx context.Context, ask Ask, of named) (*function, error) {
	return made(ctx, c, c.functions, of.key(), func(ctx context.Context) (*function, error) {
		var data struct {
			Functions list[functionRow] `json:"functions"`
		}
		if err := read(ctx, ask, "code", of.asked(), &data); err != nil {
			return nil, fmt.Errorf("%s: %w", of.Name, err)
		}
		row, err := one(data.Functions.Rows, of, func(r *functionRow) named { return r.named })
		if err != nil {
			return nil, err
		}
		failed := map[string]bool{}
		if row.Flow != nil && row.begins() {
			if failed, err = c.failures(ctx, ask, of); err != nil {
				return nil, err
			}
		}
		if err := row.targets(); err != nil {
			return nil, err
		}
		empty, err := emptyTexts(ctx, ask, row)
		if err != nil {
			return nil, err
		}
		outer, err := c.outer(ctx, ask, row)
		if err != nil {
			return nil, err
		}
		f, err := build(row, factsOf(c.facts, row.Language), failed, empty, outer)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", of.Name, err)
		}
		return f, nil
	})
}

// targets gives each operation of the flow what it runs.
func (r *functionRow) targets() error {
	if r.Flow == nil {
		return nil
	}
	runs := make(map[string]*target, len(r.Ops.Rows))
	for i := range r.Ops.Rows {
		runs[r.Ops.Rows[i].ID] = &r.Ops.Rows[i].target
	}
	for _, b := range r.Flow.Blocks.Rows {
		for i := range b.Ops {
			of := runs[b.Ops[i].ID]
			if of == nil {
				return fmt.Errorf("%s: its list of operations does not have the one at %s", r.Name, b.Ops[i].Place)
			}
			if err := of.later(b.Ops[i].Place); err != nil {
				return err
			}
			b.Ops[i].target = *of
		}
	}
	return nil
}

// emptyTexts are the constants of the function that are a text without a character. The graph gives such a one no literal, as one that it does not
// know, but finds it by its literal.
func emptyTexts(ctx context.Context, ask Ask, row *functionRow) (map[string]bool, error) {
	out := map[string]bool{}
	if row.Flow == nil || !slices.ContainsFunc(row.Flow.Blocks.Rows, func(b block) bool {
		return slices.ContainsFunc(b.Ops, func(o operation) bool { return o.Op == "Literal" && o.Literal == nil })
	}) {
		return out, nil
	}
	var data struct {
		Ops list[object] `json:"ops"`
	}
	if err := read(ctx, ask, "empty", row.asked(), &data); err != nil {
		return nil, fmt.Errorf("%s: %w", row.Name, err)
	}
	for _, o := range data.Ops.Rows {
		out[o.ID] = true
	}
	return out, nil
}

// failures are the values of the function by which its calls say that they failed, where the code tests them: by their identity.
func (c *Code) failures(ctx context.Context, ask Ask, of named) (map[string]bool, error) {
	var data struct {
		Conditions list[struct {
			Tests []struct {
				ID            string `json:"id"`
				ValueIdentity string `json:"valueIdentity"`
			} `json:"tests"`
		}] `json:"conditions"`
	}
	if err := read(ctx, ask, "failures", of.asked(), &data); err != nil {
		return nil, fmt.Errorf("%s: %w", of.Name, err)
	}
	failed := map[string]bool{}
	for _, r := range data.Conditions.Rows {
		for _, t := range r.Tests {
			failed[t.ValueIdentity] = true
		}
	}
	return failed, nil
}

// begins says whether an operation of the function begins what has to be ended, so that it matters how a call fails.
func (r *functionRow) begins() bool {
	for _, b := range r.Flow.Blocks.Rows {
		for _, o := range b.Ops {
			for _, e := range o.Events {
				if line, _ := Of(Events, e.Kind); line.Acts == model.Opens {
					return true
				}
			}
		}
	}
	return false
}

// entered says whether the graph knows all entries that begin the function: of each kind that it is one of, with their list whole.
func (r *functionRow) entered() bool {
	return r.Entries.Complete && !slices.ContainsFunc(r.Entry, func(kind string) bool {
		return !slices.ContainsFunc(r.Entries.Rows, func(e entry) bool { return e.Kind == kind })
	})
}

func (c *Code) callersOf(ctx context.Context, ask Ask, of named) (*callersRow, error) {
	return made(ctx, c, c.callers, of.key(), func(ctx context.Context) (*callersRow, error) {
		var data struct {
			Functions list[callersRow] `json:"functions"`
		}
		if err := read(ctx, ask, "callers", of.asked(), &data); err != nil {
			return nil, fmt.Errorf("the callers of %s: %w", of.Name, err)
		}
		return one(data.Functions.Rows, of, func(r *callersRow) named { return r.named })
	})
}

// startsOf is what is not known of a function to which the graph knows no way from a start: what starts it, and who runs it
// from each place where it is made a value.
func (c *Code) startsOf(ctx context.Context, ask Ask, of named) ([]model.Open, error) {
	var data struct {
		Ops list[struct {
			ID     string  `json:"id"`
			Place  string  `json:"place"`
			Callee []named `json:"callee"`
		}] `json:"ops"`
	}
	if err := read(ctx, ask, "held", struct {
		Name string `json:"name"`
	}{of.Name}, &data); err != nil {
		return nil, fmt.Errorf("who holds %s: %w", of.Name, err)
	}
	out := []model.Open{noStart.open(model.Callees, of.subject())}
	for _, o := range data.Ops.Rows {
		if slices.ContainsFunc(o.Callee, func(f named) bool { return f.key() == of.key() }) {
			out = append(out, givenOn.open(model.Callees, model.Subject{Type: "Op", ID: o.ID, Name: of.Name, Place: o.Place}))
		}
	}
	return out, nil
}

// anyFunction stands for those that are not known, where the graph does not know all that lead to one.
const anyFunction = ""

// ofObject says of a kind of functions whether who has an object may run one. One that is not known may be such.
func ofObject(kind string) bool {
	line, known := Of(FunctionKinds, kind)
	return !known || line.OfObject
}

// leading are the functions that lead to that one by their calls, and itself; with tests, those of tests too.
func (c *Code) leading(ctx context.Context, ask Ask, of named, tests bool) (map[string]bool, error) {
	return made(ctx, c, c.leads, fmt.Sprint(of.key(), " ", tests), func(ctx context.Context) (map[string]bool, error) {
		var data struct {
			Functions list[leadingRow] `json:"functions"`
		}
		if err := read(ctx, ask, "leading", of.with(tests), &data); err != nil {
			return nil, fmt.Errorf("what leads to %s: %w", of.Name, err)
		}
		row, err := one(data.Functions.Rows, of, func(r *leadingRow) named { return r.named })
		if err != nil {
			return nil, err
		}
		out := map[string]bool{of.key(): true}
		all := row.Callers.Complete
		c.mu.Lock()
		defer c.mu.Unlock()
		c.names[of.key()] = of
		for _, f := range row.Callers.Rows {
			out[f.key()], c.names[f.key()] = true, f.named
			if ofObject(f.Kind) {
				c.ofObject[f.key()] = true
			}
			all = all && (f.Key != "" || f.Place == "")
		}
		out[anyFunction] = !all
		return out, nil
	})
}

// leaving is whether a function that is called may be left on purpose without coming back.
type leaving struct {
	may bool // it raises or ends the program, or it calls one function of the application that may
	any bool // it does not itself, and calls one of several functions, or one that is not known
}

// stops says whether the function has such a way itself: a block that ends so, or a call that does not come back.
func (r *callsRow) stops() bool {
	for _, o := range r.Ops.Rows {
		if o.NoReturn != "" {
			return true
		}
	}
	return r.Exits.Total > 0
}

// leavingOf goes from call to call as long as one function is called, for which of several runs is an open part of its own.
func (c *Code) leavingOf(ctx context.Context, ask Ask, of named) (leaving, error) {
	var out leaving
	seen := map[string]bool{of.key(): true}
	for next := []named{of}; len(next) > 0; next = next[1:] {
		row, err := c.calling(ctx, ask, next[0])
		if err != nil {
			return out, err
		}
		if row.stops() {
			return leaving{may: true}, nil
		}
		out.any = out.any || !row.Ops.Complete || !row.Exits.Complete
		for _, o := range row.Ops.Rows {
			if !o.CalleeComplete || len(o.Callee) != 1 || o.NoReturnOpen != "" {
				out.any = true
				continue
			}
			if to := o.Callee[0]; to.Place != "" && !seen[to.key()] {
				seen[to.key()] = true
				next = append(next, to)
			}
		}
	}
	return out, nil
}

// calling is how the function may be left without coming back, and what it calls.
func (c *Code) calling(ctx context.Context, ask Ask, of named) (*callsRow, error) {
	return made(ctx, c, c.calls, of.key(), func(ctx context.Context) (*callsRow, error) {
		var data struct {
			Functions list[callsRow] `json:"functions"`
		}
		if err := read(ctx, ask, "calls", of.asked(), &data); err != nil {
			return nil, fmt.Errorf("what %s calls: %w", of.Name, err)
		}
		return one(data.Functions.Rows, of, func(r *callsRow) named { return r.named })
	})
}

type touchedRow struct {
	Name    string      `json:"name"`
	Place   string      `json:"place"`
	ID      string      `json:"id"`
	Readers list[touch] `json:"readers"`
	Writers list[touch] `json:"writers"`
	Events  list[touch] `json:"events"`
}

func (r *touchedRow) touchers() *touchers {
	return &touchers{all: r.Events.Complete || r.Writers.Complete && r.Readers.Complete, readers: r.Readers.Rows, writers: slices.Concat(r.Writers.Rows, r.Events.Rows), whole: r.Writers.Complete || r.Events.Complete,
		gaps: slices.Concat(r.Writers.Gaps, r.Events.Gaps)}
}

const syncObject = "SyncObject"

// syncObjects are all locks, channels, groups and others of the application, by their ids, with who acts on them.
func (c *Code) syncObjects(ctx context.Context, ask Ask) (map[string]*touchers, error) {
	return made(ctx, c, c.objects, syncObject, func(ctx context.Context) (map[string]*touchers, error) {
		var data struct {
			SyncObjects list[touchedRow] `json:"syncObjects"`
		}
		if err := read(ctx, ask, "objects", nil, &data); err != nil {
			return nil, err
		}
		out := make(map[string]*touchers, len(data.SyncObjects.Rows))
		for i := range data.SyncObjects.Rows {
			t := data.SyncObjects.Rows[i].touchers()
			t.write = make(map[string]bool, len(t.writers))
			for _, by := range t.writers {
				t.write[by.Owner.key()] = true
			}
			out[data.SyncObjects.Rows[i].ID] = t
		}
		return out, nil
	})
}

// touching are who reads and writes the field, or acts on the object.
func (c *Code) touching(ctx context.Context, ask Ask, of model.Subject) (*touchers, error) {
	if of.Type == syncObject {
		all, err := c.syncObjects(ctx, ask)
		if err != nil {
			return nil, err
		}
		if t := all[of.ID]; t != nil {
			return t, nil
		}
		return nil, fmt.Errorf("the graph has no %s %s at %s", of.Type, of.Name, of.Place)
	}
	if of.Place == "" && of.ID == "" { // the graph does not say which field it is
		return &touchers{gaps: []gap{{Kind: "accessor_set"}}}, nil
	}
	file, _, _ := strings.Cut(of.Place, ":")
	name := of.Name
	operation := "column"
	if of.Type == "Field" {
		operation, name = "field", lastPart(of.Name)
	}
	return made(ctx, c, c.touchers, of.Type+" "+of.ID+" "+name+" "+of.Place, func(ctx context.Context) (*touchers, error) {
		var data struct {
			Fields      list[touchedRow] `json:"fields"`
			StoreFields list[touchedRow] `json:"storeFields"`
		}
		in := struct {
			Name string `json:"name"`
			File string `json:"file,omitempty"`
		}{name, file}
		if err := read(ctx, ask, operation, in, &data); err != nil {
			return nil, fmt.Errorf("who touches %s: %w", of.Name, err)
		}
		for _, r := range slices.Concat(data.Fields.Rows, data.StoreFields.Rows) {
			if of.ID != "" && r.ID == of.ID || of.ID == "" && lastPart(r.Name) == name && r.Place == of.Place {
				return r.touchers(), nil
			}
		}
		return &touchers{gaps: []gap{{Kind: "accessor_set"}}}, nil // that of a library
	})
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

// facts are what the graph says of a language: by the list, the entries that hold in its dialects.
type facts map[string][]string

type languageFacts struct {
	Language            string `json:"language"`
	WholeNumbers        string `json:"wholeNumbers"`
	Nothing             string `json:"nothing"`
	TypeExcludesNothing string `json:"typeExcludesNothing"`
	Truth               string `json:"truth"`
	Failure             string `json:"failure"`
	WithoutResult       string `json:"withoutResult"`
	OperatorRunsCode    string `json:"operatorRunsCode"`
}

// factsOf are those of the language of a function. The rows are called by a part of its name, for the graph puts languages
// that share files in one ("A/B"), alone or with a version after it ("A before 2").
func factsOf(rows []languageFacts, language string) facts {
	out := facts{}
	parts := strings.FieldsFunc(language, func(r rune) bool { return r == '/' })
	for _, l := range rows {
		if !slices.ContainsFunc(parts, func(part string) bool { return l.Language == part || strings.HasPrefix(l.Language, part+" ") }) {
			continue
		}
		out[WholeNumbers] = append(out[WholeNumbers], l.WholeNumbers)
		out[Nothings] = append(out[Nothings], l.Nothing)
		out[TypesAndNothing] = append(out[TypesAndNothing], l.TypeExcludesNothing)
		out[Truths] = append(out[Truths], l.Truth)
		out[FailuresTravel] = append(out[FailuresTravel], l.Failure)
		out[OperatorsRunCode] = append(out[OperatorsRunCode], l.OperatorRunsCode)
		out[WithoutResult] = append(out[WithoutResult], l.WithoutResult)
	}
	return out
}

// all says whether each dialect has one of the entries.
func (f facts) all(list string, follow Follow) bool {
	return len(f[list]) > 0 && !slices.ContainsFunc(f[list], func(e string) bool {
		line, _ := Of(list, e)
		return !slices.Contains(line.Follows, follow)
	})
}
