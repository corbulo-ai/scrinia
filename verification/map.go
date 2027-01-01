package verification

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// RowMap is what the graph says of the places of one row: each with a status, which says whether it is to be verified.
type RowMap struct {
	Number    string
	Statement string
	Lists     []List // the row's one list
	// Merged is how many rows of the list are of a place an earlier one is, where the row merges them.
	Merged int
	Counts Counts
	Places []Place
	// Refused is for who reads the row to say: a fact that is refused and has to be read is an error.
	Refused Refusals
	ids     [][]string // of each of Places, the graph's ids of the rows it is made of
}

// Place is one place of a row and its status.
type Place struct {
	Place     string
	Functions []string
	Lists     []string // the lists that hold it

	Verdict
}

// Counts are the places of a row by status. ToVerify, Gaps, NoImpact and Excluded together are all of them.
type Counts struct {
	Places   int
	ToVerify int
	Gaps     []Count // by the first of the row's needs that is missing
	NoImpact []Count // by reason
	Excluded []Count // by reason
}

// Count is how many places have Name.
type Count struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// proofFiles are the questions of the checks: a row for each statement that is proved, whose places the proof goes
// through. The map is made of the kinds.
//
//go:embed proofs
var proofFiles embed.FS

// filesDocument asks what each file is.
//
//go:embed files.graphql
var filesDocument string

// ReadRow reads the places of one row of the application asker's Ask answers of. asker is given the row's number.
func ReadRow(ctx context.Context, lim *capacity.Limits, number string, asker func(row string) (Ask, error)) (*RowMap, error) {
	files, err := fs.Sub(proofFiles, "proofs")
	if err != nil {
		return nil, fmt.Errorf("verification: the rows: %w", err)
	}
	rows, err := loadRows(files)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(rows, func(r *Row) bool { return r.Number == number })
	if i < 0 {
		return nil, fmt.Errorf("verification: there is no row %q", number)
	}
	return readRowMap(ctx, lim, rows[i], asker)
}

func readRowMap(ctx context.Context, lim *capacity.Limits, r *Row, asker func(row string) (Ask, error)) (*RowMap, error) {
	read, err := atOnce(ctx, lim, "row", []string{r.Number}, asker, func(ctx context.Context, _ int, ask Ask) (*RowMap, error) {
		return r.mapOf(ctx, ask)
	})
	if err != nil {
		return nil, err
	}
	return read[0], nil
}

// atOnce reads the parts of a map, each a what of a name, each through an Ask of its own from asker, as many at once as the
// run's width allows. out is in the order of names, whatever the width.
func atOnce[T any](ctx context.Context, lim *capacity.Limits, what string, names []string, asker func(name string) (Ask, error),
	read func(ctx context.Context, i int, ask Ask) (T, error)) (out []T, err error) {
	out = make([]T, len(names))
	if err := atOnceEach(ctx, lim, what, names, asker, read, func(i int, one T) error { out[i] = one; return nil }); err != nil {
		return nil, err
	}
	return out, nil
}

// atOnceEach is atOnce that gives each result to ready, in the order of names, as soon as it and those before it are there.
func atOnceEach[T any](ctx context.Context, lim *capacity.Limits, what string, names []string, asker func(name string) (Ask, error),
	read func(ctx context.Context, i int, ask Ask) (T, error), ready func(i int, one T) error) error {
	units := make([]capacity.Unit, len(names))
	for i, name := range names {
		units[i] = capacity.Unit{Name: name}
	}
	return capacity.Ordered(ctx, lim, capacity.QuestionMemory, "verification map", units, nil,
		func(ctx context.Context, i int) (T, error) {
			ask, err := asker(names[i])
			if err == nil {
				var one T
				if one, err = read(ctx, i, ask); err == nil {
					return one, nil
				}
			}
			var none T
			return none, fmt.Errorf("%s %s: %w", what, names[i], err)
		}, ready)
}

// mapOf asks the row's list and gives each place its status.
func (r *Row) mapOf(ctx context.Context, ask Ask) (*RowMap, error) {
	out := &RowMap{Number: r.Number, Statement: r.Statement}
	s := newPlaces(r)
	name := r.Lists[0]
	list, err := r.readList(ctx, ask, name, func(p map[string]any) error { return s.add(name, p) })
	if err != nil {
		return nil, err
	}
	out.Lists, out.Refused = []List{list}, list.refused
	for _, p := range s.order {
		out.Places = append(out.Places, Place{Place: p.place, Functions: p.functions, Lists: r.Lists, Verdict: r.verdict(p.said)})
		out.ids = append(out.ids, p.ids)
		out.Merged += p.merged
	}
	if out.Counts, err = r.count(out.Places); err != nil {
		return nil, err
	}
	if err := out.balance(list.Total); err != nil {
		return nil, err
	}
	return out, nil
}

// count counts the places by status: every need, condition and reason the row can give, also where it is none.
func (r *Row) count(places []Place) (Counts, error) {
	out := Counts{Places: len(places)}
	for _, n := range r.Needs {
		out.Gaps = append(out.Gaps, Count{Name: n.Name})
	}
	for _, reason := range functionReasons {
		out.NoImpact = append(out.NoImpact, Count{Name: reason})
	}
	for _, x := range r.Excluded {
		if !slices.ContainsFunc(out.Excluded, func(c Count) bool { return c.Name == x.Reason }) {
			out.Excluded = append(out.Excluded, Count{Name: x.Reason})
		}
	}
	for _, p := range places {
		var err error
		switch p.Status {
		case ToVerify:
			out.ToVerify++
		case Gap:
			err = countOne(out.Gaps, p.Missing[0])
		case NoImpact:
			err = countOne(out.NoImpact, p.Reason)
		case Excluded:
			err = countOne(out.Excluded, p.Reason)
		default:
			err = fmt.Errorf("the status %q", p.Status)
		}
		if err != nil {
			return out, fmt.Errorf("counting the place %s: %w", p.Place, err)
		}
	}
	return out, nil
}

func countOne(counts []Count, name string) error {
	i := slices.IndexFunc(counts, func(c Count) bool { return c.Name == name })
	if i < 0 {
		return fmt.Errorf("%q is nothing the row counts", name)
	}
	counts[i].Count++
	return nil
}

// balance reports a map whose statuses are not together the rows the graph counts in the row's list.
func (m *RowMap) balance(total int) error {
	sum := m.Counts.ToVerify
	for _, counts := range [][]Count{m.Counts.Gaps, m.Counts.NoImpact, m.Counts.Excluded} {
		for _, c := range counts {
			sum += c.Count
		}
	}
	if sum != m.Counts.Places || sum+m.Merged != total {
		return fmt.Errorf("the numbers do not add up: %d places by status, %d places, %d merged, and the graph counts %d rows",
			sum, m.Counts.Places, m.Merged, total)
	}
	return nil
}
