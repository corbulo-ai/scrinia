package catalog

import "github.com/corbulo-ai/scrinia/internal/model"

// Claim is what an assertion says of one of its operands: Role, a claim role (model.EffectClaim…),
// is said of the operand Of, and Want, when set, is the operand stating the value the claim compares it with. Within is
// how far from it a claim of about the same value (model.EffectClaimApproximately) lets the operand be.
type Claim struct {
	Role   model.EffectRole
	Of     Endpoint
	Want   *Endpoint
	Within *OperandRole
}

// Roles are the claim as operand roles of its rule.
func (c Claim) Roles() []OperandRole {
	out := []OperandRole{{Role: c.Role, At: c.Of}}
	if c.Want != nil {
		out = append(out, OperandRole{Role: model.EffectExpected, At: *c.Want})
	}
	if c.Within != nil {
		out = append(out, *c.Within)
	}
	return out
}

// ClaimOf is a claim of argument of alone.
func ClaimOf(r model.EffectRole, of uint8) *Claim { return &Claim{Role: r, Of: Arg(of)} }

// ClaimWith is a claim of argument of, compared with argument want.
func ClaimWith(r model.EffectRole, of, want uint8) *Claim {
	w := Arg(want)
	return &Claim{Role: r, Of: Arg(of), Want: &w}
}

// ClaimWithin is a claim that argument of is argument want, give or take argument by, a tolerance role
// (model.EffectTolerance…) saying what that number is.
func ClaimWithin(of, want uint8, tolerance model.EffectRole, by uint8) *Claim {
	x := ClaimWith(model.EffectClaimApproximately, of, want)
	x.Within = &OperandRole{Role: tolerance, At: Arg(by)}
	return x
}
