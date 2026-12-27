package solidity

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// unseenMember is what a deployable contract has from a base that is no code of the repository's own: one member
// code outside can call, by its signature, with the contract that declares it (base, of source unit pkg), or, for a
// base no import finds (member nil), the base itself as written.
type unseenMember struct {
	signature string
	base, pkg string
	member    *outsideMember
	why       model.Reason
	library   string // the library left unfetched that holds base, at its commit; "" for none known
}

// unseenInherited finds, for every deployable contract of a checkout file, the part of its external interface that no
// declaration of the repository's own code holds (outsideMembers: Ownable's transferOwnership, when Ownable is a
// package's stub):
//   - a member that a stub's contract declares and no later contract overrides. Its name is known and its code is not
//     (DeclarationWithoutBody); the stub of another version than the project selects may declare others (StubVersion).
//     An interface's functions are the contract's own to implement, so a base that is one adds none.
//   - a member that the held source of a library declares: its body is in that source and not in the graph
//     (LibraryBodyNotImported).
//   - a member that the checkout's copy of a library declares (class Vendored), for a contract that is no library's: the
//     graph holds it, and a list of the repository's own code does not show it (OutsideCode).
//   - a base that is not found, of the contract or of any contract it inherits, with why: what the contract has from
//     it is not known, nor whether it is an interface, nor which other bases' members it overrides.
//
// Where the checkout left the library unfetched, the library and its commit are named, held or not.
//
// A contract solc refuses to linearise is deployed nowhere: it has none.
func (p *plan) unseenInherited() {
	p.unseen = map[ckey][]unseenMember{}
	for _, f := range p.sources() {
		for _, c := range p.headers[f].Contracts {
			k := ckey{f, c.Name}
			r := p.linearize(k)
			if c.Kind != declContract || r.fail != "" {
				continue
			}
			var out []unseenMember
			p.outsideMembers(k, func(m ckey, kind declKind, o outsideMember) {
				var why model.Reason
				library := ""
				if sf := p.stubOf[m.file]; sf != nil {
					library = sf.lookedIn()
				}
				switch {
				case kind == declInterface:
					return
				case p.isStub(m.file) && p.stubOf[m.file].from != nil:
					why, library = model.ReasonLibraryBodyNotImported, p.stubOf[m.file].module()
				case p.isStub(m.file) && p.stubOf[m.file].stand == store.StubExact:
					why = model.ReasonDeclarationWithoutBody
				case p.isStub(m.file):
					why = model.ReasonStubVersion
				case p.files[m.file].Class == model.CodeClassVendored && p.files[f].Class != model.CodeClassVendored:
					why = model.ReasonOutsideCode
				default:
					return
				}
				out = append(out, unseenMember{signature: o.signature, base: m.name, pkg: p.pkg(m.file), member: &o, why: why, library: library})
			})
			named := map[[2]string]bool{}
			for _, m := range r.declaring(k) {
				cf := p.contractOf(m)
				if cf == nil {
					continue
				}
				for _, b := range cf.Bases {
					ref, why := p.globalType(m.file, strings.Split(b, "."))
					if at := [2]string{ref.pkg, b}; why != model.ReasonInvalid && !named[at] {
						named[at] = true
						var in []string
						for _, l := range p.sourceOfMissing(m.file, b) {
							in = append(in, l.name())
						}
						out = append(out, unseenMember{signature: b, base: b, pkg: ref.pkg, why: why, library: strings.Join(in, " or ")})
					}
				}
			}
			if len(out) > 0 {
				p.unseen[k] = out
			}
		}
	}
}

// unseenText is what file f's contracts have from bases that are no code of the repository's own: part of its
// fragment's key, since the bases' files state it.
func (p *plan) unseenText(f int) string {
	h := p.headers[f]
	if h == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range h.Contracts {
		for _, u := range p.unseen[ckey{f, c.Name}] {
			fmt.Fprintf(&b, "%s %s %s %s %t %d %s\n", c.Name, u.signature, u.pkg, u.base, u.member != nil, u.why, u.library)
		}
	}
	return b.String()
}

// unseen states what contract k, declared at site at, has from bases that are no code of the repository's own.
func (dw *declWriter) unseen(k ckey, at model.Site) {
	for _, u := range dw.p.unseen[k] {
		sym := translate.SymSpec{Kind: model.SymUnknown, Pkg: u.pkg, Name: u.base}
		if u.member != nil {
			sym = translate.SymSpec{Kind: model.SymMethod, Pkg: u.pkg, Recv: u.base, Name: u.member.name}
			if u.member.fn != nil {
				sym.Overload = overloadKey(u.member.fn)
			}
		}
		dw.fb.AddUnresolvedIn(model.UnresolvedSpec{Kind: model.UnresolvedInherited, Name: dw.fb.OptString(u.signature), Reason: u.why,
			Site: at, Sym: dw.fb.Sym(sym), Op: model.NoOp}, dw.fb.OptString(u.library))
	}
}
