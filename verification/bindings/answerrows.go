package bindings

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// ListType is the type of what has no model because it is no row but a list, which may have more of them than the answer.
const ListType = "List"

// RowsOf are the rows of the answer to any document, of which each object says which one it is (Identity): the outermost
// objects of the graph in it, whatever fields lead to them. A list of which the document asks a part is said of, for what
// lies past it has no model. Asked are the rules at the objects that have one, wherever in the answer these are.
func RowsOf(ctx context.Context, ask Ask, document, name string, of Identity, rules Rules) ([]Row, []Without, []Asked, error) {
	var data map[string]any
	if err := answer(ctx, ask, document, "", nil, &data); err != nil {
		return nil, nil, nil, err
	}
	w := &gathering{of: of, name: name}
	w.below("", data)
	j := &judging{Rules: rules, of: of, parts: map[[2]string]int{}}
	j.below("", nil, data)
	return w.rows, append(w.without, j.notWhole()...), j.out, nil
}

// CountRows is how many rows the lists in the answer to any document have, of which those within a row are not counted, and of
// each of these lists that may have more rows than the answer the reason.
func CountRows(ctx context.Context, ask Ask, document string) (rows int, more []string, err error) {
	var data map[string]any
	if err := answer(ctx, ask, document, "", nil, &data); err != nil {
		return 0, nil, err
	}
	var below func(at string, v any)
	below = func(at string, v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				below(at, e)
			}
		case map[string]any:
			for _, why := range partOf(v) {
				more = append(more, at+": "+why)
			}
			if of, isList := v["rows"].([]any); isList {
				rows += len(of)
				return
			}
			for _, field := range slices.Sorted(maps.Keys(v)) {
				below(field, v[field])
			}
		}
	}
	below("", data)
	return rows, more, nil
}

type gathering struct {
	of      Identity
	name    string
	rows    []Row
	without []Without
}

func (w *gathering) below(at string, v any) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			w.below(at, e)
		}
	case map[string]any:
		if is, _ := w.of.of(v); is.Type != "" {
			w.rows = append(w.rows, Row{Query: w.name, Object: v})
			return
		}
		for _, why := range partOf(v) {
			w.without = append(w.without, Without{Row: model.Subject{Type: ListType, Name: at}, Why: why})
		}
		for _, field := range slices.Sorted(maps.Keys(v)) {
			w.below(field, v[field])
		}
	}
}

// partOf says why the object, where it is a list, may have more rows than it has here.
func partOf(v map[string]any) (why []string) {
	rows, isList := v["rows"].([]any)
	total, counted := v["total"].(float64)
	switch {
	case isList && counted && int(total) > len(rows):
		why = append(why, fmt.Sprintf("the document asks %d rows of %d", len(rows), int(total)))
	case isList && !counted:
		why = append(why, "the document does not ask how many rows there are, so there may be more")
	}
	if whole, asked := v["complete"].(bool); asked && !whole {
		why = append(why, "the graph knows that the list may lack some")
	}
	return why
}
