package solidity

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// heldBodies are the translated bodies of one held file, kept while the run's summaries are made. No unit holds them.
type heldBodies struct {
	tasks   []bodyTask
	bodies  []*model.Body
	outside []map[model.Site]bool // per body: the calls that leave the contract (fileTr.outside)
	at      map[*model.Body]int
	effects map[uint32]model.StateEffect // what each function declares it does to state, by where it starts
	reads   map[uint32]bool              // the lines on which every function that starts there declares that it writes no state
}

// codeSource serves the code of held library functions as the contracts of run as run them (lang.SummarySource,
// lang.SummaryDispatch).
type codeSource struct {
	ctx  context.Context
	p    *plan
	read map[int]*heldBodies // shared by the sources of a run
	as   runAs
	copy map[string]heldChoice // per source unit, the copy the code of as names (heldCopy)
}

type heldChoice struct {
	file int
	why  model.Reason
}

// copyOf is the held copy of source unit pkg that the code of this run names, and why it is not known.
func (c *codeSource) copyOf(pkg string) (int, model.Reason) {
	h, ok := c.copy[pkg]
	if !ok {
		if c.copy == nil {
			c.copy = map[string]heldChoice{}
		}
		h.file, h.why = c.p.heldCopy(pkg, c.as.from)
		c.copy[pkg] = h
	}
	return h.file, h.why
}

// bodiesOf are held file f's bodies, translated once.
func (c *codeSource) bodiesOf(f int) (*heldBodies, error) {
	if h, ok := c.read[f]; ok {
		return h, nil
	}
	m, disk := c.p.heldAt(c.p.stubOf[f].at)
	if m == nil {
		return nil, fmt.Errorf("%s is no held file", c.p.pkg(f))
	}
	b, err := os.ReadFile(disk)
	if err != nil {
		return nil, fmt.Errorf("the held source of %s: %w", m.name(), err)
	}
	out, tasks, err := c.p.fileFragment(c.ctx, f, b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.p.pkg(f), err)
	}
	ft, err := c.p.translateBodies(c.ctx, f, b, tasks, func(err error) bool { return lang.FuseTrip(err) != nil })
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.p.pkg(f), err)
	}
	h := &heldBodies{tasks: tasks, bodies: ft.bodies, outside: ft.outside, at: map[*model.Body]int{}}
	for i, body := range ft.bodies {
		h.at[body] = i
	}
	if h.effects, err = effectsIn(out); err != nil {
		return nil, fmt.Errorf("%s: %w", c.p.pkg(f), err)
	}
	h.reads = map[uint32]bool{}
	for at, e := range h.effects {
		line, reads := uint32(bytes.Count(b[:at], []byte("\n")))+1, e == model.StateEffectView || e == model.StateEffectPure
		seen, ok := h.reads[line]
		h.reads[line] = reads && (seen || !ok)
	}
	c.read[f] = h
	return h, nil
}

// effectsIn are the state effects a file's output declares, by where each function starts.
func effectsIn(out []byte) (map[uint32]model.StateEffect, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.Find(store.SecFile, 0, 0)
	if !ok {
		return nil, fmt.Errorf("the output has no file fragment")
	}
	var fr model.FileFragment
	if err := b.View(i, store.SecFile, &fr); err != nil {
		return nil, err
	}
	at := make(map[uint32]model.StateEffect, len(fr.Effects.Decl))
	for i, d := range fr.Effects.Decl {
		at[fr.Decls.Site[d].Start] = fr.Effects.Effect[i]
	}
	return at, nil
}

// owner is the contract, library or file (name "") that callee's code stands in: of the linearisation first, so that one of
// two held versions of a library is the one this run has. why: none, or several, declare it.
func (c *codeSource) owner(callee lang.CalleeName) (ckey, model.Reason) {
	for _, k := range append([]ckey{c.as.start}, c.as.lin...) {
		if k.name == callee.Recv && c.p.pkg(k.file) == callee.Pkg {
			return k, model.ReasonInvalid
		}
	}
	f, why := c.copyOf(callee.Pkg)
	if why != model.ReasonInvalid {
		return ckey{}, why
	}
	return ckey{f, callee.Recv}, model.ReasonInvalid
}

// SummaryCode is callee's code (lang.SummarySource).
func (c *codeSource) SummaryCode(callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	k, why := c.owner(callee)
	switch {
	case why != model.ReasonInvalid:
		return nil, why, nil
	case !c.p.heldCode(k) && c.p.isStub(k.file):
		return nil, model.ReasonDeclarationWithoutBody, nil
	case !c.p.heldCode(k):
		return nil, model.ReasonOpenDispatch, nil // the repository's own code: never read as library code
	}
	h, err := c.bodiesOf(k.file)
	if err != nil {
		return nil, model.ReasonInvalid, err
	}
	fn := c.p.slotOf(k, callee.Name)
	if fn == nil {
		return nil, model.ReasonNotBuilt, nil // a state variable's getter
	}
	name := taskName(k.name, fn.Name, c.p.funcOrd(fnRef{owner: k, f: fn}))
	for i, t := range h.tasks {
		if t.kind != taskCallable || t.name != name {
			continue
		}
		code := &lang.SummaryCode{Name: callee, Body: h.bodies[i], Params: len(fn.Params), Results: len(fn.Results),
			Closures: map[lang.SummaryClosure]*model.Body{}}
		if fn.Kind == fnModifier {
			code.Params++ // the code it runs at its _
		}
		ft := &fileTr{tasks: h.tasks}
		for j, u := range h.tasks {
			if j != i && ft.inGroup(j, i) {
				code.Closures[lang.SummaryClosure{Pkg: callee.Pkg, Recv: u.key, Ord: uint32(u.step)}] = h.bodies[j]
			}
		}
		return code, model.ReasonInvalid, nil
	}
	return nil, model.ReasonDeclarationWithoutBody, nil
}

// Version is the version of the library package pkg is of; "" where none is held, or which one the code reaches is not known.
func (c *codeSource) Version(pkg string) string {
	f, why := c.copyOf(pkg)
	if why != model.ReasonInvalid {
		return ""
	}
	return c.p.library(f).Version
}

// Runs is what reference r of body b, in the code of in, runs (lang.SummaryDispatch).
func (c *codeSource) Runs(in lang.CalleeName, b *model.Body, r model.FuncRefView, name lang.CalleeName) (lang.CalleeName, lang.SummaryRun) {
	s := r.Target()
	for _, h := range c.read {
		if i, ok := h.at[b]; ok && h.outside[i][b.Ops.Site[r.Op()]] {
			return name, lang.RunsOutside
		}
	}
	if c.as.lin == nil || b.Syms.Kind[s] != model.SymMethod || b.Syms.Flags[s]&model.SymStatic != 0 {
		return name, lang.RunsNamed
	}
	var after *ckey
	if r.Sub() == model.FuncRefSuper {
		for _, k := range c.as.lin {
			if k.name == in.Recv && c.p.pkg(k.file) == in.Pkg {
				at := k
				after = &at
			}
		}
	}
	k, ok := c.p.runs(c.as.lin, name.Name, after)
	if !ok {
		return name, lang.RunsNamed
	}
	runs := lang.CalleeName{Pkg: c.p.pkg(k.file), Recv: k.name, Name: name.Name}
	if !c.p.heldCode(k) && !c.p.isStub(k.file) {
		return runs, lang.RunsOwn
	}
	return runs, lang.RunsNamed
}

// refusesWritingViews is the first version that refuses to compile a view that writes state (Solidity documentation, "0.5.0 Breaking
// Changes"; before it warned). A function that overrides a view is one too, or pure ("Function Overriding").
var refusesWritingViews = version{0, 5, 0}

// onlyReads reports that function name of a held library, and whatever overrides it, writes no state. A declaration that is not found or
// does not read states nothing: false, and what is asked says that it is not read.
func (c *codeSource) onlyReads(name lang.CalleeName) bool {
	k, why := c.owner(name)
	if why != model.ReasonInvalid || c.p.stubOf[k.file] == nil || c.p.headers[k.file] == nil {
		return false
	}
	fn := c.p.slotOf(k, name.Name)
	if fn == nil {
		return false
	}
	refuses := false
	for _, pg := range c.p.headers[k.file].Pragmas {
		if pg.Key == "solidity" {
			set, err := parseRange(pg.Value)
			refuses = refuses || err == nil && len(intersect(set, []span{{hi: refusesWritingViews}})) == 0
		}
	}
	if !refuses {
		return false
	}
	h, err := c.bodiesOf(k.file)
	return err == nil && h.reads[fn.Line]
}

// slotOf is the function or modifier contract k declares as slot sig (overloadKey); nil for none.
func (p *plan) slotOf(k ckey, sig string) *funcFact {
	name, _, _ := strings.Cut(sig, "(")
	for _, fn := range p.funcsOf(k.file, k.name, name) {
		if overloadKey(fn) == sig {
			return fn
		}
	}
	return nil
}
