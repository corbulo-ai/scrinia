package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/repofile"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// field is what the schema says of a field.
type field struct {
	Name        string
	Description string
	Type        kind
}

type kind struct {
	Kind, Name string
	OfType     *kind
}

func (k kind) named() string {
	for k.OfType != nil {
		k = *k.OfType
	}
	return k.Name
}

// fieldsOf are the fields of each type of the schema.
func fieldsOf(t *testing.T, h *heldfixture.Held) map[string]map[string]field {
	t.Helper()
	sess, err := gql.OpenSession("")
	ok(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: sess, Request: &gql.Request{}},
		`{ __schema { types { name fields { name description type { kind name ofType { kind name ofType { kind name ofType { kind name } } } } } } } }`, gql.JSON)
	ok(t, err)
	var data struct {
		Data struct {
			Schema struct {
				Types []struct {
					Name   string
					Fields []field
				}
			} `json:"__schema"`
		}
	}
	ok(t, json.Unmarshal([]byte(out), &data))
	types := map[string]map[string]field{}
	for _, is := range data.Data.Schema.Types {
		types[is.Name] = map[string]field{}
		for _, f := range is.Fields {
			types[is.Name][f.Name] = f
		}
	}
	return types
}

// means are the fields that the graph may leave without a value and that no model has a word for, by the end of the path in the
// document, with the reason why no check becomes more certain by it. Of two ends that fit the longer one counts.
var means = map[string]string{
	// Names for a reader.
	"place":           "a place is read by people; an object is found by its key, and one without a place is outside the repository, as the schema says",
	"at":              "it says to a reader where the graph stopped; that it stopped, the gap says by being there",
	"read":            "it says to a reader what to look at; that something is not known, the gap says by being there",
	"parameter.name":  "null for an unnamed one, says the schema",
	"events.why":      "it says to a reader why the object is not known; that it is not, the object says",
	"owner.stableKey": "no function is found without it, so no model is made; where this is all that changes, the owner was asked for already",
	// What null means.
	"flow.edges.rows.to": "null where it leaves the function, says the schema",
	"rows.tryRegion":     "null where no region of the function catches what the block raises: the schema names no other reason",
	"async":              "null without a body, says the schema: one with steps has a body",
	"ops.noReturn":       "null where the call returns, or where noReturnOpen says why that is not known, says the schema; without both, a way on is there beside the failure",
	"callbacksOpen":      "null where all are known, says the schema; it is asked for the rules of a document, and there it is a gap (TestProveModels_rules): in a check of a state the function that is called says itself where it runs what it was given",
	"onlyOtherModules":   "null where more may be missing than what a module that imports this one adds, says the schema: the gap then counts as it stands",
	"ops.runsAs":         "null for a call that sends no message, or where runsAsOpen says why that is not known, says the schema",
	"reached":            "what starts the function is open only where this is false",
	"testOnly":           "a row is left out only where this is true",
	// Asked for the rules of a document alone.
	"leadingToAny.functions.rows.kind": "one that is not known counts as a method that a library may run (TestOfObject)",
	// What the model then says by leaving a value out.
	"ops.arguments":                 "a call that is not followed is named with what it is passed, and nothing rests on that: a sink says itself that its value is not known",
	"ops.arguments.op":              "as for ops.arguments",
	"ops.operands.role":             "what the operation works on is then not known, which each check of it says",
	"ops.parameter.position":        "the value of the parameter is then not known, which is said where something asks for it",
	"ops.local":                     "a read of a variable without a name has a value that is not known; one that is given a value and has no name cannot be read",
	"ops.valueIdentity":             "two values are then not known to be one: each is what its own step finds, and a check of one learns nothing from a test of the other",
	"ops.type":                      "a value without a type is one of a kind that is not known: nothing is computed with it",
	"ops.arrayLength":               "how many elements the array has is then a number that is not known, as with any other collection",
	"ops.iterSource":                "the key that a loop gives is then one of which nothing is known: neither that it is a number nor that it is below the length",
	"ops.field":                     "a read of a field that is not known gives a value that may be anything; a write says that it is not known what it changes",
	"ops.captures.local":            "the variable is then none that both functions have, and the identity of each read of it says that another function may have given it a value",
	"ops.captures.mode":             "as for ops.captures.local",
	"captures.definitions.complete": "as for ops.captures.local, where nothing asks for the variable",
	"ops.runsAsOpen":                "the call is then not followed, which its open part says",
	// Who writes a variable that a function made here shares.
	"inside.owner.ops.complete":            "the variable is then read from its state: the function that is made there says in its own operations what it writes, and where the model does not have it, it is one of the others that may change the variable",
	"inside.owner.ops.rows.local":          "as for inside.owner.ops.complete",
	"inside.owner.ops.rows.captures.local": "as for inside.owner.ops.complete",
	// What was open before.
	"entries.complete":                      "who else calls the function was said before, where the call that registers it is not followed",
	"field.fields.complete":                 "of a field that is not found nobody is known who writes it: others may change it, as it said before",
	"field.readOnly":                        "it is then not known that nothing changes the field after its object is made: whatever changes a field may change it, as every other one",
	"leadingToAny.functions.rows.stableKey": "then not all that lead to the function are known, and that counts only for a call below which not all is known either",
	"languageProfile.failure":               "whether a failure undoes what was written is said where a function of the chain goes on after one: else nobody sees what was undone",
	"languageProfile.operatorRunsCode":      "asked only for the entry that says no: without one an operator may run code, as with the others",
	"languageProfile.typeExcludesNothing":   "asked only for the entry that says always: without one a value may be nothing, as with the others",
}

var why = regexp.MustCompile(`(?i)^why .* not known`)

// lists says whether the field says that a list is whole.
func lists(path string) bool {
	return strings.HasSuffix(path, ".complete") || strings.HasSuffix(path, ".calleeComplete")
}

// unknown gives an object of an answer the value of the field that says that the graph does not know: none, or of a list that not
// all is in it, which is then half of it where that is asked.
func (f field) unknown(of map[string]any, fields map[string]field, half bool) (is bool) {
	switch {
	case f.Name == "complete":
		whole := of[f.Name] == true
		of[f.Name] = false
		if rows, listed := of["rows"].([]any); listed && half && whole {
			of["rows"], of["total"] = rows[:len(rows)/2], len(rows)/2
		}
	case f.Name == "calleeComplete":
		of[f.Name] = false
		if callees, listed := of["callee"].([]any); listed && half {
			of["callee"] = callees[:(len(callees)+1)/2] // a function that the code names stays
		}
	case f.Type.Kind == "NON_NULL":
		return false
	case why.MatchString(f.Description): // the field that it is said of has then no value
		if of[f.Name] = "OutsideCode"; fields[strings.TrimSuffix(f.Name, "Open")].Name != "" {
			of[strings.TrimSuffix(f.Name, "Open")] = nil
		}
	default:
		of[f.Name] = nil
	}
	return true
}

// fieldsIn gives each field of an answer with the object that has it. The names of an answer are those of the schema: the document
// gives none another name.
func fieldsIn(types map[string]map[string]field, name, path string, value any, with func(path string, f field, fields map[string]field, of map[string]any)) {
	switch value := value.(type) {
	case []any:
		for _, v := range value {
			fieldsIn(types, name, path, v, with)
		}
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			f, at := types[name][key], strings.TrimSuffix(path, ".children")+"."+key
			fieldsIn(types, f.Type.named(), at, value[key], with)
			with(at, f, types[name], value)
		}
	}
}

// graphOf answers for one program, for each pass with one field changed.
type graphOf struct {
	*heldfixture.Held
	types   map[string]map[string]field
	roles   *gql.CallRoleTable
	plain   map[string]bool // the operations that the table says cannot fail
	mu      sync.Mutex
	wrong   []string
	answers map[string]*told
	paths   map[string]bool
}

// told is an answer of the graph, read once for all passes.
type told struct {
	text   []byte
	mu     sync.Mutex // whoever takes a field out puts it back
	answer map[string]any
	at     map[string][]stands // by the path of a field, where it stands
}

type stands struct {
	field
	fields map[string]field
	of     map[string]any
}

// pass is one making of the models.
type pass struct {
	change string // the field that is changed, "" for none
	half   bool
	rows   map[string]bool // of these rows (rowOf), nil for all
	asks   map[string]bool // the questions asked, noted where it is not nil
}

func (g *graphOf) reads(text, operation string) (*told, error) {
	read := json.NewDecoder(strings.NewReader(text))
	read.UseNumber()
	a := &told{text: []byte(text), at: map[string][]stands{}}
	if err := read.Decode(&a.answer); err != nil {
		return nil, err
	}
	fieldsIn(g.types, "Query", operation, a.answer["data"], func(path string, f field, fields map[string]field, of map[string]any) {
		a.at[path] = append(a.at[path], stands{f, fields, of})
	})
	return a, nil
}

// without is the answer with the field changed wherever it stands, as it is where it does not.
func (a *told) without(change string, half bool) ([]byte, error) {
	at := a.at[change]
	if len(at) == 0 {
		return a.text, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range at {
		before := maps.Clone(s.of)
		s.unknown(s.of, s.fields, half)
		defer func() {
			clear(s.of)
			maps.Copy(s.of, before)
		}()
	}
	return json.Marshal(a.answer)
}

// notes notes what an answer says when nothing is changed: its fields that may be unknown, and ways to fail that the table denies.
func (g *graphOf) notes(a *told) {
	for path, at := range a.at {
		for _, s := range at {
			if ways, _ := s.of["mayPanic"].([]any); s.Name == "mayPanic" && len(ways) > 0 && g.plain[fmt.Sprint(s.of["op"])] {
				g.wrong = append(g.wrong, fmt.Sprint(s.of["op"], " ", s.of["place"]))
			}
			if !g.paths[path] && s.unknown(maps.Clone(s.of), s.fields, false) {
				g.paths[path] = true
			}
		}
	}
}

func (g *graphOf) ask(sess *gql.Session, is pass) verification.Ask {
	return withRoles(func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
		key := operation + string(variables)
		g.mu.Lock()
		a := g.answers[key]
		g.mu.Unlock()
		if a == nil {
			out, err := gql.Run(ctx, gql.Config{Reader: g.Reader, CallRoles: g.roles, Session: sess,
				Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
			if err != nil {
				return []byte(out), err
			}
			if a, err = g.reads(out, operation); err != nil {
				return nil, err
			}
			g.mu.Lock()
			g.answers[key] = a
			g.mu.Unlock()
		}
		if operation == "" {
			return ofRows(a.text, is.rows)
		}
		g.mu.Lock()
		if is.asks != nil {
			is.asks[key] = true
		}
		if is.change == "" && is.rows == nil {
			g.notes(a)
		}
		g.mu.Unlock()
		return a.without(is.change, is.half)
	})
}

// rowOf names a row by what every object of an answer says of itself.
func rowOf(row map[string]any) string {
	return fmt.Sprint(row[gql.IdentityType], " ", row[gql.IdentityName], " ", cmp.Or(row[gql.IdentityPlace], any("")))
}

// ofRows is the answer to a document of lists with these of their rows, all for nil.
func ofRows(text []byte, rows map[string]bool) ([]byte, error) {
	if rows == nil {
		return text, nil
	}
	var answer struct {
		Data map[string]struct {
			Total    int              `json:"total"`
			Complete bool             `json:"complete"`
			Rows     []map[string]any `json:"rows"`
		} `json:"data"`
	}
	if err := json.Unmarshal(text, &answer); err != nil {
		return nil, err
	}
	for name, list := range answer.Data {
		list.Rows = slices.DeleteFunc(list.Rows, func(row map[string]any) bool { return !rows[rowOf(row)] })
		list.Total = len(list.Rows)
		answer.Data[name] = list
	}
	return json.Marshal(answer)
}

func (g *graphOf) models(ctx context.Context, is pass) (*made, error) {
	lim, err := capacity.Effective(int64(1)<<30, 1)
	if err != nil {
		return nil, err
	}
	return makeModels(ctx, lim, func(string) (verification.Ask, error) {
		sess, err := gql.OpenSession("")
		return g.ask(sess, is), err
	}, 1, `{ functions { total complete rows(first: 1000) { name place } } fields { total complete rows(first: 1000) { name place } }
		types { total complete rows(first: 1000) { name place } } syncObjects { total complete rows(first: 1000) { id place } } }`, fixedNow)
}

// passed is what the models of a pass say of the rows.
type passed struct {
	rows   map[string]*saying
	failed []bindings.Without
	err    error
}

// each makes the models of each pass. A pass computes and waits for nothing: there are as many at once as there are processors.
func (g *graphOf) each(t *testing.T, passes []pass) []passed {
	t.Helper()
	lim, err := capacity.Effective(int64(1)<<30, runtime.GOMAXPROCS(0))
	ok(t, err)
	units := make([]capacity.Unit, len(passes))
	for i, is := range passes {
		units[i].Name = is.change
	}
	out := make([]passed, len(passes))
	ok(t, capacity.Ordered(t.Context(), lim, capacity.QuestionMemory, "passes of a program", units, nil, func(ctx context.Context, i int) (passed, error) {
		m, err := g.models(ctx, passes[i])
		if err != nil {
			return passed{err: err}, ctx.Err()
		}
		return passed{rows: sayings(m), failed: m.Failed}, nil
	}, func(i int, is passed) error {
		out[i] = is
		return nil
	}))
	return out
}

// group are the rows that models have together, and the questions that these are made of.
type group struct{ rows, asks map[string]bool }

// groups are the rows of the program so that each group has its models alone: they are the same as with all rows. What changes no answer
// that a group is made of changes none of its models.
func (g *graphOf) groups(t *testing.T, all *made, first map[string]*saying) []*group {
	t.Helper()
	of := map[string]*group{}
	for _, at := range g.answers[""].at {
		for _, s := range at {
			if s.of[gql.IdentityType] != nil {
				of[rowOf(s.of)] = &group{rows: map[string]bool{rowOf(s.of): true}, asks: map[string]bool{}}
			}
		}
	}
	for _, m := range all.Models {
		to := of[named(m.From[0].Row[0])]
		for _, f := range m.From {
			for row := range of[named(f.Row[0])].rows {
				to.rows[row], of[row] = true, to
			}
		}
	}
	for row := range first {
		if of[row] == nil {
			t.Errorf("%s has models and is in no group: nothing would be asked of it", row)
		}
	}
	var out []*group
	for _, row := range slices.Sorted(maps.Keys(of)) {
		one := of[row]
		if slices.Contains(out, one) {
			continue
		}
		out = append(out, one)
		m, err := g.models(t.Context(), pass{rows: one.rows, asks: one.asks})
		ok(t, err)
		alone := sayings(m)
		for row := range one.rows {
			if !reflect.DeepEqual(alone[row], first[row]) {
				t.Errorf("%s alone has other models than with all rows", row)
			}
		}
	}
	return out
}

var numbered = regexp.MustCompile(`\bv\d+:|\b[fsv]\d+|\?\d+`)

// saying is what the models of a row say: what they do not know, how often, the places of their checks, and all of their lines.
type saying struct {
	open   map[string]int
	checks map[string]bool
	runs   map[string]map[string]bool // of each call the functions that it runs; "" for one that is not known, or not followed
	lines  []string
	no     string // that the row needs no model
	whole  bool   // the row is a function: each check in it is one of the row, whatever it rests on
}

func named(row codemodel.Subject) string { return row.Type + " " + row.Name + " " + row.Place }

// unnumbered keeps lines without their numbers: most are the same in every pass.
var unnumbered sync.Map

func sayings(m *made) map[string]*saying {
	out := map[string]*saying{}
	of := func(row codemodel.Subject) *saying {
		key := named(row)
		if out[key] == nil {
			out[key] = &saying{open: map[string]int{}, checks: map[string]bool{}, runs: map[string]map[string]bool{}}
		}
		return out[key]
	}
	for _, is := range m.Models {
		s := of(is.From[0].Row[0])
		s.whole = is.From[0].Row[0].Type == "Function"
		_, text, _ := strings.Cut(is.Text(), "\ncheck ") // before that stand its rows
		for _, line := range strings.Split(text, "\n") {
			without, there := unnumbered.Load(line)
			if !there {
				without = numbered.ReplaceAllString(line, "?")
				unnumbered.Store(line, without)
			}
			s.lines = append(s.lines, without.(string))
		}
		slices.Sort(s.lines)
		for _, o := range is.Open {
			s.open[o.Why+", "+o.About[0].Name+" "+o.About[0].Place]++
		}
		for _, p := range is.Procedures {
			for _, b := range p.Blocks {
				for _, st := range b.Steps {
					if st.On != codemodel.None && !is.State[st.On].One && !is.State[st.On].Run && st.Object == codemodel.None {
						s.open["whose it is"]++
					}
					for _, r := range st.Runs {
						to := ""
						if r.Procedure != codemodel.None {
							to = is.Procedures[r.Procedure].Of.Name
						}
						if s.runs[st.Of.ID] == nil {
							s.runs[st.Of.ID] = map[string]bool{}
						}
						s.runs[st.Of.ID][to] = true
						for _, v := range r.Passes {
							if v == codemodel.None {
								s.open["what is passed"]++
							}
						}
					}
				}
			}
		}
		for _, k := range is.Checks {
			at := k.At[len(k.At)-1] // those before it are where a value enters
			s.checks[is.Procedures[at.Procedure].Blocks[at.Block].Steps[at.Step].Of.Place] = true
		}
	}
	for _, w := range m.Without {
		if of(w.Row).open[w.Why]++; strings.HasPrefix(w.Why, "no impact") || strings.HasPrefix(w.Why, "the graph states nothing") {
			of(w.Row).no = w.Why
		}
	}
	for _, w := range m.Failed {
		of(w.Row).open["no model: "+w.Why]++
	}
	return out
}

// than says of a row what it does not know now and knew before, "" for nothing; a line that is another one without a word of
// that; and what is wrong. Of a function all checks are there where no list was cut.
func (s *saying) than(before *saying, cut bool) (says, silent, wrong string) {
	for _, what := range slices.Sorted(maps.Keys(s.open)) {
		if s.open[what] > before.open[what] && what != s.no {
			says = what
			break
		}
	}
	for at := range before.checks {
		if !s.checks[at] && (says == "" || s.no != "" || s.whole && !cut) {
			wrong = fmt.Sprintf("the check at %s is lost, and the row says %q", at, says+s.no)
		}
	}
	for call, ran := range before.runs {
		now, there := s.runs[call]
		for to := range ran {
			if to != "" && there && !now[to] && !now[""] {
				wrong = fmt.Sprintf("the call %s runs %s no more, and says nothing of another", call, to)
			}
		}
	}
	if says == "" {
		for _, line := range before.lines {
			if !slices.Contains(s.lines, line) {
				silent = "no more: " + strings.TrimSpace(line)
			}
		}
	}
	return says, silent, wrong
}

// TestModel_unknown: what the graph does not know it says by a field without a value or by a list that is not complete. Whatever
// field of the document of the bindings gets such a value, in all answers of a program: the models say more that they do not know, or none
// is made, and no check is lost without that. For a field of which that is not so, means has the reason why it does no harm. Each field is
// changed alone; the models are made again of the rows that an answer with it is for, for the others are asked nothing else than before.
func TestModel_unknown(t *testing.T) {
	engine(t)
	t.Setenv("CPATH", repofile.Path(t, "cmd/regulus/testdata/sysinclude"))
	roles := testRoles(t)
	plain := map[string]bool{}
	for _, b := range bindings.Table() {
		plain[b.Entry] = plain[b.Entry] || b.Plain
	}
	var mu sync.Mutex
	says, quiet := map[string]string{}, map[string]string{}
	t.Run("programs", func(t *testing.T) {
		for _, path := range heldfixture.Glob(t, repofile.Path(t, "cmd/regulus/testdata/models"), "*.txtar") {
			t.Run(heldfixture.Name(path), func(t *testing.T) {
				t.Parallel()
				language := heldfixture.Name(path)
				if language == "java" {
					language = "" // not read as Java yet, so it has no rows: there a parameter that is not known is left out without a word
				}
				h := hold(t, language, heldfixture.Read(t, path).Files)
				g := &graphOf{Held: h, types: fieldsOf(t, h), roles: roles, plain: plain, answers: map[string]*told{}, paths: map[string]bool{}}
				m, err := g.models(t.Context(), pass{})
				ok(t, err)
				if len(g.wrong) > 0 {
					t.Errorf("the table says that these cannot fail, and the graph that they can: %q", g.wrong)
				}
				first := sayings(m)
				groups := g.groups(t, m, first)
				var passes []pass
				for _, change := range slices.Sorted(maps.Keys(g.paths)) {
					rows := map[string]bool{}
					for _, one := range groups {
						for key := range one.asks {
							if len(g.answers[key].at[change]) > 0 {
								maps.Copy(rows, one.rows)
								break
							}
						}
					}
					if !slices.ContainsFunc(slices.Collect(maps.Keys(rows)), func(row string) bool { return first[row] != nil }) {
						t.Errorf("%s stands in no answer that a row with models is made of: nothing would be asked without it", change)
					}
					passes = append(passes, pass{change: change, rows: rows})
					if lists(change) {
						passes = append(passes, pass{change: change, half: true, rows: rows})
					}
				}
				outcomes := g.each(t, passes)
				for i, is := range passes {
					change, half, rows := is.change, is.half, is.rows
					t.Run(fmt.Sprint(change, " half ", half), func(t *testing.T) {
						now, failed, err := outcomes[i].rows, outcomes[i].failed, outcomes[i].err
						said, silent := "", ""
						if err != nil {
							said = err.Error()
						} else {
							for _, f := range failed {
								if strings.Contains(f.Why, "nothing says what runs") {
									t.Errorf("%s %s: %s", f.Row.Name, f.Row.Place, f.Why)
								}
							}
							for row, before := range first {
								if !rows[row] {
									continue
								}
								if now[row] == nil {
									t.Errorf("%s is gone", row)
									continue
								}
								more, without, wrong := now[row].than(before, half)
								if wrong != "" {
									t.Errorf("%s: %s", row, wrong)
								}
								if said = max(said, more); without != "" {
									silent = row + ": " + without
								}
							}
						}
						mu.Lock()
						defer mu.Unlock()
						says[change] = max(says[change], said)
						quiet[change] = max(quiet[change], silent)
					})
				}
			})
		}
	})
	used := map[string]bool{}
	for _, path := range slices.Sorted(maps.Keys(says)) {
		if says[path] != "" && quiet[path] == "" {
			continue
		}
		end := ""
		for e := range means {
			if strings.HasSuffix("."+path, "."+e) && len(e) > len(end) {
				end = e
			}
		}
		if used[end] = true; end == "" {
			t.Errorf("%s: a model says no more of what it does not know (%s), and nothing says why that does no harm", path, quiet[path])
		}
	}
	for end := range means {
		if !used[end] {
			t.Errorf("%s: nothing needs the reason any more", end)
		}
	}
}
