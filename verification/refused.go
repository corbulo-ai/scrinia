package verification

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// answerError is an error beside the data of an answer: Path is the field it nulled, and the code tells what is no
// refusal, such as a field that a time bound stopped or whose stored facts are broken.
type answerError struct {
	Message    string `json:"message"`
	Path       []any  `json:"path"`
	Extensions struct {
		Code string `json:"code"`
	} `json:"extensions"`
}

// noCallRoles is the code (gql.CodeNoCallRoles) of what asks what a call is to security of a graph that has no table of it.
const noCallRoles = "no_call_roles"

// nameOnly is the code (gql.CodeNameOnly) of what asks the body or the callers of a function of which the graph holds the name alone, such as
// a library's. Whatever reads it has no answer, as of any refused fact. Where nothing does, nothing is missing: it is not counted.
const nameOnly = "name_only"

// notAsked puts in data, for a list that the graph has no table of call roles to answer, one that holds nothing and is
// not complete, with the reason as its gap, and says whether it did: a kind is then shown with what is missing from it.
func (e answerError) notAsked(data map[string]any) bool {
	if e.Extensions.Code != noCallRoles || len(e.Path) != 1 {
		return false
	}
	name, ok := e.Path[0].(string)
	if v, has := data[name]; !ok || !has || v != nil {
		return false
	}
	data[name] = map[string]any{listTotal: 0.0, listComplete: false, listRows: []any{},
		listGaps: []any{map[string]any{"kind": "not_answered", "reason": "the graph has no table of what calls are to security", "place": nil}}}
	return true
}

// refused stands in a row of an answer for a member that the graph refused to answer. It is no null, which would say
// that the graph does not know: whatever reads it returns it as its error.
type refused struct {
	member  string // its way from the row
	place   string // where the row is
	message string // why, as the graph says it
}

func (r refused) Error() string {
	return fmt.Sprintf("the graph did not answer %s of %s: %s", r.member, r.place, r.message)
}

// way is the member without the numbers of the lists it is in.
func (r refused) way() string {
	steps := strings.Split(r.member, ".")
	return strings.Join(slices.DeleteFunc(steps, func(step string) bool {
		_, err := strconv.Atoi(step)
		return err == nil
	}), ".")
}

// Refusals are the facts the graph refused in the answers of a row and nothing read, a fact that two lists ask once for
// each: Example is the first, with its place. One of a function of which only the name is held is none of them (nameOnly).
type Refusals struct {
	Count   int
	Example string
}

func (r *Refusals) add(more Refusals) {
	r.Count, r.Example = r.Count+more.Count, cmp.Or(r.Example, more.Example)
}

// mark puts e in data where it nulled a member of one row of a list, and says whether it did. It does not for any
// other error: one with a code or without a path, and one of a list, or of its total, complete, gaps or rows. where says
// where a row is, "" where the row does not tell.
func (e answerError) mark(data map[string]any, where func(row map[string]any) string) (refused, bool) {
	const above = 3 // the list, its rows and the number of the row
	if !slices.Contains([]string{"", noCallRoles, nameOnly}, e.Extensions.Code) || len(e.Path) <= above || e.Path[1] != listRows {
		return refused{}, false
	}
	name, ok := e.Path[len(e.Path)-1].(string)
	if !ok || slices.Contains([]string{listTotal, listComplete, listGaps, listRows}, name) {
		return refused{}, false
	}
	row, _ := at(data, e.Path[:above]).(map[string]any)
	of, _ := at(row, e.Path[above:len(e.Path)-1]).(map[string]any)
	if v, has := of[name]; !has || v != nil {
		return refused{}, false
	}
	way := make([]string, 0, len(e.Path))
	for _, step := range e.Path[above:] {
		way = append(way, fmt.Sprint(step))
	}
	place := cmp.Or(where(row), fmt.Sprintf("row %v of a page of %v", e.Path[above-1], e.Path[0]))
	out := refused{member: strings.Join(way, "."), place: place, message: e.Message}
	of[name] = out
	return out, true
}

// at is what stands in v at path, the names of members and the numbers of a list's members; nil where nothing does.
func at(v any, path []any) any {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, _ := v.(map[string]any)
			v = object[step]
		case float64:
			list, _ := v.([]any)
			if i := int(step); i < 0 || i >= len(list) {
				return nil
			}
			v = list[int(step)]
		default:
			return nil
		}
	}
	return v
}
