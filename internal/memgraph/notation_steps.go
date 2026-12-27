package memgraph

import (
	"encoding/json"
	"strings"
)

// The notation of a break's far side (its far key and candidate steps) and of a call context.

// farKey decodes a break's far key: "self", "owner", "def", or candidate steps from the break node.
func (s scope) farKey(kind string, raw json.RawMessage) (FarKey, error) {
	if len(raw) == 0 {
		return FarKey{}, s.errf("break %s: farKey is required (self, owner, def or steps)", kind)
	}
	var word string
	if json.Unmarshal(raw, &word) == nil && !strings.HasPrefix(word, "@") {
		m, ok := map[string]FarKeyMode{"self": FarSelf, "owner": FarOwner, "def": FarDef}[word]
		if !ok {
			return FarKey{}, s.errf("break %s: farKey %q is not self, owner, def or steps", kind, word)
		}
		return FarKey{Mode: m}, nil
	}
	steps, err := s.steps(raw)
	if err == nil && len(steps) == 0 {
		err = s.errf("break %s: farKey names no steps", kind)
	}
	return FarKey{Mode: FarSteps, Steps: steps}, err
}

func (s scope) steps(raw json.RawMessage) ([]CandidateStep, error) {
	var out []CandidateStep
	err := s.each(raw, func(s scope, it json.RawMessage) error {
		c, err := s.step(it)
		out = append(out, c)
		return err
	})
	return out, err
}

func (s scope) step(raw json.RawMessage) (CandidateStep, error) {
	var c CandidateStep
	raw, s, err := s.obj(raw)
	if err != nil {
		return c, err
	}
	var q qStep
	if err := strict(raw, &q); err != nil {
		return c, s.errf("candidate step: %v", err)
	}
	c.Via = q.Via
	if c.Fam, err = famOf(s, q.Family); err != nil {
		return c, err
	}
	if c.Adj, err = adjOf(s, q.Adj); err != nil {
		return c, err
	}
	if c.Edge, err = s.edge(q.Edge, c.Fam); err != nil {
		return c, err
	}
	c.To, err = s.pred(q.To)
	return c, err
}

// callContext decodes a call context: "" (any), "start" or "entered".
func (s scope) callContext(c string) (CallContext, error) {
	m, ok := map[string]CallContext{"": AnyContext, "start": StartContext, "entered": EnteredContext}[c]
	if !ok {
		return AnyContext, s.errf("context %q is not start or entered", c)
	}
	return m, nil
}
