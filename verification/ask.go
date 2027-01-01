package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Ask answers one operation of a GraphQL document with its variables, a JSON object, as a GraphQL service answers it:
// {"data": …, "errors": …}. One Ask is asked one operation at a time, a list page after page.
type Ask func(ctx context.Context, document, operation string, variables []byte) ([]byte, error)

// given are the variables of an operation. One that is empty is not given.
type given struct {
	After   string   `json:"after,omitempty"` // the rows before the page
	Effects []string `json:"effects,omitempty"`
	Events  []string `json:"events,omitempty"`
	Calls   []string `json:"calls,omitempty"`
	In      string   `json:"in,omitempty"`
	At      string   `json:"at,omitempty"`
	Name    string   `json:"name,omitempty"`
}

// List is what the graph says of one list of a row's places.
type List struct {
	Name     string `json:"name"`     // the operation of the row's document that asks it
	Total    int    `json:"total"`    // its rows, all of them read
	Complete bool   `json:"complete"` // whether the graph knows of no other
	Gaps     []any  `json:"gaps"`     // why not, as the graph gives them
	refused  Refusals
}

// ask is the data of an operation's answer. A field answered with an error makes the whole answer one: what is
// missing from it would be missing from the map without a word. The one exception is a refused member of a row, which
// is marked where it stands (refused): it is an error for whatever reads it, and for nothing else.
func (r *Row) ask(ctx context.Context, ask Ask, operation string, variables []byte) (map[string]any, Refusals, error) {
	var refusals Refusals
	if err := ctx.Err(); err != nil {
		return nil, refusals, err
	}
	text, err := ask(ctx, r.Document, operation, variables)
	if err != nil {
		return nil, refusals, fmt.Errorf("asking %s: %w", operation, err)
	}
	var answer struct {
		Data   map[string]any `json:"data"`
		Errors []answerError  `json:"errors"`
	}
	if err := json.Unmarshal(text, &answer); err != nil {
		return nil, refusals, fmt.Errorf("the answer to %s: %w", operation, err)
	}
	where := func(row map[string]any) string {
		if !slices.Contains(r.Lists, operation) {
			return "" // no list of places
		}
		place, err := r.placeOf(row)
		if err != nil {
			return "" // its place is refused itself
		}
		return place
	}
	var messages []string
	for _, e := range answer.Errors {
		if e.notAsked(answer.Data) {
			continue
		}
		r, ok := e.mark(answer.Data, where)
		if !ok {
			messages = append(messages, e.Message)
			continue
		}
		if e.Extensions.Code != nameOnly {
			refusals.add(Refusals{Count: 1, Example: r.Error()})
		}
	}
	if len(messages) > 0 {
		return nil, refusals, fmt.Errorf("the graph did not answer %s: %s", operation, strings.Join(messages, "; "))
	}
	if answer.Data == nil {
		return nil, refusals, fmt.Errorf("the answer to %s has no data", operation)
	}
	return answer.Data, refusals, nil
}

// readList reads the list that operation name asks, page after page, giving each row to add. The pages are as large as
// the document asks them; the rows read are the list's total, or it is an error.
func (r *Row) readList(ctx context.Context, ask Ask, name string, add func(p map[string]any) error) (List, error) {
	out := List{Name: name}
	for read, first := 0, true; first || read < out.Total; first = false {
		given := r.given
		given.After = strconv.Itoa(read)
		variables, err := json.Marshal(given)
		if err != nil {
			return out, fmt.Errorf("the list %s: %w", name, err)
		}
		data, refusals, err := r.ask(ctx, ask, name, variables)
		if err != nil {
			return out, err
		}
		page, rows, err := onePage(name, data)
		if err != nil {
			return out, fmt.Errorf("the list %s: %w", name, err)
		}
		switch {
		case first:
			out = page
		case page.Total != out.Total || page.Complete != out.Complete:
			return out, fmt.Errorf("the list %s changed while it was read: %d rows, complete %t; then %d, %t", name,
				out.Total, out.Complete, page.Total, page.Complete)
		}
		out.refused.add(refusals)
		if read += len(rows); read > out.Total || (len(rows) == 0 && read < out.Total) {
			return out, fmt.Errorf("the list %s does not add up: the graph counts %d rows and gives %d", name, out.Total, read)
		}
		for _, row := range rows {
			p, ok := row.(map[string]any)
			if !ok {
				return out, fmt.Errorf("the list %s: a row is %v", name, row)
			}
			if err := add(p); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

// onePage is the one list of an operation's data, and the rows of it that the page holds.
func onePage(name string, data map[string]any) (List, []any, error) {
	if len(data) != 1 {
		return List{}, nil, fmt.Errorf("the operation asks %d fields, not one list", len(data))
	}
	for _, v := range data {
		list, ok := v.(map[string]any)
		if !ok {
			return List{}, nil, fmt.Errorf("the operation answers %v, no list", v)
		}
		total, hasTotal := list[listTotal].(float64)
		complete, hasComplete := list[listComplete].(bool)
		gaps, hasGaps := list[listGaps].([]any)
		rows, hasRows := list[listRows].([]any)
		if !hasTotal || !hasComplete || !hasGaps || !hasRows {
			return List{}, nil, errors.New("the document asks not all of its total, complete, gaps and rows")
		}
		return List{Name: name, Total: int(total), Complete: complete, Gaps: gaps}, rows, nil
	}
	return List{}, nil, errors.New("the operation asks nothing")
}

// fileMember is the field that a place in no function gets from the graph's list of files.
const fileMember = "file"

// filesOf are the files of the application, the libraries' copies too, by path.
type filesOf map[string]map[string]any

func readFiles(ctx context.Context, ask Ask) (filesOf, error) {
	out := filesOf{}
	r := &Row{Document: filesDocument}
	_, err := r.readList(ctx, ask, "files", func(f map[string]any) error {
		is, err := typed[sourceFile](f)
		if err != nil {
			return fmt.Errorf("the graph's files: %w", err)
		}
		if is.Path.value == nil {
			return errors.New("the graph's files: one has no path")
		}
		out[*is.Path.value] = f
		return nil
	})
	return out, err
}

// add gives the place p the file the field at names, by its path without the line; null where the graph has no such file.
func (fs filesOf) add(p map[string]any, at string) error {
	if _, has := p[fileMember]; has {
		return fmt.Errorf("the document asks a field %s, the name of what a place gets from its file", fileMember)
	}
	place, err := oneScalar(p, at)
	if err != nil {
		return fmt.Errorf("the file of a place: %w", err)
	}
	p[fileMember] = nil
	if s, ok := place.(string); ok {
		if f, ok := fs[pathOf(s)]; ok {
			p[fileMember] = f
		}
	}
	return nil
}

// fileOf is the file that add gave the place p, one of nulls where the graph has none.
func fileOf(p map[string]any) (sourceFile, error) {
	f, _ := p[fileMember].(map[string]any)
	if f == nil {
		return sourceFile{}, nil
	}
	out, err := typed[sourceFile](f)
	if err != nil {
		return out, fmt.Errorf("the file of a place: %w", err)
	}
	return out, nil
}

// pathOf is the path of the place "path:line".
func pathOf(place string) string {
	if i := strings.LastIndexByte(place, ':'); i >= 0 {
		return place[:i]
	}
	return place
}

// oneScalar is the one value of p at the way field: null, a text, a number or a truth value.
func oneScalar(p map[string]any, field string) (any, error) {
	vs, _, err := values(p, field)
	if err != nil {
		return nil, err
	}
	if len(vs) != 1 {
		return nil, fmt.Errorf("%s has %d values, not one", field, len(vs))
	}
	switch vs[0].(type) {
	case map[string]any, []any:
		return nil, fmt.Errorf("%s is no single value", field)
	}
	return vs[0], nil
}

// functionsNamed are the names and the languages of the functions of p, each once.
func functionsNamed(fs []map[string]any) (names, languages []string, err error) {
	for _, f := range fs {
		if f == nil {
			continue
		}
		is, err := typed[function](f)
		if err != nil {
			return nil, nil, fmt.Errorf("a function of the place: %w", err)
		}
		if s := is.Name.value; s != nil && !slices.Contains(names, *s) {
			names = append(names, *s)
		}
		if s := is.Language.value; s != nil && !slices.Contains(languages, *s) {
			languages = append(languages, *s)
		}
	}
	return names, languages, nil
}
