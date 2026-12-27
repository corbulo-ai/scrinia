package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ckey names a contract, interface or library: its file and name (they are declared at top level only).
type ckey struct {
	file int
	name string
}

// typeRef is what a user-defined type name denotes: a declaration of some file (its owning contract for a member
// type), or a whole unit.
type typeRef struct {
	file  int
	owner string // the contract declaring it; "" at top level
	name  string
	kind  declKind // 0 for a unit
	pkg   string   // when unresolved: the unit the name was imported from, if known
}

// contractOf is the contract named name declared at the top level of file.
func (p *plan) contractOf(k ckey) *contractFact {
	x := p.indexOf(k.file)
	if x == nil {
		return nil
	}
	p.headerReads.Add(1)
	if i, ok := x.contracts[k.name]; ok {
		return &p.headers[k.file].Contracts[i]
	}
	return nil
}

// typeOfName is the struct, enum or value type owner declares as name in file.
func (p *plan) typeOfName(file int, owner, name string) *typeFact {
	x := p.indexOf(file)
	if x == nil {
		return nil
	}
	p.headerReads.Add(1)
	if i, ok := x.types[[2]string{owner, name}]; ok {
		return &p.headers[file].Types[i]
	}
	return nil
}

// memberType finds name among the member types of contract k and of the contracts it inherits (its
// linearisation, or the part of the hierarchy that is known when a base is missing: solc refuses a second
// declaration of the name anywhere in the hierarchy, so one found there is the one); found is false when none
// declares it, and why is set when the linearisation is not known. An event of a known base behind a missing
// one is not found: events overload, and the missing part may declare another of the name.
func (p *plan) memberType(k ckey, name string) (typeRef, bool, model.Reason) {
	lin := p.linearize(k)
	for _, c := range lin.declaring(k) {
		if t := p.typeOfName(c.file, c.name, name); t != nil {
			if t.Kind == declEvent && c != k && lin.why != model.ReasonInvalid {
				return typeRef{}, false, lin.why
			}
			return typeRef{file: c.file, owner: c.name, name: name, kind: t.Kind}, true, model.ReasonInvalid
		}
	}
	return typeRef{}, false, lin.why
}

// lookupType resolves a dotted type path written in file, inside contract (or at top level when contract is ""):
// first the contract's own and inherited member types, then the file's global names; a further segment selects a
// member type of the contract or a global name of the unit the first denotes. A name that denotes nothing, or no
// type, is a typed reason: MissingDependency / ParseRecovery when what it names is missing or unread,
// TypeCheckError when solc would refuse it, NotBuilt when it is ambiguous or its scope is unknown.
func (p *plan) lookupType(file int, contract, path string) (typeRef, model.Reason) {
	segs := strings.Split(path, ".")
	if contract != "" {
		if t, ok, why := p.memberType(ckey{file, contract}, segs[0]); ok {
			return p.selectMember(t, segs[1:])
		} else if why != model.ReasonInvalid {
			if _, found := p.globals[file][segs[0]]; !found {
				return typeRef{}, why
			}
		}
	}
	return p.globalType(file, segs)
}

// globalType resolves a path among file's global names.
func (p *plan) globalType(file int, segs []string) (typeRef, model.Reason) {
	bs := p.globals[file][segs[0]]
	switch {
	case len(bs) == 0:
		if r := p.incomplete[file]; r != model.ReasonInvalid {
			return typeRef{}, r
		}
		return typeRef{}, model.ReasonTypeCheckError
	case len(bs) > 1:
		return typeRef{}, model.ReasonNotBuilt
	}
	b := bs[0]
	switch {
	case !b.known():
		return typeRef{pkg: b.pkg}, b.reason
	case b.unit():
		if len(segs) == 1 {
			return typeRef{file: b.file}, model.ReasonInvalid
		}
		return p.globalType(b.file, segs[1:])
	}
	return p.selectMember(typeRef{file: b.file, name: b.name, kind: b.kind}, segs[1:])
}

// selectMember follows the rest of a path from a resolved declaration: a contract's member types.
func (p *plan) selectMember(t typeRef, rest []string) (typeRef, model.Reason) {
	if len(rest) == 0 {
		return t, model.ReasonInvalid
	}
	switch t.kind {
	case declContract, declAbstract, declInterface, declLibrary:
		m, ok, why := p.memberType(ckey{t.file, t.name}, rest[0])
		if !ok {
			if why != model.ReasonInvalid {
				return typeRef{}, why
			}
			return typeRef{}, model.ReasonTypeCheckError
		}
		return p.selectMember(m, rest[1:])
	case declStruct, declEnum, declValueType, declError, declEvent, declFunction, declConstant:
	}
	return typeRef{}, model.ReasonTypeCheckError
}

// arity is the parameter count of the free function a name in file's scope denotes; -1 when the name denotes no
// single function of a known file, or overloads of different counts.
func (p *plan) arity(file int, name string) int {
	bs := p.globals[file][name]
	if len(bs) != 1 || !bs[0].known() || bs[0].kind != declFunction {
		return -1
	}
	n := -1
	for _, d := range p.headers[bs[0].file].Decls {
		if d.Kind == declFunction && d.Name == bs[0].name {
			if n >= 0 && n != d.Params {
				return -1
			}
			n = d.Params
		}
	}
	return n
}
