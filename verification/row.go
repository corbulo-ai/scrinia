// Package verification lists what is to be checked in one indexed application and
// holds what the checks of it have in common.
//
// The map (ReadKinds, ReadKind) is made of kinds: kinds/<name>.json says what a candidate of the kind is and what is asked
// of it, kinds/<name>.graphql is the question that finds the candidates. It gives no verdict and proves nothing.
//
// The checks (the packages below this one) go through the places of a row (ReadRow): proofs/<number>.json says what is
// proved, proofs/<number>.graphql is the question that lists its places, each with a status.
//
// Both are data. The code asks and decides the same way for each; it names no kind, no row, no language, no library and no
// repository, and reads the graph through GraphQL documents alone.
package verification

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Row is a statement that is proved, and the question for its places. The document has one operation, which asks one list a
// page at a time (rows(after: $after)). A field is named by its way from a place: "operands.op.width". A way through a list
// goes to each of its members; one through the rows of a list of the graph ("writers.rows.owner") needs its total, and is
// refused where the document asks fewer rows than that.
type Row struct {
	Number    string   `json:"number"`    // "1.3"
	Statement string   `json:"statement"` // what is to be proved at each place
	Lists     []string `json:"lists"`     // the operation that lists its places
	Ways
	// Merged is the list where several of its rows may be one place (the operations of one function): it is what all of
	// them say together, its functions are those of all of them, and the rows but the first are counted. A row whose
	// identity the graph does not know whole is a place of its own, by its id.
	Merged []string `json:"merged"`
	// Needs are the facts a proof cannot do without: a place where one is missing is a gap.
	Needs []Need `json:"needs"`
	// Conditions are what the statement takes for granted at some places, where the graph does not decide it.
	Conditions []Condition `json:"conditions"`
	// Excluded are the rows of the list that are no places.
	Excluded []Exclusion `json:"excluded"`
	Document string      `json:"-"`

	given given // to every operation
}

// Ways are the fields of a list's row that say where a place is, what makes it one place and which functions it is in.
type Ways struct {
	Place string `json:"place"` // the field that says where a place is
	// PlaceElse is the field that says where a place is whose Place is null.
	PlaceElse string `json:"placeElse"`
	// Line is the field with the line of a place that says none itself (a loop, a switch): Place then gives the file,
	// and its own line where the graph has no Line.
	Line string `json:"line"`
	// Identity are the fields that together make a place one place; none: id.
	Identity []string `json:"identity"`
	// IsFunction says that a place is a function itself. It then has no other Functions.
	IsFunction bool `json:"isFunction"`
	// Functions are the ways to the functions a place is in. None, and no function itself: no status rests on who
	// reaches the place. Each list of the graph on a way needs its complete; a function that may
	// be missing keeps the place from being without impact.
	Functions []string `json:"functions"`
}

// Is is what a Fact says of its field.
type Is string

// What a Fact says of its field.
const (
	IsNull  Is = "null"  // a value of the field is null, or a list on the way to it is empty
	IsEmpty Is = "empty" // the field has no value but null and the empty list
	IsGiven Is = "given" // the field has another value
	IsFalse Is = "false" // a value of the field is false
	IsTrue  Is = "true"  // a value of the field is true
	// IsUnpublished holds everywhere: the graph has no field for the fact, so it names none.
	IsUnpublished Is = "unpublished"
)

// Fact holds at a place where Field is Is.
type Fact struct {
	Field string   `json:"field"`
	Is    Is       `json:"is"`
	Lists []string `json:"lists"` // the lists whose places it is asked of; none: every list
}

// Need is missing where its fact holds.
type Need struct {
	Name string `json:"name"` // what is missing
	Fact
}

// Condition is something the statement rests on where its fact holds.
type Condition struct {
	Text string `json:"text"`
	Fact
}

// Exclusion leaves out the rows where its fact holds. In place of an Is it may have In, which holds where a value of Field
// is one of them, NotIn, which holds where none is, or Only, which holds where there is a value and no other: each a text, a
// number, true, false or null. Or it has NotAs, another field, and holds where the two have no value in common; null is
// none. Where it has a With, that has to hold too. What is left out
// is counted.
type Exclusion struct {
	Reason string `json:"reason"`
	Fact
	In    []any      `json:"in"`
	NotIn []any      `json:"notIn"`
	Only  []any      `json:"only"`
	NotAs string     `json:"notAs"`
	With  *Exclusion `json:"with"`
}

// byValues is whether the exclusion rests on values of its field.
func (x Exclusion) byValues() bool {
	return x.In != nil || x.NotIn != nil || x.Only != nil || x.NotAs != ""
}

// loadRows reads the rows of a directory, in the order of their numbers.
func loadRows(files fs.FS) ([]*Row, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("verification: reading the rows: %w", err)
	}
	rows, documents := map[string]*Row{}, map[string]string{}
	for _, e := range entries {
		text, err := fs.ReadFile(files, e.Name())
		if err != nil {
			return nil, fmt.Errorf("verification: reading the rows: %w", err)
		}
		ext := path.Ext(e.Name())
		number := strings.TrimSuffix(e.Name(), ext)
		switch ext {
		case ".graphql":
			documents[number] = string(text)
		case ".json":
			if rows[number], err = readRow(text); err != nil {
				return nil, fmt.Errorf("verification: %s: %w", e.Name(), err)
			}
		default:
			return nil, fmt.Errorf("verification: %s is no part of a row (<number>.json, <number>.graphql)", e.Name())
		}
	}
	for number, document := range documents {
		if rows[number] == nil {
			return nil, fmt.Errorf("verification: %s.graphql has no %s.json", number, number)
		}
		rows[number].Document = document
	}
	if len(rows) == 0 {
		return nil, errors.New("verification: no rows")
	}
	out, order := make([]*Row, 0, len(rows)), map[*Row][2]int{}
	for number, r := range rows {
		at, err := r.check(number)
		if err != nil {
			return nil, fmt.Errorf("verification: %s.json: %w", number, err)
		}
		out, order[r] = append(out, r), at
	}
	slices.SortFunc(out, func(a, b *Row) int {
		return cmp.Or(cmp.Compare(order[a][0], order[b][0]), cmp.Compare(order[a][1], order[b][1]))
	})
	return out, nil
}

// readRow decodes one row. A member the code does not read is refused: it would say something nobody acts on.
func readRow(text []byte) (*Row, error) {
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	r := &Row{}
	if err := dec.Decode(r); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("there is text after the row")
	}
	return r, nil
}

// check reports what the row of file <number>.json lacks, and gives the two parts of its number.
func (r *Row) check(number string) ([2]int, error) {
	at, err := numberParts(r.Number)
	switch {
	case err != nil:
		return at, err
	case r.Number != number:
		return at, fmt.Errorf("the row says it is %s", r.Number)
	case r.Statement == "":
		return at, errors.New("the row has no statement")
	case r.Document == "" || len(r.Lists) != 1 || r.Lists[0] == "":
		return at, errors.New("a row has a document, and names the one list it asks")
	}
	if err := r.checkWays(); err != nil {
		return at, err
	}
	names := map[string]bool{}
	for _, n := range r.Needs {
		if n.Name == "" {
			return at, fmt.Errorf("the need of %q has no name", n.Field)
		}
		if names[n.Name] {
			return at, fmt.Errorf("the need %q stands twice", n.Name)
		}
		names[n.Name] = true
		if err := n.check(r.Lists); err != nil {
			return at, fmt.Errorf("the need %q: %w", n.Name, err)
		}
	}
	texts := map[string]bool{}
	for _, c := range r.Conditions {
		if c.Text == "" {
			return at, fmt.Errorf("the condition on %q has no text", c.Field)
		}
		if texts[c.Text] {
			return at, fmt.Errorf("the condition %q stands twice", c.Text)
		}
		texts[c.Text] = true
		if err := c.check(r.Lists); err != nil {
			return at, fmt.Errorf("the condition %q: %w", c.Text, err)
		}
	}
	for _, x := range r.Excluded {
		if x.Reason == "" {
			return at, fmt.Errorf("what is excluded by %q has no reason", x.Field)
		}
		if err := x.check(r.Lists); err != nil {
			return at, fmt.Errorf("excluded %q: %w", x.Reason, err)
		}
	}
	return at, nil
}

// checkWays reports what is wrong with the ways of the row.
func (r *Row) checkWays() error {
	if err := areLists(r.Lists, r.Merged); err != nil {
		return fmt.Errorf("merged: %w", err)
	}
	switch {
	case slices.Contains(slices.Concat(r.Identity, r.Functions), ""):
		return errors.New("a field of the identity or the functions has no name")
	case r.IsFunction && len(r.Functions) > 0:
		return errors.New("the row says that a place is a function itself (isFunction), and where its functions are")
	case r.Place == "":
		return errors.New("the row does not say which field is the place")
	case len(r.Merged) > 0 && len(r.Identity) == 0:
		return errors.New("the row merges rows and names no identity they share")
	}
	return nil
}

// check reports what is wrong with a fact of a row with lists.
func (f Fact) check(lists []string) error {
	if (f.Field == "") != (f.Is == IsUnpublished) {
		return errors.New("a fact names its field, and one that is unpublished none")
	}
	if err := areLists(lists, f.Lists); err != nil {
		return err
	}
	switch f.Is {
	case IsNull, IsEmpty, IsGiven, IsFalse, IsTrue, IsUnpublished:
		return nil
	}
	return fmt.Errorf("a field is null, empty, given, false, true or unpublished, not %q", string(f.Is))
}

// check reports what is wrong with what an exclusion rests on: a fact the graph has a field for, or values of one.
func (x Exclusion) check(lists []string) error {
	if x.With != nil {
		if err := x.With.check(lists); err != nil {
			return err
		}
	}
	switch {
	case !x.byValues() && x.Is == IsUnpublished:
		return errors.New("a fact the graph does not publish leaves out no place")
	case !x.byValues():
		return x.Fact.check(lists)
	case x.Field == "" || x.Is != "" || min(len(x.In), 1)+min(len(x.NotIn), 1)+min(len(x.Only), 1)+min(len(x.NotAs), 1) != 1:
		return errors.New("it rests on one thing: a fact, values of a field, or that a field has none of some values")
	}
	for _, v := range slices.Concat(x.In, x.NotIn, x.Only) {
		switch v.(type) {
		case nil, bool, float64, string:
		default:
			return fmt.Errorf("%v is no text, number, true, false or null", v)
		}
	}
	return areLists(lists, x.Lists)
}

// areLists reports a name in some that is no list of the row.
func areLists(lists, some []string) error {
	for _, name := range some {
		if !slices.Contains(lists, name) {
			return fmt.Errorf("the row has no list %q", name)
		}
	}
	return nil
}

// numberParts are the section and the line of a row's number: 1 and 10 of "1.10", which comes after "1.9".
func numberParts(number string) ([2]int, error) {
	section, line, _ := strings.Cut(number, ".")
	s, serr := strconv.Atoi(section)
	l, lerr := strconv.Atoi(line)
	if err := errors.Join(serr, lerr); err != nil {
		return [2]int{}, fmt.Errorf("the number %q is not <section>.<line>: %w", number, err)
	}
	return [2]int{s, l}, nil
}
