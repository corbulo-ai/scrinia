package across

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// memberEndpoint reports whether wiring endpoint e names a member of an argument (catalog.Endpoint.Field, one level,
// the value at it: no memory below the argument, no part of the member) — an options object's handler, path or method:
// KafkaJS's run({eachMessage}), Fastify's route({url, method, handler}), Temporal's Worker.create({activities}).
func memberEndpoint(e catalog.Endpoint) bool {
	return e.Kind == model.PositionArg && e.Field != "" && strings.IndexByte(e.Field, '.') < 0 && !e.Below &&
		e.Part == catalog.PartWhole && e.Inner == catalog.PartWhole
}

// memberWrite is the write giving member e of the argument call op i passes (memberEndpoint) when that argument is
// an object literal written at the call (an object no other code holds before the call is made, so the literal's
// writes are every value the member can have there): the field write of that name (its value is operand slot 2).
// decided is false when the argument is no literal of the call (an object made elsewhere, which other code may
// change), or when the literal may give the member by a form that names no field (a spread of another object, a
// computed key); found false, decided, when the literal gives no such member: the registration names nothing.
func (a *fn) memberWrite(i int, e catalog.Endpoint) (write int, found, decided bool) {
	slots := a.operandSlots(i, catalog.Endpoint{Kind: e.Kind, Index: e.Index, Keyword: e.Keyword}, &catalog.Summary{Params: e.Index + 1})
	if len(slots) != 1 {
		return 0, false, false
	}
	x := a.operand(i, slots[0])
	if !a.valid(x) || a.b.Ops.Kind[x] != model.OpConstructObject {
		return 0, false, false
	}
	return a.literalMember(x, e.Field)
}

// literalMember is the field write giving member name of the object literal op lit (its value is the write's operand
// slot 2): decided false when the literal may give the member by a form that names no field (a spread of another
// object, a computed key) or writes it twice (the later write's value is the member's, which order decides); found
// false, decided, when it writes no such member.
func (a *fn) literalMember(lit model.Operand, name string) (write int, found, decided bool) {
	o := &a.b.Ops
	write = -1
	for j, k := range o.Kind {
		a.w.Add(1)
		switch {
		case o.A[j] != lit:
		case k == model.OpCopyMembers || k == model.OpElemWrite:
			return 0, false, false
		case k == model.OpFieldWrite && a.fieldName(o.B[j]) == name:
			if write >= 0 {
				return 0, false, false
			}
			write = j
		}
	}
	if write < 0 {
		return 0, false, true
	}
	return write, true, true
}

// fieldName is the name of the field symbol operand s names ("" for none).
func (a *fn) fieldName(s model.Operand) string {
	if s == model.NoOperand || int(s) >= len(a.b.Syms.Kind) {
		return ""
	}
	return a.str(a.b.Syms.Name[model.SymIx(s)])
}

// memberString is the constant string member e of the argument call op i passes gives (memberWrite), with whether it
// is one.
func (a *fn) memberString(i int, e catalog.Endpoint) (string, bool) {
	w, found, decided := a.memberWrite(i, e)
	if !found || !decided {
		return "", false
	}
	return a.constString(a.b.Ops.C[w])
}

// memberHandlerItems adds, for a registration rule whose handler is a member of an argument (memberEndpoint), its
// items at call op i: the member's one value is the handler (its completeness and callable as an operand's,
// itemCompleteness at the literal's write), registered at the call (no operand slot of the call holds it: the item
// names its callable). ok false when the argument does not decide the member (memberWrite): the caller makes the
// item no slot holds (Open, NotBuilt). A literal with no such member registers nothing.
func (a *fn) memberHandlerItems(i int, it wiringItem, wr catalog.Wiring, methods []model.RequestMethod, open, uncheckedWhy model.Reason,
	out []wiringItem) ([]wiringItem, bool) {
	w, found, decided := a.memberWrite(i, *wr.Handler)
	if !decided {
		return out, false
	}
	if !found || it.kind == model.ItemRegister && a.nilConstant(a.b.Ops.C[w]) {
		return out, true
	}
	for _, m := range methods {
		a.w.Add(1)
		x := it
		x.method = m
		x.compl, x.reason, x.callable = a.itemCompleteness(i, x.routerSlot, w, 2, open)
		x.compl, x.reason = openFor(x.compl, x.reason, uncheckedWhy)
		out = append(out, x)
	}
	return out, true
}
