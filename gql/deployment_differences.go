package gql

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// deploymentDifferences compares the arguments the records state for the contracts of one name across the chains they are on. What it says is of the records: a chain holds what was recorded, not what is there now.
func (e *Engine) deploymentDifferences(ctx context.Context, a map[string]any) (any, error) {
	ds, err := e.rn.rd.Deployments(ctx)
	if err != nil {
		return nil, fmt.Errorf("gql: the records of deployments: %w", err)
	}
	contract, made, leftOut, noChain, noName := strArg(a, "contract"), []query.Deployment{}, 0, 0, 0
	for _, d := range ds.Rows {
		switch {
		case contract != "" && d.Contract != contract:
		case d.Outcome != query.DeploymentSucceeded && d.Outcome != query.DeploymentStated:
			leftOut++
		case d.Contract == "":
			noName++
		case d.Chain == "":
			noChain++
		default:
			made = append(made, d)
		}
	}
	gaps := e.recordGaps(ds)
	for _, g := range []struct {
		n    int
		read string
	}{{noChain, "the chain of %d contracts that are not compared: the file that says it is not beside their records"},
		{noName, "the name of %d contracts that are not compared: their records state none"}} {
		if g.n > 0 {
			gaps = append(gaps, e.startGaps([]query.StartGap{{Reason: "OutsideCode", Read: fmt.Sprintf(g.read, g.n)}})...)
		}
	}
	gaps = append(gaps, e.startGaps([]query.StartGap{{Reason: "OutsideCode",
		Read: "what a chain holds that no record states, and what was set there after each contract was made: ask the chain"}})...)
	rows, onOneChain := compareDeployments(made)
	o := newObj("DeploymentDifferenceList")
	o.vals["total"], o.vals["complete"], o.vals["leftOut"], o.vals["onOneChain"], o.vals["gaps"] = len(rows), false, leftOut, onOneChain, gaps
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) { return pageRows(c.args, rows, e.differenceRow) }
	return o, nil
}

// deployedContract is one contract on a chain: an address, whatever number of records state it.
type deployedContract struct {
	chain, address string
	arguments      []query.DeployedArgument
	declaration    *query.Node
}

// deploymentDifference is what the chains hold of the contracts of one name, two chains or more.
type deploymentDifference struct {
	contract    string
	chains      []chainContracts // the lowest id first
	declaration *query.Node      // the one declaration of this checkout every contract with one has
	arguments   []argumentDifference
	gaps        []query.StartGap
}

type chainContracts struct {
	chain     string
	contracts []deployedContract
}

// argumentDifference is the constructor's argument at a position, on each chain of its deploymentDifference, in order.
type argumentDifference struct {
	name, shownType string
	comparison      string
	values          []chainValues
}

// chainValues are the values the contracts of one chain have for an argument, each once, and how many have one no record
// states.
type chainValues struct {
	values   []string
	notKnown int
}

const (
	argumentSame     = "Same"
	argumentDiffers  = "Differs"
	argumentSeveral  = "Several"
	argumentNotKnown = "NotKnown"
)

// compareDeployments are the comparisons of the contracts rows state, by name, and how many names are on one chain alone.
// Contracts of one name with other declarations in this checkout are other contracts: each declaration's are compared, and
// those whose declaration is not known are compared with none of them.
func compareDeployments(rows []query.Deployment) (out []deploymentDifference, onOneChain int) {
	byName := map[string][]deployedContract{}
	for _, c := range oncePerAddress(rows) {
		byName[c.name] = append(byName[c.name], c.deployedContract)
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for _, g := range byDeclaration(byName[name]) {
			chains := byChain(g.contracts)
			if len(chains) < 2 {
				onOneChain++
				continue
			}
			d := deploymentDifference{contract: name, chains: chains, declaration: g.declaration}
			if g.undecided {
				d.gaps = append(d.gaps, query.StartGap{Reason: "InstanceNotDecided",
					Read: "which of several contracts of the name these are: the others are compared on their own"})
			}
			d.compare()
			out = append(out, d)
		}
	}
	return out, onOneChain
}

type namedContract struct {
	name string
	deployedContract
}

// oncePerAddress are the contracts rows state, one for each address of a chain: a list of addresses states again what a run's
// record does, without its arguments. Two rows of one address with other arguments are both kept: the address was used twice.
func oncePerAddress(rows []query.Deployment) []namedContract {
	at := map[string][]int{}
	var out []namedContract
	for _, d := range rows {
		c := namedContract{d.Contract, deployedContract{d.Chain, d.Address, d.Arguments, d.Declaration}}
		k := d.Chain + "/" + strings.ToLower(d.Address) + "/" + d.Contract
		known := slices.IndexFunc(at[k], func(i int) bool {
			o := &out[i]
			return len(o.arguments) == 0 || len(c.arguments) == 0 || slices.EqualFunc(o.arguments, c.arguments, sameArgument)
		})
		if known < 0 {
			at[k] = append(at[k], len(out))
			out = append(out, c)
			continue
		}
		o := &out[at[k][known]]
		if len(o.arguments) == 0 {
			o.arguments = c.arguments
		}
		if o.declaration == nil {
			o.declaration = c.declaration
		}
	}
	return out
}

type declaredContracts struct {
	declaration *query.Node
	undecided   bool // none is known for these, and the name has several
	contracts   []deployedContract
}

// byDeclaration parts the contracts of one name where this checkout declares several of them; one part otherwise.
func byDeclaration(cs []deployedContract) []declaredContracts {
	var parts []declaredContracts
	var none []deployedContract
	for _, c := range cs {
		if c.declaration == nil {
			none = append(none, c)
			continue
		}
		i := slices.IndexFunc(parts, func(p declaredContracts) bool { return p.declaration.Handle == c.declaration.Handle })
		if i < 0 {
			i, parts = len(parts), append(parts, declaredContracts{declaration: c.declaration})
		}
		parts[i].contracts = append(parts[i].contracts, c)
	}
	switch {
	case len(parts) == 0:
		return []declaredContracts{{contracts: none}}
	case len(parts) == 1:
		parts[0].contracts = cs
	case len(none) > 0:
		parts = append(parts, declaredContracts{undecided: true, contracts: none})
	}
	return parts
}

func byChain(cs []deployedContract) []chainContracts {
	var out []chainContracts
	for _, c := range cs {
		i := slices.IndexFunc(out, func(x chainContracts) bool { return x.chain == c.chain })
		if i < 0 {
			i, out = len(out), append(out, chainContracts{chain: c.chain})
		}
		out[i].contracts = append(out[i].contracts, c)
	}
	slices.SortFunc(out, func(a, b chainContracts) int {
		return cmp.Or(cmp.Compare(len(a.chain), len(b.chain)), strings.Compare(a.chain, b.chain))
	})
	return out
}

// compare fills the arguments, position by position. Constructors that take another number of arguments are other
// constructors: a position of one says nothing of that position of the other, so none is compared.
func (d *deploymentDifference) compare() {
	var counts []int
	unstated := false
	for _, ch := range d.chains {
		for _, c := range ch.contracts {
			if n := len(c.arguments); n == 0 {
				unstated = unstated || c.declaration == nil
			} else if !slices.Contains(counts, n) {
				counts = append(counts, n)
			}
		}
	}
	slices.Sort(counts)
	if len(counts) == 0 {
		if unstated {
			d.gaps = append(d.gaps, query.StartGap{Reason: "OutsideCode",
				Read: "the arguments of the constructor: no record states one, which is not that it takes none"})
		}
		return
	}
	if len(counts) > 1 {
		shown := make([]string, len(counts))
		for i, n := range counts {
			shown[i] = fmt.Sprint(n)
		}
		d.gaps = append(d.gaps, query.StartGap{Reason: "OutsideCode",
			Read: fmt.Sprintf("which argument of one is which of the other: the records state constructors of %s arguments; the contract changed between them", strings.Join(shown, " and "))})
	}
	for i := range counts[len(counts)-1] {
		d.arguments = append(d.arguments, d.argument(i, len(counts) == 1))
	}
}

// argument is the comparison of the argument at position i; onePlace is false where the position is not one parameter.
func (d *deploymentDifference) argument(i int, onePlace bool) argumentDifference {
	var out argumentDifference
	var all []query.DeployedArgument // each value once
	notKnown, several := 0, false
	for _, ch := range d.chains {
		var here []query.DeployedArgument
		v := chainValues{values: []string{}}
		several = several || len(ch.contracts) > 1
		for _, c := range ch.contracts {
			if i >= len(c.arguments) {
				v.notKnown++
				continue
			}
			a := c.arguments[i]
			if out.name == "" && onePlace {
				out.name, out.shownType = a.Name, a.Type
			}
			if !slices.ContainsFunc(here, func(b query.DeployedArgument) bool { return sameArgument(a, b) }) {
				here, v.values = append(here, a), append(v.values, a.Value)
			}
			if !slices.ContainsFunc(all, func(b query.DeployedArgument) bool { return sameArgument(a, b) }) {
				all = append(all, a)
			}
		}
		notKnown += v.notKnown
		out.values = append(out.values, v)
	}
	switch {
	case !onePlace || len(all) == 1 && notKnown > 0:
		out.comparison = argumentNotKnown
	case len(all) == 1:
		out.comparison = argumentSame
	case several:
		out.comparison = argumentSeveral // which contract of one chain is which of another is not recorded
	default:
		out.comparison = argumentDiffers
	}
	return out
}

// sameArgument reports two arguments of one value: the digits of an account and of bytes are written in either case, a text
// is what it is.
func sameArgument(a, b query.DeployedArgument) bool {
	if a.Value == b.Value {
		return true
	}
	return a.Type != "string" && b.Type != "string" && strings.HasPrefix(a.Value, "0x") && strings.EqualFold(a.Value, b.Value)
}

func (e *Engine) differenceRow(d deploymentDifference) *obj {
	o := newObj("DeploymentDifference")
	chains, args := []*obj{}, []*obj{}
	for _, ch := range d.chains {
		x := newObj("ChainContracts")
		addresses := make([]string, len(ch.contracts))
		for i, c := range ch.contracts {
			addresses[i] = c.address
		}
		x.vals["chain"], x.vals["contracts"], x.vals["addresses"] = ch.chain, len(ch.contracts), addresses
		chains = append(chains, x)
	}
	for i, a := range d.arguments {
		x := newObj("ArgumentDifference")
		values := []*obj{}
		for j, v := range a.values {
			y := newObj("ChainValues")
			shown := make([]string, len(v.values)) // compared as recorded: two that differ in a key alone read the same
			for k, text := range v.values {
				shown[k] = withoutAddressKeys(text)
			}
			y.vals["chain"], y.vals["values"], y.vals["notKnown"] = d.chains[j].chain, shown, v.notKnown
			values = append(values, y)
		}
		x.vals["position"], x.vals["name"], x.vals["type"], x.vals["comparison"], x.vals["values"] = i, nilIfEmpty(a.name), nilIfEmpty(a.shownType), a.comparison, values
		args = append(args, x)
	}
	o.vals["contract"], o.vals["chains"], o.vals["arguments"], o.vals["gaps"], o.vals["declaration"] = d.contract, chains, args, e.startGaps(d.gaps), nil
	if d.declaration != nil {
		o.vals["declaration"] = e.typeRow(d.declaration, nil)
	}
	return o
}
