package soltesting

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// forge-std's functions that read the environment of the command (src/Vm.sol at 1.17.0, declared by VmSafe), as forge answers
// them (crates/cheatcodes/src/env.rs). Every rule is a Contract: Vm is an interface that only the test runner implements.

// envScalar are the functions that give the variable named by argument 0, read as one value of a type; a variable that is not
// set, or does not read as the type, ends the run.
var envScalar = []string{"envAddress(string)", "envBool(string)", "envBytes32(string)", "envBytes(string)", "envInt(string)",
	"envString(string)", "envUint(string)"}

// envList are the same, giving the parts between the delimiters of argument 1.
var envList = []string{"envAddress(string,string)", "envBool(string,string)", "envBytes32(string,string)", "envBytes(string,string)",
	"envInt(string,string)", "envString(string,string)", "envUint(string,string)"}

// envOrScalar give argument 1 where the variable is not set and, for a type other than string, where it is empty.
var envOrScalar = []string{"envOr(string,bool)", "envOr(string,uint256)", "envOr(string,int256)", "envOr(string,address)",
	"envOr(string,bytes32)", "envOr(string,string)", "envOr(string,bytes)"}

// envOrList give argument 2 where the variable is not set; one that is empty is a list of no parts.
var envOrList = []string{"envOr(string,string,address[])", "envOr(string,string,bytes32[])", "envOr(string,string,string[])",
	"envOr(string,string,bytes[])", "envOr(string,string,bool[])", "envOr(string,string,uint256[])", "envOr(string,string,int256[])"}

// keyed is a function of VmSafe that takes a private key, or the words one is made of, in argument key; from are the arguments
// its result is computed from (none where it gives nothing).
type keyed struct {
	name    string
	params  uint8
	results uint8
	key     uint8
	from    []uint8
}

// signing are the functions that take a key (src/Vm.sol at 1.17.0). What they give is computed from the key and the other
// arguments named; which account sends the transactions after startBroadcast is no value a call gives.
var signing = []keyed{
	{"startBroadcast(uint256)", 1, 0, 0, nil},
	{"broadcast(uint256)", 1, 0, 0, nil},
	{"addr(uint256)", 1, 1, 0, []uint8{0}},
	{"rememberKey(uint256)", 1, 1, 0, []uint8{0}},
	{"createWallet(uint256)", 1, 1, 0, []uint8{0}},
	{"createWallet(uint256,string)", 2, 1, 0, []uint8{0, 1}},
	{"publicKeyP256(uint256)", 1, 2, 0, []uint8{0}},
	{"sign(uint256,bytes32)", 2, 3, 0, []uint8{0, 1}},
	{"signCompact(uint256,bytes32)", 2, 2, 0, []uint8{0, 1}},
	{"signP256(uint256,bytes32)", 2, 2, 0, []uint8{0, 1}},
	{"signWithNonceUnsafe(uint256,bytes32,uint256)", 3, 3, 0, []uint8{0, 1, 2}},
	{"deriveKey(string,uint32)", 2, 1, 0, []uint8{0, 1}},
	{"deriveKey(string,string,uint32)", 3, 1, 0, []uint8{0, 1, 2}},
	{"deriveKey(string,uint32,string)", 3, 1, 0, []uint8{0, 1, 2}},
	{"deriveKey(string,string,uint32,string)", 4, 1, 0, []uint8{0, 1, 2, 3}},
	{"rememberKeys(string,string,uint32)", 3, 1, 0, []uint8{0, 1, 2}},
	{"rememberKeys(string,string,string,uint32)", 4, 1, 0, []uint8{0, 1, 2, 3}},
}

// variableEntries are the rules of the functions above.
func variableEntries() []c.Entry {
	name, given := c.Arg(0), c.Res(0)
	const vm, safe = "forge-std/src/Vm.sol", "VmSafe"
	read := func(fn string, params uint8, flows ...c.Flow) c.Entry {
		return c.Rule(c.M(vm, safe, fn), c.Entry{Contract: true, Labels: []model.LabelKind{model.LabelEnvRead},
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: &name, Handler: &given}},
			Summary: &c.Summary{Params: params, NResults: 1, Complete: true, Panics: true, Flows: flows,
				Externals: []c.External{{To: given, Source: model.InputEnv}}}})
	}
	parts := func(e c.Entry) c.Entry { // a list: each of its parts is the variable's too
		e.Summary.Externals = append(e.Summary.Externals, c.External{To: given.Elem(), Source: model.InputEnv})
		return e
	}
	var out []c.Entry
	for _, f := range envScalar {
		out = append(out, read(f, 1))
	}
	for _, f := range envList {
		out = append(out, parts(read(f, 2)))
	}
	for _, f := range envOrScalar {
		out = append(out, read(f, 2, c.Flow{From: c.Arg(1), To: given, How: c.HowCopy}))
	}
	for _, f := range envOrList {
		out = append(out, parts(read(f, 3, c.Flow{From: c.Arg(2), To: given, How: c.HowCopy})))
	}
	// envExists says whether the variable is set: the result is of the environment and is not the variable's value, so no key
	// is stated of it
	out = append(out, c.Rule(c.M(vm, safe, "envExists(string)"), c.Entry{Contract: true, Labels: []model.LabelKind{model.LabelEnvRead},
		Summary: &c.Summary{Params: 1, NResults: 1, Complete: true, Externals: []c.External{{To: given, Source: model.InputEnv}}}}))
	for _, f := range signing {
		s := &c.Summary{Params: f.params, NResults: f.results, Complete: f.results > 0, Panics: true}
		for r := range f.results {
			for _, a := range f.from {
				s.Flows = append(s.Flows, c.Flow{From: c.Arg(a), To: c.Res(r), How: c.HowDerived})
			}
		}
		out = append(out, c.Rule(c.M(vm, safe, f.name), c.Entry{Contract: true, Summary: s}))
	}
	// deriveRememberKey is deriveKey and rememberKey in one, of the words in argument 0
	who, key := c.Res(0), c.Res(1)
	out = append(out, c.Rule(c.M("forge-std/src/StdCheats.sol", "StdCheatsSafe", "deriveRememberKey(string,uint32)"), c.Entry{Contract: true,
		Summary: &c.Summary{Params: 2, NResults: 2, Complete: true, Panics: true, Flows: []c.Flow{
			{From: c.Arg(0), To: who, How: c.HowDerived}, {From: c.Arg(1), To: who, How: c.HowDerived},
			{From: c.Arg(0), To: key, How: c.HowDerived}, {From: c.Arg(1), To: key, How: c.HowDerived}}}}))
	// resolveEnv puts the values of the variables a text names ($NAME, ${NAME}) in their places: which they are is in the text, so
	// no key is stated. setEnv has no rule: what it sets, any later read may give, and no fact says so.
	return append(out, c.Rule(c.M(vm, safe, "resolveEnv(string)"), c.Entry{Contract: true, Labels: []model.LabelKind{model.LabelEnvRead},
		Summary: &c.Summary{Params: 1, NResults: 1, Complete: true, Panics: true, Flows: []c.Flow{{From: name, To: given, How: c.HowDerived}},
			Externals: []c.External{{To: given, Source: model.InputEnv}}}}))
}
