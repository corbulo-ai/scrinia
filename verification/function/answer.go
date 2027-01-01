package function

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

//go:embed function.graphql
var document string

// Ask answers one operation of a GraphQL document with its variables, a JSON object, as a GraphQL service answers it.
type Ask func(ctx context.Context, document, operation string, variables []byte) ([]byte, error)

// The graph's answers, as the document asks them.
type (
	named struct {
		ID string `json:"id"`
	}
	list[T any] struct {
		Total    int  `json:"total"`
		Complete bool `json:"complete"`
		Rows     []T  `json:"rows"`
	}
	flowOf struct {
		Name     string  `json:"name"`
		Language *string `json:"language"`
		Flow     *flow   `json:"flow"`
	}
	flow struct {
		Complete bool        `json:"complete"`
		Gaps     []flowGap   `json:"gaps"`
		Entry    *named      `json:"entry"`
		Blocks   list[block] `json:"blocks"`
		Edges    list[edge]  `json:"edges"`
	}
	flowGap struct {
		Kind   string  `json:"kind"`
		Reason string  `json:"reason"`
		Place  *string `json:"place"`
		At     *string `json:"at"`
		Read   *string `json:"read"`
	}
	block struct {
		ID  string      `json:"id"`
		Ops []operation `json:"ops"`
	}
	operation struct {
		ID            string    `json:"id"`
		Place         string    `json:"place"`
		Op            *string   `json:"op"`
		Sub           *string   `json:"sub"`
		Literal       *string   `json:"literal"`
		Local         *string   `json:"local"`
		Type          *string   `json:"type"`
		Width         *string   `json:"width"`
		ValueIdentity *string   `json:"valueIdentity"`
		MayPanic      []string  `json:"mayPanic"`
		Access        *access   `json:"access"`
		Field         *field    `json:"field"`
		Operands      []operand `json:"operands"`
	}
	access struct {
		Path string `json:"path"`
	}
	field struct {
		Name string `json:"name"`
	}
	operand struct {
		Slot int   `json:"slot"`
		Op   named `json:"op"`
	}
	edge struct {
		From      named      `json:"from"`
		To        *named     `json:"to"`
		Resumes   *named     `json:"resumes"`
		Kind      string     `json:"kind"`
		Exact     bool       `json:"exact"`
		Condition *condition `json:"condition"`
	}
	condition struct {
		ID       string  `json:"id"`
		Kind     *string `json:"kind"`
		Operator *string `json:"operator"`
		Literal  *string `json:"literal"`
		Place    string  `json:"place"`
		Operands []named `json:"operands"`
		// Children are null on the last level the document asks.
		Children []condition `json:"children"`
	}
	profile struct {
		Language     string  `json:"language"`
		WholeNumbers *string `json:"wholeNumbers"`
		Truth        *string `json:"truth"`
	}
)

// Languages is what the graph says of how each language counts and what it takes for true: a row for each language, or
// for each of its dialects in the application.
type Languages []profile

// dialect is what holds in every dialect a function of one language may be in.
type dialect struct {
	whole []string // how whole numbers count in each; "" where the graph does not say
	truth string   // "" where they differ too
}

// of is what the graph says of the language of a function. The rows are called by a part of its name, for the graph
// puts languages that share files in one ("A/B"), alone or with a version after it ("A before 2").
func (ls Languages) of(language string) dialect {
	var out dialect
	parts := strings.FieldsFunc(language, func(r rune) bool { return r == '/' })
	for _, p := range ls {
		if !slices.ContainsFunc(parts, func(part string) bool { return p.Language == part || strings.HasPrefix(p.Language, part+" ") }) {
			continue
		}
		if len(out.whole) == 0 {
			out.truth = text(p.Truth)
		} else if out.truth != text(p.Truth) {
			out.truth = ""
		}
		out.whole = append(out.whole, text(p.WholeNumbers))
	}
	return out
}

// all says whether the whole numbers of every dialect count in one of the ways given.
func (d dialect) all(ways ...string) bool {
	return len(d.whole) > 0 && !slices.ContainsFunc(d.whole, func(w string) bool { return !slices.Contains(ways, w) })
}

// ReadLanguages asks the graph for them.
func ReadLanguages(ctx context.Context, ask Ask) (Languages, error) {
	var data struct {
		Overview struct {
			LanguageProfile []profile `json:"languageProfile"`
		} `json:"overview"`
	}
	if err := read(ctx, ask, "languages", nil, &data); err != nil {
		return nil, err
	}
	return data.Overview.LanguageProfile, nil
}

// At asks for the functions that have an operation on the line of the place, "file:line", and makes their models: what
// may fail in them by one of the ways the graph calls panics is in Function.Places.
func (ls Languages) At(ctx context.Context, ask Ask, place string, panics []string) ([]*Function, error) {
	variables, err := json.Marshal(map[string]string{"line": place})
	if err != nil {
		return nil, fmt.Errorf("the place %s: %w", place, err)
	}
	var data struct {
		At list[struct {
			ID    string  `json:"id"`
			Owner *flowOf `json:"owner"`
		}] `json:"at"`
	}
	if err := read(ctx, ask, "functionsAt", variables, &data); err != nil {
		return nil, fmt.Errorf("the functions at %s: %w", place, err)
	}
	if len(data.At.Rows) != data.At.Total {
		return nil, fmt.Errorf("the functions at %s: %d operations of %d", place, len(data.At.Rows), data.At.Total)
	}
	var out []*Function
	seen := map[string]bool{}
	for _, row := range data.At.Rows {
		if row.Owner == nil || row.Owner.Flow == nil || seen[row.ID] {
			continue
		}
		for _, b := range row.Owner.Flow.Blocks.Rows {
			for _, o := range b.Ops {
				seen[o.ID] = true
			}
		}
		f, err := ls.model(row.Owner, panics, nil)
		if err != nil {
			return nil, fmt.Errorf("the function %s: %w", row.Owner.Name, err)
		}
		out = append(out, f)
	}
	return out, nil
}

// read asks one operation of the document into data. An answer with an error in it is none: what is missing from it
// would be missing from the model without a word.
func read(ctx context.Context, ask Ask, operation string, variables []byte, data any) error {
	text, err := ask(ctx, document, operation, variables)
	if err != nil {
		return fmt.Errorf("asking %s: %w", operation, err)
	}
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(text, &answer); err != nil {
		return fmt.Errorf("the answer to %s: %w", operation, err)
	}
	var messages []string
	for _, e := range answer.Errors {
		messages = append(messages, e.Message)
	}
	if len(messages) > 0 {
		return fmt.Errorf("the graph did not answer %s: %s", operation, strings.Join(messages, "; "))
	}
	if len(answer.Data) == 0 || bytes.Equal(answer.Data, []byte("null")) {
		return errors.New("the answer to " + operation + " has no data")
	}
	d := json.NewDecoder(bytes.NewReader(answer.Data))
	d.DisallowUnknownFields() // the document and the types above say the same
	if err := d.Decode(data); err != nil {
		return fmt.Errorf("the answer to %s: %w", operation, err)
	}
	return nil
}

// text is the string at p, "" for null.
func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// operandAt is the operand of o in a slot, "" where it has none.
func (o *operation) operandAt(slot int) string {
	i := slices.IndexFunc(o.Operands, func(x operand) bool { return x.Slot == slot })
	if i < 0 {
		return ""
	}
	return o.Operands[i].Op.ID
}
