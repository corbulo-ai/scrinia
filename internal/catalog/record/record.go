// Package record is the one decoder of library rule records (T3): the JSON-lines form every
// ported, hunted and checked rule file carries, decoded strictly (an unknown field or trailing data is an error) and
// converted into a catalogue entry stating exactly what the record states. It applies no repair: the repairs of the
// old tables' records (catalog/ported) are the ported package's own, applied after Convert, and never reach a hunted
// rule or the validator.
package record

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Endpoint is a position a rule names: an argument, the receiver or a result, with an optional field.
type Endpoint struct {
	Kind  string `json:"kind"`
	Index int    `json:"index"`
	Field string `json:"field"`
	Below bool   `json:"below"`
	// Depth: how far below its position a declared cell is (catalog.Endpoint.Depth); 0 is 1.
	Depth int `json:"depth"`
}

// Result is a rule's contract on one result slot: Alias, the input the result is; Bound, the result
// slot of the object a function-valued result acts on.
type Result struct {
	Slot   int       `json:"slot"`
	Fresh  bool      `json:"fresh"`
	Nil    string    `json:"nil"`
	Yields []Passed  `json:"yields"`
	Alias  *Endpoint `json:"alias"`
	Bound  *int      `json:"bound"`
	// Cell names a declared cell of the result the contract is about (catalog.Result.Cell).
	Cell string `json:"cell"`
	// Points: the result (its Cell) is the address of the declared cell below an input (catalog.Result.Points).
	Points *Endpoint `json:"points"`
	// Shared: the listed tuple elements are each the result's interior object under a declared cell
	// (catalog.Result.Shared).
	Shared *struct {
		Elems []int  `json:"elems"`
		Cell  string `json:"cell"`
	} `json:"shared"`
}

// Cell is a declared cell line (catalog.Cell): a cell of a library type whose content the rules name as the field of
// an endpoint below it, a line of its own with module, versions and sources. Field, when set, says the cell is a real
// field of a library type (an enum variant's payload: Option::Some's field 0, owner option::Option.Some).
type Cell struct {
	Name    string `json:"name"`
	Element bool   `json:"element"`
	Field   *struct {
		Pkg  string `json:"pkg"`
		Type string `json:"type"`
		Name string `json:"name"`
	} `json:"field"`
}

// Role is what one operand of an effect callee is to the effect.
type Role struct {
	Role string   `json:"role"`
	At   Endpoint `json:"at"`
}

// Config is one configuration read the call is: an environment variable, a struct filled from its
// fields' tags, a configuration file, a flag or a request parameter, and which arguments hold its name and target.
type Config struct {
	Kind    string    `json:"kind"`
	Path    *Endpoint `json:"path"`
	Handler *Endpoint `json:"handler"`
	Rest    bool      `json:"rest"`
	TagKey  string    `json:"tag_key"`
	Default string    `json:"default"`
	Source  string    `json:"source"`
}

// Tag is a struct tag key's meaning: a line of its own, with module, versions and sources.
type Tag struct {
	Key    string `json:"key"`
	Role   string `json:"role"`
	Format string `json:"format"`
	Config string `json:"config"`
}

// Passed is what an invocation passes one parameter: kind value, element, key, below, made or external.
type Passed struct {
	Kind    string    `json:"kind"`
	From    *Endpoint `json:"from"`
	Derived bool      `json:"derived"`
	Source  string    `json:"source"`
}

// Callback is one input the callee invokes, with what the invocation passes and where its results go.
type Callback struct {
	Function Endpoint `json:"function"`
	Method   *struct {
		Pkg  string `json:"pkg"`
		Recv string `json:"recv"`
		Name string `json:"name"`
	} `json:"method"`
	Optional bool     `json:"optional"`
	Later    bool     `json:"later"`
	Params   []Passed `json:"params"`
	Results  []struct {
		To  *Endpoint `json:"to"`
		How string    `json:"how"`
	} `json:"results"`
}

// Literal is a literal of a fact.
type Literal struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Fact is what the library's source establishes of a position: "of" (or "passed": a value a callback passes)
// "measure" "op" a literal or a term, under the conditions "when".
type Fact struct {
	Of     *Endpoint `json:"of"`
	Passed *struct {
		Callback int `json:"callback"`
		Param    int `json:"param"`
	} `json:"passed"`
	Measure string   `json:"measure"`
	Op      string   `json:"op"`
	Lit     *Literal `json:"lit"`
	Term    *struct {
		Of      Endpoint `json:"of"`
		Measure string   `json:"measure"`
		Divide  int      `json:"divide"`
		Add     int      `json:"add"`
		Before  bool     `json:"before"`
	} `json:"term"`
	When []struct {
		Of      Endpoint `json:"of"`
		Measure string   `json:"measure"`
		Op      string   `json:"op"`
		Lit     Literal  `json:"lit"`
	} `json:"when"`
}

// Record is one rule as its JSON line carries it.
type Record struct {
	Pkg     string `json:"pkg"`
	Recv    string `json:"recv"`
	Name    string `json:"name"`
	Summary *struct {
		Params   int  `json:"params"`
		Variadic bool `json:"variadic"`
		Results  int  `json:"results"`
		Complete bool `json:"complete"`
		Flows    []struct {
			From Endpoint `json:"from"`
			To   Endpoint `json:"to"`
			How  string   `json:"how"`
		} `json:"flows"`
		Writes    []Endpoint `json:"writes"`
		Result    []Result   `json:"result"`
		Panics    bool       `json:"panics"`
		NoReturn  bool       `json:"no_return"`
		Invokes   []Endpoint `json:"invokes"`
		Callbacks []Callback `json:"callbacks"`
		Facts     []Fact     `json:"facts"`
		Externals []struct {
			To     Endpoint `json:"to"`
			Source string   `json:"source"`
		} `json:"externals"`
		Conditional []struct {
			Write  *Endpoint `json:"write"`
			Result *Result   `json:"result"`
			Cond   struct {
				Path        string   `json:"path"`
				Subject     Endpoint `json:"subject"`
				Measure     string   `json:"measure"`
				Operator    string   `json:"operator"`
				LiteralKind string   `json:"literal_kind"`
				Literal     string   `json:"literal"`
			} `json:"cond"`
		} `json:"conditional"`
	} `json:"summary"`
	Labels []string `json:"labels"`
	Events []struct {
		Kind   string   `json:"kind"`
		Object Endpoint `json:"object"`
	} `json:"events"`
	ResultTypes []string `json:"result_types"`
	// Contract: the rule of an interface method holds for every implementation. Exit: how a
	// never-returning callee leaves (§3.3). Roles: its operands' roles (§3.6). Config: the configuration it reads
	// (§3.7). Tag: the line is a tag rule, not a callee's (§3.7).
	Contract      bool     `json:"contract"`
	Exit          string   `json:"exit"`
	Roles         []Role   `json:"roles"`
	RolesComplete bool     `json:"roles_complete"`
	RolesVariadic bool     `json:"roles_variadic"`
	Config        []Config `json:"config"`
	Tag           *Tag     `json:"tag"`
	// Cell: the line declares a cell, not a callee's rule (ConvertCell).
	Cell    *Cell    `json:"cell"`
	Sources []string `json:"sources"`
	// Module and Versions: the module ("std": the standard library) and the version range the rule was read from.
	Module   string `json:"module"`
	Versions *struct {
		Min string `json:"min"`
		Max string `json:"max"`
	} `json:"versions"`
}

// Line decodes one record; an unknown field or data after the record is an error.
func Line(b []byte) (Record, error) {
	var rec Record
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rec); err != nil {
		return rec, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return rec, errors.New("trailing data after the record")
	}
	return rec, nil
}

// Decode decodes a rule file, one record per non-blank line, strictly; the first line that does not decode is an
// error naming it.
func Decode(r io.Reader) ([]Record, error) {
	var out []Record
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	for n := 1; sc.Scan(); n++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		rec, err := Line(sc.Bytes())
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading rule records: %w", err)
	}
	return out, nil
}
