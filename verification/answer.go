package verification

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The fields every list of the graph has (gql/schema.graphql): its rows, how many there are of them, and whether the
// graph knows of no other.
const (
	listRows     = "rows"
	listTotal    = "total"
	listComplete = "complete"
	listGaps     = "gaps"
)

// known is a yes or no of the graph that may be unknown.
type known int8

const (
	unknown known = iota
	no
	yes
)

// values are the values of p at the way field: a list on the way, or at its end, stands for its members, and what lies
// behind a null is null. complete is whether each list of the graph on the way is complete, unknown where the document
// does not ask one. A list the document asks fewer rows of than it has is an error: the rest would be lost.
func values(p map[string]any, field string) (vs []any, complete known, err error) {
	at, complete := []any{p}, yes
	for name := range strings.SplitSeq(field, ".") {
		var next []any
		for _, v := range at {
			if v == nil {
				next = append(next, nil)
				continue
			}
			object, ok := v.(map[string]any)
			if !ok {
				return nil, unknown, fmt.Errorf("%s: there is nothing named %s in %v", field, name, v)
			}
			member, ok := object[name]
			if why, null := object[nullMember]; null && !ok {
				member, ok = why, true // null, or what the graph refused
			}
			if !ok {
				return nil, unknown, fmt.Errorf("%s: the document does not ask %s", field, name)
			}
			if r, ok := member.(refused); ok {
				return nil, unknown, fmt.Errorf("%s: %w", field, r)
			}
			list, isList := member.([]any)
			if !isList {
				next = append(next, member)
				continue
			}
			if name == listRows {
				if err := allRows(object, len(list)); err != nil {
					return nil, unknown, fmt.Errorf("%s: %w", field, err)
				}
				switch object[listComplete] {
				case false:
					if complete == yes {
						complete = no
					}
				case true:
				default:
					complete = unknown
				}
			}
			next = append(next, list...)
		}
		at = next
	}
	return at, complete, nil
}

// allRows reports, as an error, a list whose rows in the answer are not all it has.
func allRows(list map[string]any, rows int) error {
	total, ok := list[listTotal].(float64)
	switch {
	case !ok:
		return errors.New("the document does not ask the total of the list")
	case int(total) != rows:
		return fmt.Errorf("the document asks %d of the %d rows of the list", rows, int(total))
	}
	return nil
}

// identity is what makes p one place: the values of Identity, as text. Two places never share one, so a row whose fields
// are all null has none, which is an error; one of a merged list with a field that is null is its id.
func (w Ways) identity(merges bool, p map[string]any) (string, error) {
	if len(w.Identity) == 0 {
		return byID(p)
	}
	if merges {
		for _, field := range w.Identity {
			vs, _, err := values(p, field)
			if err != nil {
				return "", fmt.Errorf("the identity of a place: %w", err)
			}
			if len(vs) == 0 || slices.Contains(vs, nil) {
				id, err := byID(p)
				return "id " + id, err
			}
		}
	}
	return identityBy(p, w.Identity)
}

// byID is the identity by the id alone, the same text as that of a list whose Identity is a way to it.
func byID(p map[string]any) (string, error) {
	of, err := typed[identified](p)
	if err != nil {
		return "", fmt.Errorf("the identity of a place: %w", err)
	}
	if of.ID.value == nil {
		return "", errors.New("the identity of a place: its id is null")
	}
	return identityText([]any{[]any{*of.ID.value}})
}

func identityBy(p map[string]any, fields []string) (string, error) {
	var all []any
	for _, field := range fields {
		vs, _, err := values(p, field)
		if err != nil {
			return "", fmt.Errorf("the identity of a place: %w", err)
		}
		all = append(all, vs)
	}
	if !slices.ContainsFunc(all, func(vs any) bool { return slices.ContainsFunc(vs.([]any), func(v any) bool { return v != nil }) }) {
		return "", fmt.Errorf("the identity of a place: %s: null", strings.Join(fields, ", "))
	}
	return identityText(all)
}

// identityText is the text of the values of each field of an identity.
func identityText(all []any) (string, error) {
	text, err := json.Marshal(all)
	if err != nil {
		return "", fmt.Errorf("the identity of a place: %w", err)
	}
	return string(text), nil
}

// places are the places a row's list holds, each once.
type places struct {
	row   *Row
	at    map[string]*placeRead
	order []*placeRead // as first met
}

// placeRead is one place: what it is, and what its rows say of it together.
type placeRead struct {
	place     string
	functions []string
	ids       []string // of its rows, the graph's
	merged    int      // the rows that it is made of beside the first
	said      reading
}

func newPlaces(r *Row) *places { return &places{row: r, at: map[string]*placeRead{}} }

// add reads the row p of list. Two rows that are one place by the row's identity are an error, since one of them would
// be lost, unless the row merges them.
func (s *places) add(list string, p map[string]any) error {
	merges := len(s.row.Merged) > 0
	id, err := s.row.identity(merges, p)
	if err != nil {
		return err
	}
	said, err := s.row.read(list, p)
	if err != nil {
		return fmt.Errorf("the place %s: %w", id, err)
	}
	is, err := s.row.met(p)
	if err != nil {
		return fmt.Errorf("the place %s: %w", id, err)
	}
	is.said = said
	have := s.at[id]
	switch {
	case have == nil:
		s.at[id], s.order = is, append(s.order, is)
		return nil
	case !merges:
		return fmt.Errorf("two rows of the list %s are one place by the row's identity, %s", list, id)
	}
	have.merged++
	have.said = have.said.merge(said)
	have.place = cmp.Or(have.place, is.place)
	have.ids = append(have.ids, without(is.ids, have.ids)...)
	have.functions = append(have.functions, without(is.functions, have.functions)...)
	return nil
}

// without are the names that are none of those.
func without(names, those []string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return slices.Contains(those, name) })
}

// met is what the row p of the list says the place is.
func (w Ways) met(p map[string]any) (*placeRead, error) {
	place, err := w.placeOf(p)
	if err != nil {
		return nil, err
	}
	fs, _, err := w.functionsOf(p)
	if err != nil {
		return nil, err
	}
	out := &placeRead{place: place}
	if out.functions, _, err = functionsNamed(fs); err != nil {
		return nil, err
	}
	of, err := partly[identified](p)
	if err != nil {
		return nil, fmt.Errorf("its id: %w", err)
	}
	if of.ID.value != nil {
		out.ids = []string{*of.ID.value}
	}
	return out, nil
}

// placeOf says where p is, "" where the graph does not.
func (w Ways) placeOf(p map[string]any) (string, error) {
	v, err := oneScalar(p, w.Place)
	if err != nil {
		return "", err
	}
	if v == nil && w.PlaceElse != "" {
		if v, err = oneScalar(p, w.PlaceElse); err != nil {
			return "", err
		}
	}
	place, _ := v.(string)
	if w.Line == "" {
		return place, nil
	}
	v, err = oneScalar(p, w.Line)
	if err != nil {
		return "", err
	}
	switch line := v.(type) {
	case nil:
		return place, nil
	case float64:
		if place == "" {
			return "", nil // a line of no known file
		}
		return fmt.Sprintf("%s:%d", pathOf(place), int(line)), nil
	}
	return "", fmt.Errorf("%s is %v, no line", w.Line, v)
}
