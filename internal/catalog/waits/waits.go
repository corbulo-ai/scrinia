// Package waits is the catalogue of how long library calls wait: which operand limits the wait, what a missing one
// means, and which calls make, keep or drop the limit of a context (model.EffectWait…, EffectLimit…). Each rule was read
// from the callee's source (testdata/oracles.txt). What else a callee does is its own package's rule; a callee whose
// operands have roles in another package states its wait there (net/http in roles, Requests in requests).
//
// "No limit" is the program's: the system may end a wait earlier (a TCP connect after some minutes).
package waits

import (
	"slices"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the catalogue package of waits.
var Package = &c.Package{ID: 78, Name: "waits", Entries: entries(), Cells: cmdCells()}

// cmdFields are the fields of an exec.Cmd that say how long its Wait goes on.
var cmdFields = []string{"Stdin", "Stdout", "Stderr", "WaitDelay", "Cancel"}

func cmdCells() []c.Cell {
	var out []c.Cell
	for _, f := range cmdFields {
		out = append(out, c.Cell{Name: "os/exec.Cmd." + f, Field: &c.FieldRef{Pkg: "os/exec", Type: "Cmd", Name: f},
			Source: "os/exec@go1.25.7 src/os/exec/exec.go:524-590, 788-830, 936-985: Start and Wait read c." + f})
	}
	return out
}

// keywordOnly is a position no call passes an argument at: the parameter is given by its name alone.
const keywordOnly = 100

func entries() []c.Entry {
	type role = c.OperandRole
	at := func(r model.EffectRole, e c.Endpoint) role { return role{Role: r, At: e} }
	is := func(r model.EffectRole) role { return role{Role: r} }
	rule := func(callee c.Callee, roles ...role) c.Entry { return c.Rule(callee, c.Entry{Roles: roles}) }
	a0, a1, a2, recv := c.Arg(0), c.Arg(1), c.Arg(2), c.Recv()
	made, kept, none := model.EffectLimitMade, model.EffectLimitKept, is(model.EffectLimitNone)
	within, owner, unlimited := model.EffectWaitWithin, model.EffectWaitOwner, is(model.EffectWaitUnlimited)

	out := []c.Entry{
		// contexts
		rule(c.Fn("context", "Background"), none), rule(c.Fn("context", "TODO"), none),
		rule(c.Fn("context", "WithoutCancel"), none),
		rule(c.Fn("context", "WithTimeout"), at(kept, a0), at(made, a1)),
		rule(c.Fn("context", "WithTimeoutCause"), at(kept, a0), at(made, a1)),
		rule(c.Fn("context", "WithDeadline"), at(kept, a0), at(made, a1)),
		rule(c.Fn("context", "WithDeadlineCause"), at(kept, a0), at(made, a1)),
		// connecting
		rule(c.Fn("net", "DialTimeout"), at(model.EffectWait, a2), at(model.EffectWaitZeroUnlimited, a2)),
		rule(c.M("net", "Dialer", "DialContext"), at(within, a0), at(owner, recv)),
		rule(c.M("net", "Dialer", "Dial"), at(owner, recv)),
		// asyncio waits for fut at most timeout seconds; None is no limit
		rule(c.Fn("py:asyncio", "wait_for"), at(model.EffectWait, c.Named(1, "timeout")),
			at(model.EffectWaitSeconds, c.Named(1, "timeout")), at(model.EffectWaitNoneUnlimited, c.Named(1, "timeout"))),
	}
	for _, f := range []string{"WithCancel", "WithCancelCause", "WithValue"} {
		out = append(out, rule(c.Fn("context", f), at(kept, a0)))
	}
	out = append(out, rule(c.Fn("os/signal", "NotifyContext"), at(kept, a0)))
	for _, f := range []string{"Dial", "DialTCP", "DialUDP", "DialIP", "DialUnix"} {
		out = append(out, rule(c.Fn("net", f), unlimited))
	}
	for _, f := range []string{"LookupHost", "LookupIP", "LookupPort", "LookupCNAME", "LookupSRV", "LookupMX", "LookupNS", "LookupTXT", "LookupAddr"} {
		out = append(out, rule(c.Fn("net", f), unlimited), rule(c.M("net", "Resolver", f), at(within, a0)))
	}
	for _, f := range []string{"LookupIPAddr", "LookupNetIP"} {
		out = append(out, rule(c.M("net", "Resolver", f), at(within, a0)))
	}
	// a program is started and left running; what waits for it is Cmd.Wait and what calls it
	field := func(r model.EffectRole, name string) role { return at(r, c.CellOf(recv, "os/exec.Cmd."+name)) }
	program := []role{at(within, recv), unlimited, field(model.EffectWaitAfter, "WaitDelay"), field(model.EffectWaitBy, "Cancel")}
	for _, m := range []string{"Run", "Wait"} {
		out = append(out, rule(c.M("os/exec", "Cmd", m), append(slices.Clone(program), field(model.EffectWaitCopied, "Stdin"),
			field(model.EffectWaitCopied, "Stdout"), field(model.EffectWaitCopied, "Stderr"))...))
	}
	for _, m := range []string{"Output", "CombinedOutput"} {
		out = append(out, rule(c.M("os/exec", "Cmd", m), append(slices.Clone(program), is(model.EffectWaitCopied))...))
	}
	// subprocess: the timeout is a number of seconds, after which the program is killed (run, call and what calls them) or
	// the call raises with it running (Popen's methods); None, the default, is no limit. Popen itself comes back at once
	const sub = "py:subprocess"
	timeout := func(e c.Endpoint) []role {
		return []role{unlimited, at(model.EffectWait, e), at(model.EffectWaitSeconds, e), at(model.EffectWaitNoneUnlimited, e)}
	}
	for _, f := range []string{"run", "call", "check_call", "check_output"} {
		out = append(out, rule(c.Fn(sub, f), timeout(c.Named(keywordOnly, "timeout"))...))
	}
	out = append(out, rule(c.Fn(sub, "getoutput"), unlimited), rule(c.Fn(sub, "getstatusoutput"), unlimited),
		rule(c.M(sub, "Popen", "wait"), timeout(c.Named(0, "timeout"))...),
		rule(c.M(sub, "Popen", "communicate"), timeout(c.Named(1, "timeout"))...))
	return append(out, rule(c.M("os/exec", "Cmd", "Start"), is(model.EffectWaitNothing)), rule(c.Fn("os", "StartProcess"), is(model.EffectWaitNothing)))
}
