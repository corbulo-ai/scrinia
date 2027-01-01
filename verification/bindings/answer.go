package bindings

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

//go:embed code.graphql
var document string

// Ask answers one operation of a GraphQL document with its variables, a JSON object, as a GraphQL service answers it.
type Ask func(ctx context.Context, document, operation string, variables []byte) ([]byte, error)

// The graph's answers, as the document asks them. A null is a zero value here; where that would say something else it is a
// pointer.
type (
	named struct {
		Name  string `json:"name"`
		Place string `json:"place"`
		Key   string `json:"stableKey"`
	}
	object struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Place    string `json:"place"`
		Kind     string `json:"kind"`
		ReadOnly *bool  `json:"readOnly"` // of a field
	}
	list[T any] struct {
		Total    int      `json:"total"`
		Complete bool     `json:"complete"`
		Gaps     []gap    `json:"gaps"`
		Rows     []T      `json:"rows"`
		LeftOut  []string `json:"leftOut"` // of unread, why some gaps are not here
	}
	gap struct {
		Kind   string `json:"kind"`
		Reason string `json:"reason"`
		Place  string `json:"place"`
		At     string `json:"at"`
		Read   string `json:"read"`
		// Candidates are, of a call, what may run there as far as the graph has it; others may.
		Candidates *struct {
			Rows []struct {
				Name     string `json:"name"`
				Function *named `json:"function"`
			} `json:"rows"`
		} `json:"candidates"`
	}
	functionRow struct {
		named
		Language  string       `json:"language"`
		FileClass string       `json:"fileClass"`
		Reached   *bool        `json:"reached"`
		TestOnly  *bool        `json:"testOnly"`
		Async     *bool        `json:"async"`
		Entry     []string     `json:"entry"`
		Entries   list[entry]  `json:"entries"`
		Returned  list[object] `json:"returned"`
		Captures  []capture    `json:"captures"`
		Flow      *flow        `json:"flow"`
		// Ops are the operations of the flow once more, with what they run: asked of all together, the graph looks it up once
		// and not once for each block.
		Ops list[struct {
			ID string `json:"id"`
			target
		}] `json:"ops"`
	}
	entry struct {
		Place      string `json:"place"`
		Kind       string `json:"kind"`
		Concurrent *bool  `json:"concurrent"`
	}
	flow struct {
		Complete bool        `json:"complete"`
		Gaps     []gap       `json:"gaps"`
		Entry    *object     `json:"entry"`
		Blocks   list[block] `json:"blocks"`
		Edges    list[edge]  `json:"edges"`
	}
	block struct {
		ID       string      `json:"id"`
		Exit     string      `json:"exit"`
		Returned []object    `json:"returned"` // null: not known what it returns, or it does not
		Joins    []join      `json:"joins"`
		Ops      []operation `json:"ops"`
		Try      *region     `json:"tryRegion"`
	}
	region struct {
		Catcher object `json:"catcher"`
	}
	operation struct {
		ID            string      `json:"id"`
		Place         string      `json:"place"`
		Op            string      `json:"op"`
		Sub           string      `json:"sub"`
		Literal       *string     `json:"literal"`
		Local         string      `json:"local"`
		Type          string      `json:"type"`
		Width         string      `json:"width"`
		TypeForm      string      `json:"typeForm"` // "" where Type names it, or nothing does
		ArrayLength   *int        `json:"arrayLength"`
		IterSource    string      `json:"iterSource"`
		ValueIdentity string      `json:"valueIdentity"`
		Dispatch      string      `json:"dispatch"`
		Mode          string      `json:"mode"`
		MayPanic      []string    `json:"mayPanic"` // null: not known
		Effect        []string    `json:"effect"`   // likewise
		NoReturn      string      `json:"noReturn"`
		RunsAs        string      `json:"runsAs"`
		RunsAsOpen    string      `json:"runsAsOpen"`
		NoReturnOpen  string      `json:"noReturnOpen"`
		Field         *object     `json:"field"`
		Operands      []operand   `json:"operands"`
		Definitions   []definedBy `json:"definitions"` // null: it reads no local, or not known
		Inputs        []input     `json:"inputs"`
		Parameter     *struct {
			Position *int   `json:"position"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"parameter"`
		target
		Arguments []struct {
			Form  string  `json:"form"`
			Op    *object `json:"op"`
			Binds []struct {
				Position *int `json:"position"`
			} `json:"binds"`
		} `json:"arguments"`
		Captures  []capture `json:"captures"`
		Events    []event   `json:"events"`
		CallRoles []struct {
			Kind      string `json:"kind"`
			Arguments []int  `json:"arguments"`
		} `json:"callRoles"`
		StoreTouches []struct {
			Mode       string `json:"mode"`
			Collection object `json:"collection"`
		} `json:"storeTouches"`
	}
	// given is what gave a value: an operation, a join, or nothing.
	given struct {
		Op   *object `json:"op"`
		Join *object `json:"join"`
	}
	definedBy struct {
		given
		Reason string `json:"reason"`
	}
	// input is what a value is where control comes from the block.
	input struct {
		given
		From string `json:"from"`
	}
	// join is a local at the start of the block, whose value depends on the way by which control came.
	join struct {
		ID        string  `json:"id"`
		Local     string  `json:"local"`
		Recovered bool    `json:"recovered"`
		Inputs    []input `json:"inputs"`
		block     int
	}
	// target is what an operation runs, or which function it is as a value.
	target struct {
		CalleeComplete bool       `json:"calleeComplete"`
		Callee         []named    `json:"callee"`
		CalleeGaps     []gap      `json:"calleeGaps"`
		Callbacks      []callback `json:"callbacks"`
		CallbacksOpen  string     `json:"callbacksOpen"` // why one may be missing from Callbacks
		hands          []named    // of Callbacks, those that run only when the call has returned, by others or later: the callees are without them
	}
	event struct {
		Kind   string  `json:"kind"`
		Object *object `json:"object"`
		Why    string  `json:"why"`
	}
	operand struct {
		Slot int    `json:"slot"`
		Role string `json:"role"`
		Op   object `json:"op"`
	}
	edge struct {
		From      object     `json:"from"`
		To        *object    `json:"to"`
		Resumes   *object    `json:"resumes"`
		Kind      string     `json:"kind"`
		Exact     bool       `json:"exact"`
		Order     *int       `json:"order"`
		Call      *object    `json:"call"`
		Condition *condition `json:"condition"`
	}
	condition struct {
		ID       string   `json:"id"`
		Kind     string   `json:"kind"`
		Operator string   `json:"operator"`
		Literal  *string  `json:"literal"`
		Place    string   `json:"place"`
		Operands []object `json:"operands"`
		// Children is nil on the last level that the document asks, where nothing says whether there are any.
		Children []condition `json:"children"`
	}
	callsRow struct {
		named
		Exits struct {
			Total    int  `json:"total"`
			Complete bool `json:"complete"`
		} `json:"exits"`
		Ops list[struct {
			NoReturn       string  `json:"noReturn"`
			NoReturnOpen   string  `json:"noReturnOpen"`
			CalleeComplete bool    `json:"calleeComplete"`
			Callee         []named `json:"callee"`
		}] `json:"ops"`
	}
	leadingRow struct {
		named
		Callers list[struct {
			named
			Kind string `json:"kind"`
		}] `json:"transitiveCallers"`
	}
	belowRow struct {
		named
		Callees list[named] `json:"transitiveCallees"`
	}
	callersRow struct {
		named
		Callers list[touch] `json:"callers"`
	}
	// touch is an operation that calls a function or acts on a state, with the function it is in.
	touch struct {
		ID    string `json:"id"`
		Place string `json:"place"`
		Owner named  `json:"owner"`
		reads bool   // among those who write a variable, one that only has it from the function around
	}
)

// lacks says that the list has fewer rows than it says it has.
func (l list[T]) lacks() error {
	if len(l.Rows) != l.Total {
		return fmt.Errorf("a list has %d rows, and the answer holds %d of them", l.Total, len(l.Rows))
	}
	return nil
}

// whole refuses an answer in which a list has fewer rows than it says it has, so that no reader of one has to look: the document
// asks each with a number of rows that one answer holds, and what lies past it would be missing from the model without a word.
func whole(v reflect.Value) error {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			return whole(v.Elem())
		}
	case reflect.Slice:
		for i := range v.Len() {
			if err := whole(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		if v.CanInterface() {
			if l, is := v.Interface().(interface{ lacks() error }); is {
				if err := l.lacks(); err != nil {
					return err
				}
			}
		}
		for i := range v.NumField() {
			if err := whole(v.Field(i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// key tells the function from every other, for two can have one name: one that is written and one that is generated from it.
func (n named) key() string {
	if n.Key != "" {
		return n.Key
	}
	return n.Name + " " + n.Place
}

// asked is the variables that ask for the function. The answer has every one of that name in the file.
func (n named) asked() any {
	file, _, _ := strings.Cut(n.Place, ":")
	return struct {
		Name string `json:"name"`
		File string `json:"file,omitempty"`
	}{n.Name, file}
}

// with is the same with whether tests are asked of too.
func (n named) with(tests bool) map[string]any {
	in := map[string]any{"name": n.Name, "tests": tests}
	if file, _, _ := strings.Cut(n.Place, ":"); file != "" {
		in["file"] = file
	}
	return in
}

// functionOf is the function that a part of a row is.
func functionOf(s model.Subject) named { return named{Name: s.Name, Place: s.Place, Key: s.Key} }

// subject is the function as an object of the graph.
func (n named) subject() model.Subject {
	return model.Subject{Type: "Function", Key: n.Key, Name: n.Name, Place: n.Place}
}

// read asks one operation of the document into data. An answer with an error in it is none: what is missing from it
// would be missing from the model without a word.
func read(ctx context.Context, ask Ask, operation string, variables, data any) error {
	given, err := json.Marshal(variables)
	if err != nil {
		return fmt.Errorf("asking %s: %w", operation, err)
	}
	return answer(ctx, ask, document, operation, given, data)
}

// answer asks an operation of a document.
func answer(ctx context.Context, ask Ask, document, operation string, variables []byte, data any) error {
	text, err := ask(ctx, document, operation, variables)
	if err != nil {
		return fmt.Errorf("asking %s: %w", operation, err)
	}
	var out struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(text, &out); err != nil {
		return fmt.Errorf("the answer to %s: %w", operation, err)
	}
	var messages []string
	for _, e := range out.Errors {
		messages = append(messages, e.Message)
	}
	if len(messages) > 0 {
		return fmt.Errorf("the graph did not answer %s: %s", operation, strings.Join(messages, "; "))
	}
	if len(out.Data) == 0 || bytes.Equal(out.Data, []byte("null")) {
		return errors.New("the answer to " + operation + " has no data")
	}
	if err := json.Unmarshal(out.Data, data); err != nil {
		return fmt.Errorf("the answer to %s: %w", operation, err)
	}
	if err := whole(reflect.ValueOf(data)); err != nil {
		return fmt.Errorf("the answer to %s: %w", operation, err)
	}
	return nil
}
