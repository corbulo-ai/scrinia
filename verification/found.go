package verification

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// FoundRow is a row of a list of a kind as the graph gave it, or the member of one that is the candidate (KindWays.Each):
// it then has as "of" what it is in.
type FoundRow struct {
	List      string
	Variables json.RawMessage
	Object    map[string]any
}

// FoundRows are the rows that a candidate was found by.
type FoundRows struct {
	Name  string
	Place string
	Rows  []FoundRow
}

// ReadRows reads the candidates of a kind as ReadKind does, and gives the rows that each was found by, in the order of the
// map. leftOut counts those that are none, by reason. The lists are asked as they stand in the kind's file but for what
// identified adds to them, by which whoever reads a row finds its objects again.
func ReadRows(ctx context.Context, lim *capacity.Limits, name, of string, identified func(document string) (string, error),
	asker func(kind string) (Ask, error)) (rows []FoundRows, leftOut []Count, err error) {
	all, err := kindsIn(kindFiles)
	if err != nil {
		return nil, nil, err
	}
	for _, g := range all.groups {
		for _, k := range g.kinds {
			if k.Name != name || k.Document == "" {
				continue
			}
			if k.Document, err = identified(k.Document); err != nil {
				return nil, nil, fmt.Errorf("verification: kind %s: %w", name, err)
			}
			k.keepsRows = true
		}
	}
	read, err := readKind(ctx, lim, Reading{}, all, name, of, asker)
	if err != nil {
		return nil, nil, err
	}
	kind := read.Groups[0].Kinds[0]
	for _, c := range kind.Candidates {
		rows = append(rows, FoundRows{Name: c.Name, Place: c.Place, Rows: c.rows})
	}
	return rows, kind.LeftOut, nil
}

// row is p as a row of the list.
func (k *Kind) row(list, in string, p map[string]any) ([]FoundRow, error) {
	if !k.keepsRows {
		return nil, nil
	}
	given := k.asks().given
	given.In = in
	variables, err := json.Marshal(given)
	if err != nil {
		return nil, fmt.Errorf("the list %s: %w", list, err)
	}
	return []FoundRow{{List: list, Variables: variables, Object: p}}, nil
}
