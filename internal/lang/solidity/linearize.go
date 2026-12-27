package solidity

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// linResult is a contract's C3 linearisation, most derived first (solc's linearizedBaseContracts), or why it is
// not known (why: a base that does not resolve) or does not exist (fail: solc refuses the hierarchy). When it is
// not known, known holds the contract and every contract it inherits through bases that do resolve (no order is
// claimed past the contract itself): what names declared in that part of the hierarchy denote.
type linResult struct {
	list  []ckey
	known []ckey
	why   model.Reason
	fail  string
}

// declaring are the contracts whose declarations a name used in contract k may denote: k's linearisation; when it
// is not known (a base missing), the part of the hierarchy that is (known); k alone when solc refuses the
// hierarchy.
func (r linResult) declaring(k ckey) []ckey {
	switch {
	case r.why != model.ReasonInvalid && len(r.known) > 0:
		return r.known
	case len(r.list) > 0:
		return r.list
	}
	return []ckey{k}
}

// linearize computes contract k's linearisation (Solidity documentation, "Multiple Inheritance and
// Linearization"): bases are resolved in the file's scope; solc reads `is B1, …, Bn` from the right (Bn is the
// most derived base), L(C) = C + merge(L(Bn), …, L(B1), [Bn, …, B1]); a merge that finds no head, a base that is
// no contract or interface, or an inheritance cycle has no linearisation.
func (p *plan) linearize(k ckey) linResult {
	if r, ok := p.lin[k]; ok {
		return r
	}
	if p.frozen {
		return linResult{fail: fmt.Sprintf("no contract %s", k.name)} // every contract was linearised in newPlan
	}
	if p.linBusy[k] {
		return linResult{fail: fmt.Sprintf("%s inherits itself", k.name)}
	}
	p.linBusy[k] = true
	r := p.linearizeOnce(k)
	delete(p.linBusy, k)
	p.lin[k] = r
	return r
}

func (p *plan) linearizeOnce(k ckey) linResult {
	bases, missing, fail := p.contractBases(k)
	if fail != "" {
		return linResult{fail: fail}
	}
	for i := len(bases) - 1; i >= 0; i-- {
		r := p.linearize(bases[i])
		if r.fail != "" {
			return r
		}
		if r.why != model.ReasonInvalid && missing == model.ReasonInvalid {
			missing = r.why
		}
	}
	if missing != model.ReasonInvalid {
		return linResult{why: missing, known: p.knownPart(k, bases)}
	}
	// every base resolves and has its linearisation: C3 over the bases as solc reads them, the most derived first
	readOrder := func(c ckey) []ckey {
		bs, _, _ := p.contractBases(c)
		out := make([]ckey, 0, len(bs))
		for i := len(bs) - 1; i >= 0; i-- {
			out = append(out, bs[i])
		}
		return out
	}
	list, _, ok := model.Linearise(k, readOrder, func(ckey) bool { return true }, nil)
	if !ok {
		return linResult{fail: fmt.Sprintf("linearization of inheritance graph impossible for %s", k.name)}
	}
	return linResult{list: list}
}

// contractBases are contract k's bases that resolve, as declared, and the reason of the first that does not; fail
// when k is no contract or a base is no contract or interface.
func (p *plan) contractBases(k ckey) (bases []ckey, missing model.Reason, fail string) {
	c := p.contractOf(k)
	if c == nil {
		return nil, model.ReasonInvalid, fmt.Sprintf("no contract %s", k.name)
	}
	for _, b := range c.Bases {
		t, why := p.globalType(k.file, strings.Split(b, "."))
		if why != model.ReasonInvalid {
			if missing == model.ReasonInvalid {
				missing = why
			}
			continue
		}
		switch t.kind {
		case declContract, declAbstract, declInterface:
		default:
			return nil, model.ReasonInvalid, fmt.Sprintf("%s: base %s is no contract or interface", k.name, b)
		}
		bases = append(bases, ckey{t.file, t.name})
	}
	return bases, missing, ""
}

// knownPart is contract k and every contract it inherits through its resolved bases (most derived base first,
// each base's own linearisation or known part after it), each once.
func (p *plan) knownPart(k ckey, bases []ckey) []ckey {
	out, seen := []ckey{k}, map[ckey]bool{k: true}
	for i := len(bases) - 1; i >= 0; i-- {
		for _, c := range p.linearize(bases[i]).declaring(bases[i]) {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}
