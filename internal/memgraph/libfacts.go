package memgraph

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Library facts on answers: a library call's value node carries, as attributes,
// what the catalogue rule stored at the call states (model.AcrossLibrary, model.AcrossLibraryFacts) and why the
// index holds no rule or no whole rule for it (model.AcrossGaps). Each is one stored row written as text; nothing is
// computed beyond naming the row's positions.
//   - libHop: one hop of the rule ("result 0 ← argument 0 (Copy, Value)", "writes through argument 1 ← argument 0").
//   - libFact: one guarantee of the rule ("Len of result 0 Le argument 1").
//     Also what the rule says of the option that has a write synced (syncText: "synced before it returns where Sync of
//     argument 2 is true").
//   - libWait: a constant the rule states of how long the call waits: a limit in seconds ("EffectWaitConnect 30"), or the
//     package variable whose members may limit it ("EffectWaitOwner net/http.DefaultClient").
//   - libGap: the call's gap row's reason (no rule, or the rule is not complete: its hops are known candidates only).

// The values of the libResult attribute.
const (
	libResultOperand  = 1
	libResultRejected = 2
)

// libResult is what the rows a library call's rule stored at the call say its result is, where they say one thing (a
// held attribute, so a question may ask it; libResultOf): operand — an operand as passed; rejected — made at the call
// and rejected. A call whose rows say anything else carries no value.
func init() {
	registerAttrs(&heldAttr{Name: "libResult", Carriers: kinds(KindValue),
		Vocab: func() map[string]uint32 {
			return map[string]uint32{"operand": libResultOperand, "rejected": libResultRejected}
		},
		Valid: func(v uint32) bool { return v == libResultOperand || v == libResultRejected },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			f, i, ok := gr.opOf(n)
			if !ok || f.x == nil || f.b.Ops.Kind[i] != model.OpCall {
				return
			}
			for k := range f.x.Gaps.Op {
				if uint32(f.x.Gaps.Op[k]) == i {
					return // the rule is not whole: its rows are candidates, never all it does
				}
			}
			l := &f.x.Library
			var rows []int
			for k := range l.Call {
				if uint32(l.Call[k]) == i {
					rows = append(rows, k)
				}
			}
			if v := libResultOf(l, rows); v != 0 {
				visit(v)
			}
		}})
}

// libResultOf is what library rows rows of l (the rows of one call) say the call's result 0 is: libResultRejected
// when they are a made result row and rejection rows below that result (model.LibRejection), nothing else
// (Promise.reject: the result settles to no value, awaiting it raises its rejection); libResultOperand when every row
// into the result's own value copies an operand's value (Promise.resolve: a promise passed is the result); 0
// otherwise. A part store or a row below the result (a promise's fulfilled value, its rejection) states what the
// result holds, not what it is; an invocation or a write through an operand says nothing of it.
func libResultOf(l *model.AcrossLibrary, rows []int) uint32 {
	made, rejected, other := false, false, false
	for _, r := range rows {
		switch {
		case l.End[r] != model.EndResult || l.To[r] != 0:
			other = true
		case l.From[r] == model.NoIndex && l.Pass[r] == model.PassMade:
			made = true
		case l.Flags[r]&model.LibRejection != 0 && l.Flags[r]&model.LibBelowResult != 0:
			rejected = true
		default:
			other = true
		}
	}
	if made && rejected && !other {
		return libResultRejected
	}
	copies := false
	for _, r := range rows {
		into := l.To[r] == 0 && (l.End[r] == model.EndResult || l.End[r] == model.EndCallbackResult && l.Flags[r]&model.LibToMemory == 0)
		if !into || l.Flags[r]&model.LibBelowResult != 0 || model.PartStore(l.End[r], l.Flags[r]) {
			continue
		}
		if l.End[r] != model.EndResult || l.From[r] == model.NoIndex || l.How[r] != model.HowCopy || l.Pass[r] != model.PassValue ||
			l.Flags[r]&model.LibFresh != 0 {
			return 0
		}
		copies = true
	}
	if copies {
		return libResultOperand
	}
	return 0
}

// statedWaits are the roles whose constant a rule may state with no operand: a limit the library sets itself, in seconds,
// and the package variable whose members may limit the call (attribute libWait).
var statedWaits = []model.EffectRole{model.EffectWaitConnect, model.EffectWaitSilence, model.EffectWaitOwner}

// libraryAttrs are the library-fact attributes of op of f: none unless it is a call.
func libraryAttrs(f *fnInfo, op uint32) []query.Attr {
	if k := f.b.Ops.Kind[op]; f.x == nil || k != model.OpCall && k != model.OpOpaqueCall {
		return nil
	}
	var out []query.Attr
	l := &f.x.Library
	for k := range l.Call {
		if uint32(l.Call[k]) == op {
			out = append(out, query.Attr{Name: "libHop", Value: hopText(l, k)})
		}
	}
	fs := &f.x.LibFacts
	for k := range fs.Call {
		if uint32(fs.Call[k]) == op {
			out = append(out, query.Attr{Name: "libFact", Value: factText(fs, &f.x.FactConds, &f.x.Strings, k)})
		}
	}
	e := &f.x.Effects
	stated := map[string]bool{} // a row per label of the rule: each constant once
	for k := range e.Call {
		if uint32(e.Call[k]) != op {
			continue
		}
		if text := syncText(e, &f.x.Strings, k); text != "" && !stated[text] {
			stated[text] = true
			out = append(out, query.Attr{Name: "libFact", Value: text})
		}
		if e.Operand[k] != model.NoIndex || e.Field[k] == model.NoStr || !slices.Contains(statedWaits, e.Role[k]) {
			continue
		}
		if text := e.Role[k].String() + " " + f.x.Strings.At(e.Field[k]); !stated[text] {
			stated[text] = true
			out = append(out, query.Attr{Name: "libWait", Value: text})
		}
	}
	g := &f.x.Gaps
	for k := range g.Op {
		if uint32(g.Op[k]) == op {
			out = append(out, query.Attr{Name: "libGap", Value: g.Reason[k].String()})
		}
	}
	return out
}

// syncTexts are the facts of the option that has a write synced, by the role that states each: %s is the member the role names of
// an operand, by its whole name, and the operand, or the constant the rule states.
var syncTexts = map[model.EffectRole]string{
	model.EffectSyncOption:     "synced before it returns where %s is true",
	model.EffectNoSyncOption:   "no write of the store is synced where %s is true",
	model.EffectSyncVariable:   "synced before it returns with %s",
	model.EffectNoSyncVariable: "not synced before it returns with %s",
	model.EffectNilOptionsSync: "synced before it returns where its options are nil",
	model.EffectFillsBatch:     "only fills a batch: the call that commits it writes",
}

// syncText is effect row k as such a fact; "" where its role is none of them.
func syncText(e *model.EffectOperands, strs *model.Strings, k int) string {
	text := syncTexts[e.Role[k]]
	if e.Field[k] == model.NoStr {
		return text
	}
	of := strs.At(e.Field[k])
	if e.Operand[k] != model.NoIndex {
		of += " of " + slotText(e.Operand[k])
	}
	return strings.Replace(text, "%s", of, 1)
}

// slotText names an operand slot of a call: the receiver, or argument i (slot 3+i).
func slotText(s uint32) string {
	switch {
	case s == model.NoIndex:
		return "no input"
	case s == 1 || s == 2:
		return "the receiver"
	case s >= 3:
		return "argument " + strconv.Itoa(int(s-3))
	}
	return "the callee"
}

// hopText is row k of the rule's hops as text.
// belowText is target (a result or an operand) as a row of flags reaches it: below it (LibBelowResult), in its
// rejection cell or another declared cell (LibFieldPath, LibRejection), in its elements or keys (LibPartElem,
// LibPartKey): "the rejection cell below result 0", "the elements below result 0".
func belowText(flags model.LibraryFlags, target string) string {
	t := target
	of := "of "
	if flags&model.LibBelowResult != 0 {
		t, of = "below "+t, ""
	}
	switch {
	case flags&model.LibRejection != 0:
		t, of = "the rejection cell "+of+t, "of "
	case flags&model.LibFieldPath != 0:
		t, of = "a declared cell "+of+t, "of "
	}
	switch {
	case flags&model.LibPartElem != 0:
		t = "the elements " + of + t
	case flags&model.LibPartKey != 0:
		t = "the keys " + of + t
	}
	return t
}

func hopText(l *model.AcrossLibrary, k int) string {
	from := slotText(l.From[k])
	if l.Pass[k] == model.PassExternal {
		from = "outside the program (" + l.Source[k].String() + ")"
	}
	if l.Pass[k] == model.PassAbsent {
		from = "the absent " + slotText(l.From[k])
	}
	how := fmt.Sprintf("(%s, %s)", l.How[k], l.Pass[k])
	switch l.End[k] {
	case model.EndResult:
		return fmt.Sprintf("%s ← %s %s", belowText(l.Flags[k], "result "+strconv.Itoa(int(l.To[k]))), from, how)
	case model.EndMemory:
		if t := belowText(l.Flags[k]|model.LibBelowResult, slotText(l.To[k])); l.Flags[k]&(model.LibPartElem|model.LibPartKey|model.LibFieldPath) != 0 {
			return fmt.Sprintf("writes %s ← %s %s", t, from, how)
		}
		return fmt.Sprintf("writes through %s ← %s %s", slotText(l.To[k]), from, how)
	case model.EndRead:
		return fmt.Sprintf("reads %s", belowText(l.Flags[k]|model.LibBelowResult, slotText(l.From[k])))
	case model.EndIndex:
		return fmt.Sprintf("the index object in result %d's elements ← %s %s", l.To[k], from, how)
	case model.EndCallback:
		if l.InvokesMember(k) {
			return "invokes the function in a member of " + slotText(l.To[k])
		}
		return "invokes the function in " + slotText(l.To[k])
	case model.EndMethod:
		return "calls a method of " + slotText(l.To[k])
	case model.EndCallbackParam:
		return fmt.Sprintf("parameter %d of the function in %s ← %s %s", l.Slot[k], slotText(l.To[k]), from, how)
	case model.EndCallbackResult:
		to := "the library"
		switch {
		case l.To[k] == model.NoIndex:
		case l.Flags[k]&model.LibToMemory != 0:
			to = "writes through " + slotText(l.To[k])
		case l.Flags[k]&model.LibBelowResult != 0:
			to = belowText(l.Flags[k], "result "+strconv.Itoa(int(l.To[k])))
		default:
			to = "result " + strconv.Itoa(int(l.To[k]))
		}
		if l.Flags[k]&model.LibRaised != 0 {
			if l.To[k] == model.NoIndex {
				to = "out of the call"
			}
			return fmt.Sprintf("%s ← what the function in %s raises", to, from)
		}
		return fmt.Sprintf("%s ← result %d of the function in %s", to, l.Slot[k], from)
	case model.LibraryEndInvalid:
	}
	return fmt.Sprintf("%s ← %s %s", l.End[k], from, how) // never stored (model: LibraryEndInvalid)
}

// positionText names a fact's position: a result slot, a parameter of the function an operand holds, or an operand
// slot.
func positionText(end model.LibraryEnd, slot, param uint32) string {
	if end == model.EndResult {
		return "result " + strconv.Itoa(int(slot))
	}
	if end == model.EndCallbackParam {
		return fmt.Sprintf("parameter %d of the function in %s", param, slotText(slot))
	}
	return slotText(slot)
}

// factWord is a fact's measure or comparison as the schema writes it (Value, Len, Le, …): its enum name without the
// enum's prefix.
func factWord(v fmt.Stringer) string { return strings.TrimPrefix(v.String(), "Fact") }

// factText is row k of the rule's facts as text, with the conditions it holds under: "Value of result 0 Ne 0 when
// Value of result 1 Eq 0". A side about a field below its position says so: it states nothing of the position itself.
func factText(fs *model.AcrossLibraryFacts, conds *model.AcrossFactConds, strs *model.Strings, k int) string {
	var right string
	if fs.FromEnd[k] != model.LibraryEndInvalid {
		right = fmt.Sprintf("%s of %s", factWord(fs.FromMeasure[k]), fieldBelow(positionText(fs.FromEnd[k], fs.FromSlot[k], 0), fs.FromField[k]))
		if fs.Divide[k] != 0 {
			right += fmt.Sprintf(" / %d", fs.Divide[k])
		}
		if fs.Add[k] != 0 {
			right += fmt.Sprintf(" + %d", fs.Add[k])
		}
		if fs.Before[k] == 1 {
			right += " (before the call)"
		}
	} else {
		right = literalText(fs.LitText[k], fs.Lit[k], strs)
	}
	out := fmt.Sprintf("%s of %s %s %s", factWord(fs.Measure[k]), fieldBelow(positionText(fs.End[k], fs.Slot[k], fs.Param[k]), fs.Field[k]), factWord(fs.Op[k]), right)
	when := make([]string, 0, fs.When[k].N)
	for c := fs.When[k].Off; c < fs.When[k].Off+fs.When[k].N; c++ {
		when = append(when, fmt.Sprintf("%s of %s %s %s", factWord(conds.Measure[c]), positionText(conds.End[c], conds.Slot[c], 0),
			factWord(conds.Op[c]), literalText(conds.LitText[c], conds.Lit[c], strs)))
	}
	if len(when) > 0 {
		out += " when " + strings.Join(when, " and ")
	}
	return out
}

// fieldBelow is the position, or a field below it where the rule names one.
func fieldBelow(position string, field model.KeyHash) string {
	if field == (model.KeyHash{}) {
		return position
	}
	return "a field of " + position
}

// literalText is a fact's literal: a string quoted, else the number (a boolean's 0 or 1).
func literalText(text model.StrIx, number int64, strs *model.Strings) string {
	if text != model.NoStr {
		return strconv.Quote(strs.At(text))
	}
	return strconv.FormatInt(number, 10)
}
