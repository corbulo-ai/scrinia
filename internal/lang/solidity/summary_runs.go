package solidity

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Which body a call of a library's function runs is fixed by the deployed contract: the
// first contract of its linearisation that declares the slot; for super the next one after the contract that writes it. A
// library function is therefore summarised as a deployed contract runs it, once for every choice of bodies: contracts that
// choose the same share it.

// callForm is how a call selects its body.
type callForm uint8

const (
	formPlain   callForm = iota // a function of a library or of no contract: the one named
	formVirtual                 // f(…): the deployed contract's
	formSuper                   // super.f(…): the next after the contract that writes it
	formBase                    // B.f(…): B's own (model.SymStatic)
)

// runAs is a library function as deployed contracts run it: the contract whose body it starts in, and the linearisation its
// calls on this are chosen from (nil: it has no instance). why: which body runs is not known; about says more of it ("" for none).
type runAs struct {
	start ckey
	lin   []ckey
	why   model.Reason
	about string
	from  []int // the held files whose code may run: a unit they name is the copy their imports reach
}

// heirs are, per contract, the deployable contracts of the repository's own files that run its code, in file order; those of
// tests only where it has no other.
func (p *plan) heirs() map[ckey][]ckey {
	own, tests := map[ckey][]ckey{}, map[ckey][]ckey{}
	for _, f := range p.sources() {
		if p.libraryCode(f) {
			continue
		}
		to := own
		if p.files[f].Class == model.CodeClassTest {
			to = tests
		}
		for _, cf := range p.headers[f].Contracts {
			k := ckey{f, cf.Name}
			if cf.Kind != declContract {
				continue
			}
			for _, m := range p.linearize(k).declaring(k) {
				to[m] = append(to[m], k)
			}
		}
	}
	for m, ks := range tests {
		if len(own[m]) == 0 {
			own[m] = ks
		}
	}
	return own
}

// declaresSlot reports whether contract c declares slot sig (overloadKey) as code of its own: an interface declares none.
func (p *plan) declaresSlot(c ckey, sig string) bool {
	cf := p.contractOf(c)
	if cf == nil || cf.Kind == declInterface {
		return false
	}
	if p.slotOf(c, sig) != nil {
		return true
	}
	for _, v := range cf.Vars {
		if s, ok := getterSignature(v); ok && s == sig {
			return true
		}
	}
	return false
}

// runs is the contract of linearisation lin whose body slot sig runs, looked for after contract after (nil: from the start).
func (p *plan) runs(lin []ckey, sig string, after *ckey) (ckey, bool) {
	past := after == nil
	for _, c := range lin {
		if past && p.declaresSlot(c, sig) {
			return c, true
		}
		past = past || c == *after
	}
	return ckey{}, false
}

// heldCode reports a contract whose code is a held library's.
func (p *plan) heldCode(c ckey) bool {
	sf := p.stubOf[c.file]
	return sf != nil && sf.from != nil
}

// choices names every choice of a body that code starting in contract start may meet when it runs over lin: per slot of the
// contracts whose held code may run, the contracts declaring it in lin's order. Equal text, equal summaries: of a unit held in several
// copies it says which. from are the files that code stands in.
func (p *plan) choices(start ckey, lin []ckey) (name string, from []int) {
	copyOf := func(f int) string {
		if sf := p.stubOf[f]; sf == nil || sf.from == nil || len(p.heldPkg[p.pkg(f)]) < 2 {
			return ""
		}
		return "@" + p.library(f).Version
	}
	at := func(c ckey) string { return p.pkg(c.file) + copyOf(c.file) + ":" + c.name }
	seen, lines := map[ckey]bool{}, map[string]bool{}
	work := []ckey{start}
	for len(work) > 0 {
		c := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[c] || !p.heldCode(c) {
			continue
		}
		seen[c] = true
		work = append(work, p.linearize(c).declaring(c)...)
		for i := range p.headers[c.file].Funcs {
			fn := &p.headers[c.file].Funcs[i]
			if fn.Owner != c.name {
				continue
			}
			sig := overloadKey(fn)
			line := sig
			for _, m := range lin {
				if p.declaresSlot(m, sig) {
					line += " " + at(m)
					work = append(work, m)
				}
			}
			lines[line] = true
		}
	}
	files := map[int]bool{}
	for c := range seen {
		files[c.file] = true
	}
	from = slices.Sorted(maps.Keys(files))
	for _, f := range p.outside(from) {
		if v := copyOf(f); v != "" {
			lines["reaches "+p.pkg(f)+v] = true
		}
	}
	out := make([]string, 0, len(lines))
	for l := range lines {
		out = append(out, l)
	}
	sort.Strings(out)
	h := sha256.Sum256([]byte("starts " + at(start) + "\n" + strings.Join(out, "\n")))
	return hex.EncodeToString(h[:16]), from
}

// runsOf are the ways the call of slot sig of held contract callee, of form form and written in contract c, runs held code:
// per choice of bodies, its name (a summary's Config) and the run. Where a deployed contract runs the repository's own body there and
// another a held one, the first is a way that is not known: the call's row names the library's function alone, and the summaries of the
// others must not read as all it can do. Where all run the repository's own there is none. heirs are c's; a contract nothing deployable
// inherits runs as itself.
func (p *plan) runsOf(c, callee ckey, sig string, form callForm, heirs []ckey) map[string]runAs {
	if form == formPlain {
		return map[string]runAs{"": {start: callee, from: []int{callee.file}}}
	}
	out := map[string]runAs{}
	if len(heirs) == 0 {
		heirs = []ckey{c}
	}
	own := false
	for _, d := range heirs {
		r := p.linearize(d)
		if r.fail != "" {
			continue // solc refuses it: deployed nowhere
		}
		if r.why != model.ReasonInvalid {
			out["base not found: "+r.why.String()] = runAs{start: callee, why: r.why}
			continue
		}
		start, ok := callee, true
		switch form {
		case formVirtual:
			start, ok = p.runs(r.list, sig, nil)
		case formSuper:
			start, ok = p.runs(r.list, sig, &c)
		case formPlain, formBase:
		}
		switch {
		case !ok:
		case p.heldCode(start):
			config, from := p.choices(start, r.list)
			out[config] = runAs{start: start, lin: r.list, from: from}
		case p.isStub(start.file):
			out["not held: "+p.pkg(start.file)+":"+start.name] = runAs{start: start, why: model.ReasonDeclarationWithoutBody}
		default:
			own = true
		}
	}
	if own && len(out) > 0 {
		out["the repository's own"] = runAs{start: callee, why: model.ReasonOpenDispatch, about: model.AboutOverridden}
	}
	return out
}

// library is the library held file f is of.
func (p *plan) library(f int) lang.Library { return p.stubOf[f].from.planned().Library }

// deployed are the contracts of file f that may be deployed as the repository's own: none of a library or a test.
func (p *plan) deployed(f int) []ckey {
	if p.libraryCode(f) || p.files[f].Class == model.CodeClassTest {
		return nil
	}
	var out []ckey
	for _, c := range p.headers[f].Contracts {
		if k := (ckey{f, c.Name}); c.Kind == declContract && p.linearize(k).fail == "" {
			out = append(out, k)
		}
	}
	return out
}

// heldEntries are the functions with a body in a held library that code outside can call on contract k, each as k runs it.
// A public state variable's getter only reads, and is none.
func (p *plan) heldEntries(k ckey) map[lang.LibraryCallable]runAs {
	out := map[lang.LibraryCallable]runAs{}
	r := p.linearize(k)
	p.outsideMembers(k, func(m ckey, kind declKind, o outsideMember) {
		if kind == declInterface || o.fn == nil || !p.heldCode(m) {
			return
		}
		as, config := runAs{start: m, lin: r.list, why: r.why}, "base not found: "+r.why.String()
		if r.why == model.ReasonInvalid {
			config, as.from = p.choices(m, r.list)
		}
		out[lang.LibraryCallable{Library: p.library(m.file), Pkg: p.pkg(m.file), Config: config, Recv: m.name, Name: overloadKey(o.fn)}] = as
	})
	return out
}
