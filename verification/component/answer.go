package component

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

//go:embed component.graphql
var document string

// Ask answers one operation of a GraphQL document with its variables, a JSON object, as a GraphQL service answers it.
// One Ask is asked one operation at a time.
type Ask func(ctx context.Context, document, operation string, variables []byte) ([]byte, error)

// given are the variables of an operation of the document.
type given struct {
	After string `json:"after,omitempty"`
	Name  string `json:"name,omitempty"`
	Match string `json:"match,omitempty"`
	File  string `json:"file,omitempty"`
}

// The graph's answers, as the document asks them.
type (
	named struct {
		ID string `json:"id"`
	}
	list[T any] struct {
		// OnlyOtherModules are named where the list lacks only what a module that imports this one may add.
		OnlyOtherModules []string `json:"onlyOtherModules"`
		Total            int      `json:"total"`
		Complete         bool     `json:"complete"`
		Rows             []T      `json:"rows"`
	}
	syncObject struct {
		ID        string           `json:"id"`
		Name      string           `json:"name"`
		Place     *string          `json:"place"`
		Kind      string           `json:"kind"`
		Taken     list[ownedPlace] `json:"taken"`
		GivenBack list[ownedPlace] `json:"givenBack"`
	}
	ownedPlace struct {
		Owner owner `json:"owner"`
	}
	owner struct {
		Name      string  `json:"name"`
		FileClass *string `json:"fileClass"`
		Reached   *bool   `json:"reached"`
		TestOnly  *bool   `json:"testOnly"`
	}
	callersOf struct {
		Name    string         `json:"name"`
		Place   *string        `json:"place"`
		Entry   []string       `json:"entry"`
		Reached *bool          `json:"reached"`
		Tests   *bool          `json:"testOnly"`
		Entries list[entry]    `json:"entries"`
		Callers list[callSite] `json:"callers"`
	}
	entry struct {
		Concurrent *bool `json:"concurrent"`
		Exact      bool  `json:"exact"`
	}
	callSite struct {
		ID    string `json:"id"`
		Owner owner  `json:"owner"`
	}
	function struct {
		Name  string     `json:"name"`
		Place *string    `json:"place"`
		Ops   list[call] `json:"ops"`
		Flow  *flow      `json:"flow"`
		// valuesOf are, of a variable tested in the function, the operations it has its value from, where all are literals.
		valuesOf map[string][]string
	}
	tested struct {
		Operands []struct {
			ID      string       `json:"id"`
			Origins list[origin] `json:"origins"`
		} `json:"operands"`
	}
	origin struct {
		Kind string `json:"kind"`
		At   named  `json:"at"`
	}
	callee struct {
		Name  string  `json:"name"`
		Place *string `json:"place"`
	}
	reason struct {
		Reason string `json:"reason"`
	}
	call struct {
		ID             string    `json:"id"`
		Place          string    `json:"place"`
		Mode           *string   `json:"mode"`
		OwnCall        *bool     `json:"ownCall"`
		Callee         []callee  `json:"callee"`
		CalleeComplete bool      `json:"calleeComplete"`
		CalleeGaps     []reason  `json:"calleeGaps"`
		OtherModules   []string  `json:"calleeOnlyOtherModules"` // the interfaces of which only another module can have more than Callee
		Library        *library  `json:"library"`
		Callbacks      []handed  `json:"callbacks"`
		CallbacksOpen  *string   `json:"callbacksOpen"`
		Events         []event   `json:"events"`
		Operands       []operand `json:"operands"`
	}
	library struct {
		Gaps []string `json:"gaps"`
	}
	handed struct {
		When     *string `json:"when"`
		Function callee  `json:"function"`
	}
	event struct {
		Kind   string  `json:"kind"`
		Exact  bool    `json:"exact"`
		Why    *string `json:"why"`
		Object *named  `json:"object"`
	}
	operand struct {
		Slot int   `json:"slot"`
		Op   named `json:"op"`
	}
	declared struct {
		Name     string       `json:"name"`
		Place    *string      `json:"place"`
		ReadOnly *bool        `json:"readOnly"`
		Writers  list[writer] `json:"writers"`
	}
	writer struct {
		Op     string        `json:"op"`
		Place  string        `json:"place"`
		Events []event       `json:"events"`
		Access *writerAccess `json:"access"`
		Owner  writerOwner   `json:"owner"`
	}
	writerOwner struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
	}
	writerAccess struct {
		Path string     `json:"path"`
		Root writerRoot `json:"root"`
	}
	writerRoot struct {
		Op          string `json:"op"`
		OwnInstance *bool  `json:"ownInstance"`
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
	}
	block struct {
		ID  string      `json:"id"`
		Ops []operation `json:"ops"`
	}
	operation struct {
		ID            string   `json:"id"`
		Op            string   `json:"op"`
		Local         *string  `json:"local"`
		Literal       *string  `json:"literal"`
		ValueIdentity *string  `json:"valueIdentity"`
		OwnInstance   *bool    `json:"ownInstance"`
		MayPanic      []string `json:"mayPanic"`
		Field         *struct {
			Name  string  `json:"name"`
			Place *string `json:"place"`
		} `json:"field"`
		Operands []struct {
			Op named `json:"op"`
		} `json:"operands"`
	}
	edge struct {
		From      named      `json:"from"`
		To        *named     `json:"to"`
		Resumes   *named     `json:"resumes"`
		Kind      string     `json:"kind"`
		Exact     bool       `json:"exact"`
		Order     *int       `json:"order"`
		Call      *named     `json:"call"`
		Condition *condition `json:"condition"`
	}
	condition struct {
		Kind     *string     `json:"kind"`
		Operands []named     `json:"operands"`
		Children []condition `json:"children"`
	}
)

func (l list[T]) whole() bool { return len(l.Rows) == l.Total }

// known says whether all who call the function are known, and which functions that takes to be called by no other module: of one that the
// graph takes for exported (its entries say so) others are expected to call it.
func (c *callersOf) known() (all bool, here []string) {
	switch {
	case !c.Callers.whole():
		return false, nil
	case c.Callers.Complete:
		return true, nil
	case len(c.Callers.OnlyOtherModules) > 0 && !slices.Contains(c.Entry, "Exported"):
		return true, c.Callers.OnlyOtherModules
	}
	return false, nil
}

// runs says whether an entry of the application may reach the function, or the graph does not know.
func (o owner) runs() bool {
	return text(o.FileClass) != "Test" && (o.Reached == nil || *o.Reached) && (o.TestOnly == nil || !*o.TestOnly)
}

// readLocks asks for the locks, a page after another.
func readLocks(ctx context.Context, ask Ask) ([]syncObject, error) {
	var out []syncObject
	for {
		var data struct {
			SyncObjects list[syncObject] `json:"syncObjects"`
		}
		if err := read(ctx, ask, "locks", given{After: strconv.Itoa(len(out))}, &data); err != nil {
			return nil, err
		}
		for _, o := range data.SyncObjects.Rows {
			if !o.Taken.whole() || !o.GivenBack.whole() {
				return nil, fmt.Errorf("the lock %s: %d of the %d places it is taken at, and %d of the %d it is given back at", o.Name,
					len(o.Taken.Rows), o.Taken.Total, len(o.GivenBack.Rows), o.GivenBack.Total)
			}
		}
		out = append(out, data.SyncObjects.Rows...)
		if len(out) >= data.SyncObjects.Total {
			return out, nil
		}
		if len(data.SyncObjects.Rows) == 0 {
			return nil, fmt.Errorf("the locks: %d of %d", len(out), data.SyncObjects.Total)
		}
	}
}

// readFunctions asks an operation of the document for the functions of one name: several where the code has it in
// several forms, of which a build takes one.
func readFunctions[F any](ctx context.Context, ask Ask, operation, name string) ([]F, error) {
	var data struct {
		Function struct {
			Function   *F  `json:"function"`
			Candidates []F `json:"candidates"`
		} `json:"function"`
	}
	if err := read(ctx, ask, operation, given{Name: name}, &data); err != nil {
		return nil, fmt.Errorf("the function %s: %w", name, err)
	}
	if data.Function.Function != nil {
		return []F{*data.Function.Function}, nil
	}
	return data.Function.Candidates, nil
}

// readValuesOf asks which literals the variables tested in a function have their values from: only of those whose every value
// is one.
func readValuesOf(ctx context.Context, ask Ask, name string) (map[string][]string, error) {
	var data struct {
		Conditions list[tested] `json:"conditions"`
	}
	if err := read(ctx, ask, "truths", given{Name: name}, &data); err != nil {
		return nil, fmt.Errorf("the function %s: %w", name, err)
	}
	out := map[string][]string{}
	for _, c := range data.Conditions.Rows {
		for _, o := range c.Operands {
			if !o.Origins.Complete || !o.Origins.whole() || slices.ContainsFunc(o.Origins.Rows, func(r origin) bool { return r.Kind != "Literal" }) {
				continue
			}
			for _, r := range o.Origins.Rows {
				out[o.ID] = append(out[o.ID], r.At.ID)
			}
		}
	}
	return out, nil
}

// read asks one operation of the document into data. An answer with an error in it is none: what is missing from it
// would be missing from the model without a word.
func read(ctx context.Context, ask Ask, operation string, variables given, data any) error {
	texts, err := json.Marshal(variables)
	if err != nil {
		return fmt.Errorf("asking %s: %w", operation, err)
	}
	text, err := ask(ctx, document, operation, texts)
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

func holds(p *bool) bool { return p != nil && *p }
