package solidity

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// secLibraryCalls is a libraryCallsRecord: the calls of held library functions one file's bodies make, kept with the bodies'
// output and the unit's, so a reused unit still demands its summaries.
const secLibraryCalls = secResolve + 2

// libraryCallsRecord is one row per call: the callable by its name in the file, the call's op and form, the contract it is
// written in, and the function it names.
type libraryCallsRecord struct {
	Callable, Contract, Pkg, Recv, Name []model.StrIx
	Op                                  []model.OpIx
	Form                                []uint8
	Strings                             model.Strings
}

// libraryCallsOf are the calls the bodies of one file make of held functions; nil for none. A call that leaves the contract
// runs outside code; a constructor's call and a getter's have no summary.
func (p *plan) libraryCallsOf(ft *fileTr) *libraryCallsRecord {
	if len(p.heldPkg) == 0 {
		return nil
	}
	r := &libraryCallsRecord{}
	in := model.NewInterner(&r.Strings)
	for k, b := range ft.bodies {
		for i := range b.Ops.Kind {
			c, ok := b.AsCall(model.OpIx(i))
			if !ok || int(c.Callee()) >= len(b.Ops.Kind) {
				continue
			}
			f, ok := b.AsFuncRef(c.Callee())
			if !ok || ft.outside[k][b.Ops.Site[f.Op()]] {
				continue
			}
			s := f.Target()
			if b.Syms.Pkg[s] == model.NoStr || b.Syms.Overload[s] == model.NoStr || len(p.heldPkg[b.Strings.At(b.Syms.Pkg[s])]) == 0 {
				continue
			}
			form := formPlain
			switch {
			case b.Syms.Kind[s] != model.SymMethod:
			case b.Syms.Flags[s]&model.SymStatic != 0:
				form = formBase
			case f.Sub() == model.FuncRefSuper:
				form = formSuper
			default:
				form = formVirtual
			}
			recv := ""
			if b.Syms.Recv[s] != model.NoStr {
				recv = b.Strings.At(b.Syms.Recv[s])
			}
			r.Callable, r.Contract = append(r.Callable, in.Intern(ft.tasks[k].name)), append(r.Contract, in.Intern(ft.tasks[k].contract))
			r.Pkg, r.Recv = append(r.Pkg, in.Intern(b.Strings.At(b.Syms.Pkg[s]))), append(r.Recv, in.Intern(recv))
			r.Name, r.Op, r.Form = append(r.Name, in.Intern(b.Strings.At(b.Syms.Overload[s]))), append(r.Op, model.OpIx(i)), append(r.Form, uint8(form))
		}
	}
	if len(r.Op) == 0 {
		return nil
	}
	return r
}

// libraryCallsIn is row's record in output out; nil when it has none.
func libraryCallsIn(b *store.Blob, row uint32) (*libraryCallsRecord, error) {
	i, ok := b.Find(secLibraryCalls, 0, row)
	if !ok {
		return nil, nil
	}
	r := &libraryCallsRecord{}
	return r, b.View(i, secLibraryCalls, r)
}

// summaries is what the summaries of one run share (lang.LibrarySummarizer).
type summaries struct {
	mu    sync.Mutex
	runs  map[lang.LibraryCallable]runAs
	sites map[lang.LibraryCallable][]lang.LibrarySite
	entry map[lang.LibraryCallable][]lang.LibraryEntry
	read  map[int]*heldBodies
	sums  map[string]*lang.OpSummarizer // per choice of bodies
	src   map[string]*codeSource
}

// LibraryDemand are the held functions the repository's bodies call, each once per choice of bodies the contracts that run
// the call make (lang.LibrarySummarizer).
func (s *steps) LibraryDemand(resolved []run.Result) ([]lang.LibraryCallable, error) {
	p, z := s.plan, &s.sum
	if p == nil || len(p.heldPkg) == 0 {
		return nil, nil
	}
	z.runs, z.sites = map[lang.LibraryCallable]runAs{}, map[lang.LibraryCallable][]lang.LibrarySite{}
	z.entry = map[lang.LibraryCallable][]lang.LibraryEntry{}
	var deployed []ckey
	z.read, z.sums, z.src = map[int]*heldBodies{}, map[string]*lang.OpSummarizer{}, map[string]*codeSource{}
	heirs := p.heirs()
	for i, res := range resolved {
		if res.State == run.StateFailed || res.Output == nil {
			continue
		}
		b, err := store.Parse(res.Output)
		if err != nil {
			return nil, fmt.Errorf("library demand: %w", err)
		}
		for k, f := range p.units[i].files {
			r, err := libraryCallsIn(b, uint32(k))
			deployed = append(deployed, p.deployed(f)...)
			if err != nil {
				return nil, fmt.Errorf("library demand of %s: %w", p.files[f].Path, err)
			}
			if r == nil {
				continue
			}
			for n, op := range r.Op {
				at := r.Strings.At
				c, sig := ckey{f, at(r.Contract[n])}, at(r.Name[n])
				callee, why := p.heldNamed(f, at(r.Pkg[n]), at(r.Recv[n]))
				ways := map[string]runAs{"": {start: callee, why: why}}
				if why == model.ReasonInvalid {
					ways = p.runsOf(c, callee, sig, callForm(r.Form[n]), heirs[c])
				}
				for config, as := range ways {
					d := lang.LibraryCallable{Library: p.library(callee.file), Pkg: at(r.Pkg[n]), Config: config, Recv: at(r.Recv[n]), Name: sig}
					z.runs[d] = as
					z.sites[d] = append(z.sites[d], lang.LibrarySite{File: p.files[f].Path, Callable: at(r.Callable[n]), Op: op})
				}
			}
		}
	}
	for _, k := range deployed {
		for d, as := range p.heldEntries(k) {
			z.runs[d] = as
			z.entry[d] = append(z.entry[d], lang.LibraryEntry{File: p.files[k.file].Path, Type: k.name})
		}
	}
	out := make([]lang.LibraryCallable, 0, len(z.runs))
	for d := range z.runs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return fmt.Sprint(out[i]) < fmt.Sprint(out[j]) })
	return out, nil
}

// heldNamed is the held contract, library or file scope name of source unit pkg as file f's imports reach it: of two held
// versions the one f's code is compiled with. why: they reach several.
func (p *plan) heldNamed(f int, pkg, name string) (ckey, model.Reason) {
	at, why := p.heldCopy(pkg, []int{f})
	if why != model.ReasonInvalid {
		at = p.heldPkg[pkg][0]
	}
	return ckey{at, name}, why
}

// heldCopy is the held file of source unit pkg that the code of files from names: of several versions the one their imports reach. why:
// none is held, or they do not reach exactly one.
func (p *plan) heldCopy(pkg string, from []int) (int, model.Reason) {
	fs := p.heldPkg[pkg]
	switch len(fs) {
	case 0:
		return 0, model.ReasonMissingDependency
	case 1:
		return fs[0], model.ReasonInvalid
	}
	reached := append(p.outside(from), from...)
	fs = slices.DeleteFunc(slices.Clone(fs), func(h int) bool { return !slices.Contains(reached, h) })
	if len(fs) != 1 {
		return 0, model.ReasonConfiguration
	}
	return fs[0], model.ReasonInvalid
}

// SitesOf are the calls summary c holds at (lang.LibrarySites): none, not every one, for a function no line calls.
func (s *steps) SitesOf(c lang.LibraryCallable) []lang.LibrarySite {
	return append([]lang.LibrarySite{}, s.sum.sites[c]...)
}

// EntriesOf are the contracts that give code outside function c (lang.LibraryEntries).
func (s *steps) EntriesOf(c lang.LibraryCallable) []lang.LibraryEntry { return s.sum.entry[c] }

// EntryGaps are the deployable contracts with a base that is not found or whose code is not held (lang.LibraryEntries).
func (s *steps) EntryGaps() []lang.LibraryEntry {
	p := s.plan
	if p == nil || len(p.heldPkg) == 0 {
		return nil // what a repository with nothing held lacks, its declarations say (unseenInherited)
	}
	var out []lang.LibraryEntry
	for _, f := range p.sources() {
		for _, k := range p.deployed(f) {
			seen := map[model.Reason]bool{}
			for _, u := range p.unseen[k] {
				if u.why == model.ReasonLibraryBodyNotImported || u.why == model.ReasonOutsideCode || seen[u.why] {
					continue // held: it has a row; or in the graph
				}
				seen[u.why] = true
				out = append(out, lang.LibraryEntry{File: p.files[f].Path, Type: k.name, Reason: u.why})
			}
		}
	}
	return out
}

// Summarize is function c as the contracts of its Config run it (lang.LibrarySummarizer).
func (s *steps) Summarize(ctx context.Context, c lang.LibraryCallable, rules lang.LibraryRules) (*lang.LibrarySummary, error) {
	z := &s.sum
	z.mu.Lock()
	defer z.mu.Unlock()
	as, ok := z.runs[c]
	if !ok {
		return nil, fmt.Errorf("library summary of %s.%s: not demanded", c.Recv, c.Name)
	}
	open := func(why model.Reason) *lang.LibrarySummary {
		return &lang.LibrarySummary{Callable: c, Open: []lang.SummaryOpen{{Reason: why}}}
	}
	if as.why == model.ReasonConfiguration {
		return open(as.why), nil // which held version is called is not known
	}
	if as.about != "" {
		return &lang.LibrarySummary{Callable: c, Open: []lang.SummaryOpen{{Reason: as.why, About: as.about}}}, nil
	}
	key := fmt.Sprintf("%s %d", c.Config, as.start.file)
	src := z.src[key]
	if src == nil {
		src = &codeSource{p: s.plan, read: z.read, as: as}
		z.src[key], z.sums[key] = src, lang.NewOpSummarizer(src, rules)
		ReadAsDeployed(z.sums[key])
		z.sums[key].OnlyReads = src.onlyReads
	}
	src.ctx = ctx
	name := lang.CalleeName{Pkg: s.plan.pkg(as.start.file), Recv: as.start.name, Name: c.Name}
	code, why, err := src.SummaryCode(name)
	if err != nil {
		return nil, fmt.Errorf("library summary of %s.%s: %w", c.Recv, c.Name, err)
	}
	if why != model.ReasonInvalid {
		return open(cmp.Or(as.why, why)), nil
	}
	sum := open(as.why) // what it runs is not known: what it declares is
	sum.StoresRead = src.onlyReads(name)
	if as.why == model.ReasonInvalid {
		if sum, err = z.sums[key].Summarize(c, code); err != nil {
			return nil, err
		}
	}
	h := z.read[as.start.file]
	sum.State = h.effects[h.tasks[h.at[code.Body]].start]
	return sum, nil
}

// SummariesDone releases what the run's summaries shared (lang.LibrarySummarizer).
func (s *steps) SummariesDone() {
	s.sum.mu.Lock()
	defer s.sum.mu.Unlock()
	s.sum.read, s.sum.sums, s.sum.src = nil, nil, nil
}

// libraryCallsOut is the record of a bodies' output (row 0); nil for none.
func libraryCallsOut(out []byte) (*libraryCallsRecord, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	return libraryCallsIn(b, 0)
}

// storesArgument is the value assembly's sstore and tstore write, in a function that has no contract of its own; -1 for any other callee.
func storesArgument(c lang.CalleeName) int {
	if c.Pkg == BuiltinPackage && c.Recv == "yul" && (c.Name == "sstore" || c.Name == "tstore") {
		return 1
	}
	return -1
}

// ReadAsDeployed makes z read Solidity's code: as it is deployed, and with what the language's own functions write.
func ReadAsDeployed(z *lang.OpSummarizer) {
	z.AsDeployed, z.StoresArgument, z.OwnFunction, z.EntersOther = true, storesArgument, ownFunction, entersOther
}

// ownFunction reports a function of the language itself.
func ownFunction(c lang.CalleeName) bool { return c.Pkg == BuiltinPackage }

// entersOther reports the calls by address, and the creations of assembly: what runs writes its own contract's storage. A delegatecall
// and a callcode run on this one's (model.OpDelegated).
func entersOther(c lang.CalleeName) bool {
	if !ownFunction(c) {
		return false
	}
	switch c.Name {
	case "call", "staticcall", "send", "transfer", "create", "create2":
		return true
	}
	return false
}
