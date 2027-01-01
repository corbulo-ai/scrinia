package c

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// transparent are the cast kinds that change no value: a read of an lvalue, a decay, a qualification change, a
// derived-to-base step (the object is the same).
var transparent = map[string]bool{"LValueToRValue": true, "NoOp": true, "FunctionToPointerDecay": true,
	decay: true, "DerivedToBase": true, "UncheckedDerivedToBase": true}

// decay is the cast of an array to the address of its first element.
const decay = "ArrayToPointerDecay"

// indexed is what an element is read or written in, given as n: an array itself, not the address it decays to, but for a buffer that is a
// variable, whose value is the reference to its storage (storage).
func indexed(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	x := n
	for x.C == "ParenExpr" && len(x.N) == 1 {
		x = x.N[0]
	}
	if x.Cast == decay && len(x.N) == 1 {
		if of := c.Expr(x.N[0]); of.Kind != ctree.ExprLocal || !buffer(x.N[0].T) {
			return of
		}
	}
	return c.Expr(n)
}

// intBuiltins are the builtin integer types, whose widths the C and C++ standards leave to the implementation
// (only their least widths are fixed).
var intBuiltins = map[string]bool{"char": true, "signed char": true, "unsigned char": true, "short": true,
	"unsigned short": true, "int": true, "unsigned int": true, "long": true, "unsigned long": true, "long long": true,
	"unsigned long long": true, "__int128": true, "unsigned __int128": true, "wchar_t": true, "char8_t": true,
	"char16_t": true, "char32_t": true}

// hostWidth reports a conversion between two integer types spelled differently (qualifiers aside) that this host
// makes one type: whether it changes the value depends on the host's widths.
func hostWidth(to, from *cfamily.Type) bool {
	if to == nil || from == nil || to.Class != "Builtin" || !intBuiltins[to.Builtin] {
		return false
	}
	return unqualified(to.Spell) != unqualified(from.Spell)
}

// pointer reports a pointer type.
func pointer(t *cfamily.Type) bool { return t != nil && t.Class == "Pointer" }

// unqualified is a type's spelling without its const and volatile qualifiers.
func unqualified(spell string) string {
	var out []string
	for _, w := range strings.Fields(spell) {
		if w != "const" && w != "volatile" {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// Cast is a conversion to the node's type, or its operand when the cast kind changes no value.
func Cast(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) != 1 {
		c.Fail("%s at %d: %d children", n.C, n.S, len(n.N))
		return c.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	if n.Cast == "NoOp" && n.C != "ImplicitCastExpr" && hostWidth(n.T, n.N[0].T) {
		// an explicit cast between two integer types the source spells differently that are one type on this host
		// (uLong and z_size_t, unsigned long and size_t on LP64): the types' widths are the implementation's, so on
		// another host it may narrow (64-bit Windows: unsigned long is 32 bits, size_t 64). Its value is its own,
		// open for the host; it is never its operand (zlib's (uLong)bound != bound is the overflow test).
		return &ctree.Expr{Kind: ctree.ExprConvert, Site: cfamily.Site(n), Type: c.Type(n.T), X: c.Expr(n.N[0]),
			Convert: model.ConvertValue, Reason: model.ReasonHostDependent}
	}
	if transparent[n.Cast] {
		x := c.Expr(n.N[0])
		if n.Cast == decay && buffer(n.N[0].T) {
			switch x.Kind {
			case ctree.ExprLocal:
				x.Type = c.Type(n.T) // the variable's value is the reference to its storage (storage)
			case ctree.ExprField, ctree.ExprIndex:
				x = cfamily.Addr(x) // a buffer held in a record or in another array: where it is
				x.Type = c.Type(n.T)
			}
		}
		return x
	}
	kind := model.ConvertValue
	switch {
	case n.Cast == "BitCast" && pointer(n.T) && pointer(n.N[0].T):
		// a conversion between object pointer types (struct ctx * to void *, C11 6.3.2.3): the same address, of
		// another type; the object it points at is the operand's (nginx stores &ctx in a void * field a callback
		// reads back)
		kind = model.ConvertTypeOnly
	case n.Cast == "BitCast" || n.Cast == "IntegralToPointer" || n.Cast == "PointerToIntegral":
		kind = model.ConvertReinterpret
	}
	return &ctree.Expr{Kind: ctree.ExprConvert, Site: cfamily.Site(n), Type: c.Type(n.T), X: c.Expr(n.N[0]), Convert: kind}
}
