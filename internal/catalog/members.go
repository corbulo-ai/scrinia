package catalog

import (
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Member is the exact identity of a member of a library type: the declaring module (as Callee.Pkg), the type's name
// (as Callee.Recv) and the member's name, "" for every member (an index signature: an environment map's keys). With
// no type it is a package-level variable of the module, named by Name (os.Args).
type Member struct {
	Pkg, Type, Name string
}

func (m Member) String() string { return "member:" + m.Pkg + "." + m.Type + "#" + m.Name }

// MemberRule is a rule keyed by a read of a member of a library type (no call): the labels and the wiring the read
// makes (an environment map's property read is a configuration read keyed by the property's name, KeyIsMember),
// and, when the value read comes from outside the program, its source (Input).
type MemberRule struct {
	Member Member
	Labels []model.LabelKind
	Wiring []Wiring
	// Input, when set, is where the value read comes from outside the program (the environment, the request): the
	// read is where such a value enters, as an External of a call's summary.
	Input  model.InputSource `json:",omitempty"`
	Basis  model.Basis       `json:",omitempty"`
	Source string
	rule   uint32
	pkg    *Package
}

func (m *MemberRule) validate() error {
	var errs []error
	if m.Member.Pkg == "" || m.Member.Type == "" && m.Member.Name == "" {
		errs = append(errs, errors.New("a member rule names its type's module and name, or a package variable's name"))
	}
	if m.Source == "" {
		errs = append(errs, errors.New("a member rule names its source"))
	}
	if len(m.Labels) == 0 && len(m.Wiring) == 0 && m.Input == model.InputInvalid {
		errs = append(errs, errors.New("a member rule states a label, a wiring or an input source"))
	}
	if m.Input != model.InputInvalid && !m.Input.Valid() {
		errs = append(errs, fmt.Errorf("undefined input source %d", m.Input))
	}
	for i, w := range m.Wiring {
		if w.Path != nil || w.Handler != nil || w.MethodArg != nil || w.If != nil {
			errs = append(errs, fmt.Errorf("wiring %d: a member read has no arguments: its wiring names the member (KeyIsMember)", i))
		}
		if err := validWiring(w, 0, false, true); err != nil {
			errs = append(errs, fmt.Errorf("wiring %d: %w", i, err))
		}
	}
	if err := validBasis(m.Basis, nil); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// RuleRef is the member rule's reference.
func (m *MemberRule) RuleRef() model.RuleRef { return model.RuleRef{Framework: m.pkg.ID, Rule: m.rule} }

// MemberOf is a member rule whose Source is the rule's definition.
func MemberOf(m Member, r MemberRule) MemberRule {
	r.Member, r.Source = m, Here()
	return r
}

// Member returns the rule of a member read, the rule for every member of its type when no rule names the member,
// or nil.
func (c *Catalog) Member(m Member) *MemberRule {
	if r, ok := c.members[m]; ok {
		return r
	}
	m.Name = ""
	return c.members[m]
}
