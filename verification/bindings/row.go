package bindings

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// Identity are the names under which a row says which object of the graph each part of it is.
type Identity struct{ Type, ID, Name, Place, Key, In string }

// Row is a row of an answer of the graph, and the query that gave it.
type Row struct {
	Query     string
	Variables json.RawMessage
	Object    map[string]any
}

// Without is a row that has no model, and why.
type Without struct {
	Row model.Subject `json:"row"`
	Why string        `json:"why"`
}

// Made are the models of rows, and the rows that have none.
type Made struct {
	Models  []*model.Model `json:"models"`
	Without []Without      `json:"without"`
	Failed  []Without      `json:"failed,omitempty"` // no model could be made: an error, not an answer
	// Unfinished are the rows whose model was not made in the time there was (Making.RowTime, or the end of the run).
	Unfinished []Without `json:"unfinished,omitempty"`

	mu     sync.Mutex
	chains map[*model.Model]*chain // of the models that grow
}

// Grow gives the model with what is asked for besides, by the names that it has in model.Open.More and model.Procedure.Before.
// Its procedures and its checks stay where they are. The model that it was is not to be asked again.
func (m *Made) Grow(ctx context.Context, is *model.Model, what []string) (*model.Model, error) {
	m.mu.Lock()
	c := m.chains[is]
	delete(m.chains, is)
	m.mu.Unlock()
	if c == nil {
		return nil, errors.New("it is no model that grows, or it has grown")
	}
	if !c.apart { // it was made with the Ask of its start, and those of one start grow side by side
		var err error
		if c.ask, err = c.many.asker(); err != nil {
			return nil, err
		}
		c.apart = true
	}
	out, err := c.grow(ctx, what)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", strings.Join(what, "; "), err)
	}
	m.mu.Lock()
	m.chains[out] = c
	m.mu.Unlock()
	return out, nil
}

// Why a row has no model.
const (
	noCode      = "it is no code: what holds of it is no question of how a program runs"
	noCheck     = "the graph states nothing of it that can fail"
	onlyTests   = "no impact: only tests run it"
	noSource    = "no impact: it is no code of the application"
	noUse       = "no impact: nothing takes its result, and it does nothing else"
	noCheckSeen = "nothing that can fail is stated of it, but not all of it is known, or not what it calls"
	othersTouch = "who else reads or writes it than those seen here"
	othersRead  = "who else reads it than those seen here"
	otherFields = "which other fields it has than those seen here"
	noOperation = "none of its operations is in the steps of its function"
)

// start is where a model begins: operations, whole functions, or a state with those who touch it.
type start struct {
	key       string
	functions []named
	ops       map[string][]string // of a function, by its key, the operations that a row names
	whole     map[string]bool     // of a function, that a row is of all of it
	state     bool
	from      []model.From
	lacks     []model.Open // what of the rows is not known
}

// Models makes the models of the rows: one for each function or state that a row is of, whatever the query that gave it. Rows
// that begin in one function are one model. Each is made by an asker's Ask of its own; the order is that of the rows. A row of
// which no sound model can be made, or whose code the graph refuses to tell, fails alone: it is in Failed, with the reason.
// begun is told of each model as it is begun, and what it returns how many functions were followed for it. Where grows is so
// each check has a model of its own, which has the functions that the check stands in, and more as Made.Grow is asked for it.
func (c *Code) Models(ctx context.Context, lim *capacity.Limits, rows []Row, of Identity, grows bool, asker func() (Ask, error), begun func(row string) func(functions int)) (*Made, error) {
	by := &many{lim, asker}
	units := make([]capacity.Unit, len(rows))
	for i, r := range rows {
		is, _ := of.of(r.Object)
		units[i].Name = is.Type + " " + is.Name + " " + is.Place
	}
	type found struct {
		starts  []*start
		without []Without
		failed  string
	}
	each, err := together(ctx, by, "what the rows are of", units, func(ctx context.Context, ask Ask, i int) (found, error) {
		s, no, err := c.starts(ctx, ask, rows[i], of)
		if err != nil && ctx.Err() == nil {
			return found{failed: err.Error()}, nil
		}
		return found{starts: s, without: no}, err
	})
	if err != nil {
		return nil, err
	}
	var starts []*start
	out := &Made{chains: map[*model.Model]*chain{}}
	at := map[string]*start{}
	for i, b := range each {
		out.Without = append(out.Without, b.without...)
		if b.failed != "" {
			is, _ := of.of(rows[i].Object)
			out.Failed = append(out.Failed, Without{Row: is, Why: b.failed})
		}
		for _, s := range b.starts {
			if at[s.key] != nil {
				at[s.key].add(s)
				continue
			}
			at[s.key] = s
			starts = append(starts, s)
		}
	}
	units = make([]capacity.Unit, len(starts))
	for i, s := range starts {
		units[i].Name = s.named()
	}
	type made struct {
		chains []*chain
		models []*model.Model
		why    string
		failed string
		late   string // it was not finished, and why
	}
	partly, all := c.Making.Ready != nil, ctx
	if partly { // the end of the run ends the models that are being made, and not what is made of the others
		all = context.WithoutCancel(ctx)
	}
	var ready sync.Mutex
	models, err := together(all, by, "models", units, func(_ context.Context, ask Ask, i int) (is made, err error) {
		ctx := ctx
		if most := c.Making.RowTime; most > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, most)
			defer cancel()
		}
		if partly {
			defer func() {
				switch {
				case err != nil && ctx.Err() != nil:
					is, err = made{late: notFinished(ctx, c.Making.RowTime)}, nil
				case err == nil && len(is.models) > 0:
					ready.Lock()
					defer ready.Unlock()
					c.Making.Ready(is.models)
				}
			}()
			if ctx.Err() != nil {
				return made{}, ctx.Err()
			}
		}
		ended := begun(starts[i].named())
		chains, why, err := c.chains(ctx, by, ask, starts[i], grows)
		functions, models := 0, make([]*model.Model, len(chains))
		for n := 0; n < len(chains) && err == nil; n++ {
			models[n], err = chains[n].grow(ctx, nil)
			functions = max(functions, len(chains[n].parts))
		}
		ended(functions)
		if err != nil && ctx.Err() == nil {
			return made{failed: err.Error()}, nil
		}
		return made{chains: chains, models: models, why: why}, err
	})
	if err != nil {
		return nil, err
	}
	for i, m := range models {
		if len(m.models) == 0 {
			for _, f := range starts[i].from {
				if m.late != "" {
					out.Unfinished = append(out.Unfinished, Without{Row: f.Row[0], Why: m.late})
				} else if m.failed != "" {
					out.Failed = append(out.Failed, Without{Row: f.Row[0], Why: m.failed})
				} else {
					out.Without = append(out.Without, Without{Row: f.Row[0], Why: m.why})
				}
			}
			continue
		}
		out.Models = append(out.Models, m.models...)
		for n, is := range m.models {
			if m.chains[n].grows {
				out.chains[is] = m.chains[n]
			}
		}
	}
	return out, nil
}

// notFinished says why a model was not: its own time was over, or that of the run.
func notFinished(ctx context.Context, most time.Duration) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && most > 0 {
		return fmt.Sprintf("its model takes more than %v", most)
	}
	return "the run was ended before its model was made"
}

// many are those who ask side by side: as many as the capacity allows, each with an Ask of its own.
type many struct {
	lim   *capacity.Limits
	asker func() (Ask, error)
}

// together does the work for each unit, and gives the results in the order of the units. All of them are kept until the last
// is done, so one that takes long holds back none.
func together[T any](ctx context.Context, m *many, what string, units []capacity.Unit, work func(ctx context.Context, ask Ask, i int) (T, error)) ([]T, error) {
	out := make([]T, len(units))
	err := capacity.DAG(ctx, m.lim, capacity.QuestionMemory, what, units, make([][]int, len(units)), nil, func(ctx context.Context, i int, _ capacity.Memory) error {
		ask, err := m.asker()
		if err != nil {
			return fmt.Errorf("%s: %w", units[i].Name, err)
		}
		out[i], err = work(ctx, ask, i)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// each asks about each of the functions before it is needed, so that the answers are there by then. What is wrong with one is
// said where it is needed.
func (m *many) each(ctx context.Context, what string, functions []named, ask func(ctx context.Context, ask Ask, f named) error) error {
	var units []capacity.Unit
	var of []named
	for _, f := range functions {
		if !slices.Contains(of, f) {
			of, units = append(of, f), append(units, capacity.Unit{Name: f.Name})
		}
	}
	if len(of) < 2 {
		return nil
	}
	_, err := together(ctx, m, what, units, func(ctx context.Context, by Ask, i int) (bool, error) {
		err := ask(ctx, by, of[i])
		return err == nil, ctx.Err()
	})
	return err
}

// named is the row that the start came from first, for an error.
func (s *start) named() string {
	r := s.from[0].Row[0]
	return strings.TrimSpace(fmt.Sprintf("the row %s %s at %s", r.Type, r.Name, r.Place))
}

func (s *start) add(more *start) {
	for _, f := range more.functions {
		if !slices.Contains(s.functions, f) {
			s.functions = append(s.functions, f)
		}
		key := f.key()
		for _, o := range more.ops[key] {
			if !slices.Contains(s.ops[key], o) {
				s.ops[key] = append(s.ops[key], o)
			}
		}
		s.whole[key] = s.whole[key] || more.whole[key]
	}
	s.from, s.lacks = append(s.from, more.from...), append(s.lacks, more.lacks...)
}

// starts are where the models of a row begin, by the type of its object.
func (c *Code) starts(ctx context.Context, ask Ask, r Row, of Identity) ([]*start, []Without, error) {
	is, in := of.of(r.Object)
	from := []model.From{{Query: r.Query, Variables: r.Variables, Generation: c.generation, Row: []model.Subject{is}}}
	at := func(function model.Subject, op string) []*start {
		f := functionOf(function)
		s := &start{key: f.key(), functions: []named{f}, ops: map[string][]string{}, whole: map[string]bool{f.key(): op == ""}, from: from}
		if op != "" {
			s.ops[f.key()] = []string{op}
		}
		return []*start{s}
	}
	switch is.Type {
	case "Function":
		return at(is, ""), nil, nil
	case "Op", "Block":
		if in.Name == "" {
			return nil, nil, fmt.Errorf("the row %s at %s does not say which function it is in", is.Type, is.Place)
		}
		return at(in, is.ID), nil, nil
	case "Field", syncObject, "StoreField":
		s, err := c.touched(ctx, ask, is, from)
		return s, nil, err
	case "Type":
		fields, all, err := c.fieldsOf(ctx, ask, is)
		if err != nil {
			return nil, nil, err
		}
		var out []*start
		for _, f := range fields {
			s, err := c.touched(ctx, ask, f, from)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, s...)
		}
		var without []Without
		if !all {
			without = append(without, Without{Row: is, Why: otherFields})
		} else if len(out) == 0 {
			without = append(without, Without{Row: is, Why: "nothing is remembered in it"})
		}
		return out, without, nil
	}
	switch {
	case in.Type == "Function" && in.Name != "":
		return at(in, ""), nil, nil
	case in.Type == "Block": // a condition: what is asked is asked where it is tested
		return at(of.function(r.Object), in.ID), nil, nil
	}
	return nil, []Without{{Row: is, Why: noCode}}, nil
}

// touched is a state with those who read, write or act on it.
func (c *Code) touched(ctx context.Context, ask Ask, is model.Subject, from []model.From) ([]*start, error) {
	t, err := c.touching(ctx, ask, is)
	if err != nil {
		return nil, err
	}
	s := &start{key: is.Type + " " + cmp.Or(is.Name, is.ID) + " " + is.Place, ops: map[string][]string{}, whole: map[string]bool{}, state: true, from: from}
	var ids []string
	for _, o := range slices.Concat(t.writers, t.readers) {
		key := o.Owner.key()
		if !slices.Contains(s.functions, o.Owner) {
			s.functions = append(s.functions, o.Owner)
		}
		if !slices.Contains(s.ops[key], o.ID) {
			s.ops[key] = append(s.ops[key], o.ID)
			ids = append(ids, o.ID)
		}
	}
	if !t.all {
		why := othersTouch
		if t.whole {
			why = othersRead
		}
		o := because{model.WhoChanges, why}.open(model.Places, is)
		for _, g := range t.gaps {
			_, o.Read = whyOf(g)
		}
		s.lacks = append(s.lacks, o)
	}
	if len(ids) == 0 {
		return []*start{s}, nil
	}
	slices.Sort(ids) // two states that the same operations touch, a field and what was put into it, are one
	s.key = "what " + strings.Join(ids, " ") + " touch"
	return []*start{s}, nil
}

func (c *Code) fieldsOf(ctx context.Context, ask Ask, is model.Subject) (out []model.Subject, all bool, err error) {
	var data struct {
		Types list[struct {
			Name   string       `json:"name"`
			Place  string       `json:"place"`
			Fields list[object] `json:"fields"`
		}] `json:"types"`
	}
	file, _, _ := strings.Cut(is.Place, ":")
	if err := read(ctx, ask, "typed", map[string]string{"name": is.Name, "file": file}, &data); err != nil {
		return nil, false, fmt.Errorf("the fields of %s: %w", is.Name, err)
	}
	for _, t := range data.Types.Rows {
		if t.Place != is.Place {
			continue
		}
		all = t.Fields.Complete
		for _, f := range t.Fields.Rows {
			out = append(out, model.Subject{Type: "Field", Name: f.Name, Place: f.Place})
		}
	}
	return out, all, nil
}

// of is the object that a part of a row is, and what it is in.
func (n Identity) of(row map[string]any) (is, in model.Subject) {
	text := func(m map[string]any, name string) string {
		s, _ := m[name].(string)
		return s
	}
	subject := func(m map[string]any) model.Subject {
		return model.Subject{Type: text(m, n.Type), ID: text(m, n.ID), Name: text(m, n.Name), Place: text(m, n.Place), Key: text(m, n.Key)}
	}
	around, _ := row[n.In].(map[string]any)
	return subject(row), subject(around)
}

// function is the function that a part of a row is in.
func (n Identity) function(row map[string]any) model.Subject {
	for row != nil {
		if is, _ := n.of(row); is.Type == "Function" {
			return is
		}
		row, _ = row[n.In].(map[string]any)
	}
	return model.Subject{}
}

// chains are those of a start: one with all its checks, or where they grow one for each check, and one for all that ask what
// should hold; none with the reason where it has no check. Of these those of a check that something never holds grow: one that
// asks every way out needs who else acts on the state from the start. Whether a wait ends depends on all that others do at the same
// time, and the other checks on what one actor does before and after: so the waits have a chain of their own, and one for all of them.
func (c *Code) chains(ctx context.Context, by *many, ask Ask, s *start, grows bool) (out []*chain, without string, err error) {
	first := newChain(c, by, ask)
	why := ""
	type standing struct {
		in    named
		check check
	}
	var checks []standing
	for _, name := range s.functions {
		p, err := first.add(ctx, name)
		if errors.Is(err, errNoFlow) {
			why = cmp.Or(why, notHeld.text)
			s.lacks = append(s.lacks, notHeld.open(model.ACall, name.subject()))
			continue
		}
		if err != nil {
			return nil, "", err
		}
		if no := p.impact(); no != "" {
			why = cmp.Or(why, no)
			continue
		}
		of, no := p.standing(s)
		why = cmp.Or(why, no)
		var starts []model.Open
		if len(of) > 0 && p.row.Reached != nil && !*p.row.Reached { // the graph knows no way to it, which is not that there is none
			if starts, err = c.startsOf(ctx, ask, name); err != nil {
				return nil, "", err
			}
		}
		for _, k := range of {
			k.starts = starts
			checks = append(checks, standing{name, k})
		}
	}
	if len(checks) == 0 {
		if why == "" && len(s.lacks) > 0 {
			why = s.lacks[0].Why
		}
		return nil, cmp.Or(why, "nothing in the application touches it"), nil
	}
	if s.state && slices.ContainsFunc(checks, func(k standing) bool { return k.check.by != "" }) { // what should hold of it is known
		checks = slices.DeleteFunc(checks, func(k standing) bool { return k.check.by == "" })
	}
	ofWait := func(k standing) bool { return k.check.form == model.CheckWaits && k.check.state != model.None }
	var asked, waits *chain
	for _, k := range checks {
		var in *chain
		switch form := k.check.form; {
		case ofWait(k) && waits != nil:
			in = waits
		case ofWait(k):
			in = newChain(c, by, ask)
			waits, in.waits = in, true
		case !grows:
			in = first
		case form == model.CheckAsked && asked != nil:
			in = asked
		default:
			in = newChain(c, by, ask)
			in.grows = form == model.CheckNever || form == model.CheckAsked
			if form == model.CheckAsked {
				asked = in
			}
		}
		if !slices.Contains(out, in) {
			in.rows, out = s.from, append(out, in)
		}
		p, err := in.add(ctx, k.in)
		if err != nil {
			return nil, "", err
		}
		in.stands(p, k.check)
	}
	out[0].lacks = s.lacks
	return out, "", nil
}

// impact is why nothing that goes wrong in the function matters; "" where it may.
func (p *part) impact() string {
	switch {
	case p.row.TestOnly != nil && *p.row.TestOnly:
		return onlyTests
	case p.row.FileClass != "Source" && (p.row.FileClass != "" || p.row.Place == ""):
		return noSource
	}
	return ""
}

// standing are the checks of the function that the start is of: those of the operations that its rows name, or all where a
// row is of the whole function; of a state also those that rest on what is read of it, wherever they stand. An operation
// without one is asked about: somebody has to say what should hold there.
func (p *part) standing(s *start) (of []check, without string) {
	name := p.row.key()
	if s.whole[name] {
		if len(p.function.checks) == 0 {
			if len(p.lacking) > 0 || slices.ContainsFunc(slices.Collect(maps.Values(p.calls)), func(c *call) bool { return !c.whole }) {
				return nil, noCheckSeen
			}
			return nil, noCheck
		}
		return p.function.checks, ""
	}
	var out []check
	why := ""
	for _, id := range s.ops[name] {
		stands, isStep := p.steps[id]
		if !isStep { // a block: what decides where control goes from it stands at its end
			var there bool
			if stands, there = p.endOf(id); !there {
				why = noOperation
				continue
			}
		}
		n := len(out)
		for _, k := range p.function.checks {
			if k.of.ID == id {
				out = append(out, k)
			}
		}
		if len(out) > n {
			continue
		}
		st := p.is.Blocks[stands.block].Steps[stands.step]
		if isStep && !s.state && st.Does == model.Use && !p.used(id) {
			why = noUse
			continue
		}
		out = append(out, check{form: model.CheckAsked, at: stands, truth: model.None, state: st.On})
	}
	if s.state {
		for _, k := range p.function.checks {
			if !slices.Contains(s.ops[name], k.of.ID) && p.readsOneOf(k.values, s.ops[name]) {
				out = append(out, k)
			}
		}
	}
	return out, why
}

// readsOneOf says whether one of the values is computed from what one of these operations reads.
func (f *function) readsOneOf(values []int, operations []string) bool {
	seen := map[int]bool{model.None: true}
	for next := slices.Clone(values); len(next) > 0; next = next[1:] {
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		is := f.is.Values[next[0]]
		if is.By != nil && f.is.Blocks[is.By.Block].Steps[is.By.Step].Does == model.Read && slices.Contains(operations, is.Of.ID) {
			return true
		}
		next = append(next, is.Args...)
	}
	return false
}

// endOf is the last step of the block of that id.
func (f *function) endOf(id string) (at, bool) {
	for i, b := range f.is.Blocks {
		if b.ID == id && len(b.Steps) > 0 {
			return at{i, len(b.Steps) - 1}, true
		}
	}
	return at{}, false
}
