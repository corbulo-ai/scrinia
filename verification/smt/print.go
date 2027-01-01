// Package smt puts the questions of package function to an engine that reads SMT-LIB, and reads its answer. It prints
// the model and adds nothing of its own: what a value may be, how its numbers wrap and what decides a way is the model's.
package smt

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/function"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// printer prints one question. A whole number with a width is a bit vector; one without, an integer; any other number a
// real beside the truth that it is none (NaN), and a value of any kind a real beside that, the truth that it is a number and
// the one that it is nothing.
type printer struct {
	function.Question
	out     strings.Builder
	values  map[int]term
	reached map[int]string // of a block: that control comes to its start
	ways    []int          // the blocks whose way is chosen
	stops   bool           // whether the truth that this build stops at an overflow is declared
	reasons bool           // whether the engine is to say which of the values given an answer rests on
	free    []int          // the values that may have more than one result
}

// term is a value as printed.
type term struct {
	kind   function.Kind
	is     string // the truth, or the number
	bits   int    // of a whole number, 0 for none
	signed bool
	none   string   // of a Number and an Other: that it is no number (NaN)
	number string   // of an Other: that it is a number, NaN too
	may    bool     // of an Other: it may be nothing (null, nil)
	empty  string   // of an Other: that it is nothing
	over   string   // that its overflow is one, "" where it has none
	whole  *big.Int // of a constant whole number
	near   float64  // of a constant that is no exact narrow floating number: what it is about
}

// script is the question as commands that end before the engine is asked, and what to ask it for after.
func script(q function.Question) (*printer, error) {
	p := &printer{Question: q, values: map[int]term{}, reached: map[int]string{}}
	if p.reasons = q.Always && len(q.Given) > 0; p.reasons {
		p.line("(set-option :produce-unsat-cores true)")
	}
	fails, err := p.fails()
	if err != nil {
		return nil, err
	}
	// What the place divides are numbers: without that it does not fail in this way.
	for _, v := range q.Place.Numbers {
		t, err := p.value(v)
		if err != nil {
			return nil, err
		}
		if t.kind == function.Other && !q.Place.ByNoNumber {
			p.line("(assert %s)", t.number)
		}
	}
	for _, v := range slices.Sorted(maps.Keys(q.Given)) {
		if err := p.given(v, q.Given[v]); err != nil {
			return nil, err
		}
	}
	if q.Always {
		fails = "(not " + fails + ")"
	}
	if p.reasons {
		p.supposed(asked, fails)
		return p, nil
	}
	p.line("(assert %s)", fails)
	return p, nil
}

func (p *printer) line(format string, args ...any) { fmt.Fprintf(&p.out, format+"\n", args...) }

// fails is that control comes to the place and it fails.
func (p *printer) fails() (string, error) {
	reached, err := p.reach(p.Place.Block)
	if err != nil {
		return "", err
	}
	past, err := p.past(p.Place.Block, p.Of.Blocks[p.Place.Block].Runs[:p.Place.Past])
	if err != nil {
		return "", err
	}
	t, err := p.truth(p.Place.If)
	return and(append([]string{reached, t}, past...)...), err
}

// past are the truths that control comes past the values of the block, and past what fails in it.
func (p *printer) past(block int, runs []int) ([]string, error) {
	var out []string
	for _, v := range p.Passed(block) {
		t, err := p.truth(v)
		if err != nil {
			return nil, err
		}
		out = append(out, "(not "+t+")")
	}
	for _, v := range runs {
		t, err := p.value(v)
		if err != nil {
			return nil, err
		}
		switch overflow := p.Of.Values[v].Overflow; overflow {
		case function.Stops:
			out = append(out, "(not "+t.over+")")
		case function.WrapsStops:
			out = append(out, "(not "+p.stopping(v, t)+")")
		default:
			return nil, fmt.Errorf("the value %d stops nothing: its overflow is %q", v, overflow)
		}
	}
	return out, nil
}

// stopping is that the value stops control for want of room: whether one does is for the build to say, and the same everywhere in it.
func (p *printer) stopping(v int, t term) string {
	if !p.stops {
		p.stops = true
		p.line("(declare-const stops Bool)")
	}
	p.leavesOpen(v)
	return "(and stops " + t.over + ")"
}

// reach is that control comes to the start of the block. For a failure that may be, the way it came by is chosen, for
// it came by one; to ask whether it always fails, it is the way that the truths decide.
func (p *printer) reach(block int) (string, error) {
	if r, ok := p.reached[block]; ok {
		return r, nil
	}
	in := p.Of.Blocks[block].In
	if len(in) == 0 {
		return "true", nil
	}
	var ways []string
	for i, w := range in {
		taken := []string{}
		switch {
		case p.Always && (w.From == function.Nowhere || w.MayRaise):
			taken = append(taken, "false")
		case !p.Always && len(in) > 1:
			taken = append(taken, "(= way"+strconv.Itoa(block)+" "+strconv.Itoa(i)+")")
		}
		if w.From != function.Nowhere {
			from, err := p.reach(w.From)
			if err != nil {
				return "", err
			}
			taken = append(taken, from)
			if !w.MayRaise {
				past, err := p.past(w.From, p.Of.Blocks[w.From].Runs)
				if err != nil {
					return "", err
				}
				taken = append(taken, past...)
			}
		}
		if w.When != function.Always {
			t, err := p.truth(w.When)
			if err != nil {
				return "", err
			}
			if !w.Is {
				t = "(not " + t + ")"
			}
			if to, came := p.Left[w.From]; p.Always && w.Past && (!came || to == block) { // taken for granted
				p.line("(assert (=> %s %s))", and(taken...), t)
				t = "true"
			}
			taken = append(taken, t)
		}
		ways = append(ways, and(taken...))
	}
	if len(ways) > 1 {
		p.choose(block)
		for i, w := range ways {
			p.line("(define-fun came%d.%d () Bool %s)", block, i, w)
			ways[i] = fmt.Sprintf("came%d.%d", block, i)
		}
	}
	name := "reached" + strconv.Itoa(block)
	p.line("(define-fun %s () Bool %s)", name, or(ways...))
	p.reached[block] = name
	return name, nil
}

// choose declares the way into the block, where one is chosen.
func (p *printer) choose(block int) {
	if !p.Always && !slices.Contains(p.ways, block) {
		p.ways = append(p.ways, block)
		p.line("(declare-const way%d Int)", block)
		p.line("(assert (and (<= 0 way%d) (< way%d %d)))", block, block, len(p.Of.Blocks[block].In))
	}
}

func and(ts ...string) string { return joined("and", "true", ts) }
func or(ts ...string) string  { return joined("or", "false", ts) }

func joined(by, empty string, ts []string) string {
	ts = slices.DeleteFunc(slices.Clone(ts), func(t string) bool { return t == empty })
	switch len(ts) {
	case 0:
		return empty
	case 1:
		return ts[0]
	}
	return "(" + by + " " + strings.Join(ts, " ") + ")"
}

func (p *printer) truth(v int) (string, error) {
	t, err := p.value(v)
	if err == nil && t.kind != function.Truth {
		err = fmt.Errorf("the value %d is a %s, no truth", v, t.kind)
	}
	return t.is, err
}

// width is the width of the domain in this question, 0 for none.
func (p *printer) width(of function.Domain) (int, error) {
	switch len(of.Bits) {
	case 0:
		return 0, nil
	case 1:
		return of.Bits[0], nil
	}
	if !slices.Contains(of.Bits, p.Bits) {
		return 0, fmt.Errorf("the question is for %d bits, and the value has %v", p.Bits, of.Bits)
	}
	return p.Bits, nil
}

// value prints what the value is computed from and then the value, once.
func (p *printer) value(at int) (term, error) {
	if t, ok := p.values[at]; ok {
		return t, nil
	}
	t, err := p.printed(at)
	if err != nil {
		return t, fmt.Errorf("the value %d (%s): %w", at, p.Of.Values[at].Does, err)
	}
	p.values[at] = t
	return t, nil
}

func (p *printer) printed(at int) (term, error) {
	v := p.Of.Values[at]
	if slices.Contains(p.Open, at) {
		v = function.Value{Does: function.Unknown, Of: v.Of}
	}
	bits, err := p.width(v.Of)
	if err != nil {
		return term{}, err
	}
	t := term{kind: v.Of.Kind, bits: bits, signed: v.Of.Signed, may: v.Of.Nothing}
	switch v.Does {
	case function.Constant:
		return p.constant(at, t, v.Constant)
	case function.Parameter, function.Unknown, function.Length, function.KeyOf, function.AtLeast, function.AtMost:
		if v.Cause == function.WhichOne && p.Sure {
			t.is = "true"
			return t, nil
		}
		t = p.declared(name(at), t)
		p.leavesOpen(at)
		if v.Does == function.Length {
			p.line("(assert %s)", p.compare(function.Ge, t, p.number(t, p.shortest(v))))
			return t, p.counted(v, t)
		}
		switch v.Does {
		case function.KeyOf:
			return t, p.below(v, t)
		case function.AtLeast, function.AtMost:
			from, err := p.value(v.Args[0])
			if err != nil {
				return t, err
			}
			p.line("(assert %s)", p.compare(map[function.Operation]function.Operation{function.AtLeast: function.Ge, function.AtMost: function.Le}[v.Does], t, from))
		}
		return t, nil
	case function.Default:
		t.kind = function.NoNumber
		return p.constant(at, t, model.Nothing)
	case function.Meet:
		return p.met(at, v, t)
	}
	args := make([]term, 0, len(v.Args))
	for _, x := range v.Args {
		a, err := p.value(x)
		if err != nil {
			return t, err
		}
		args = append(args, a)
	}
	return p.computed(at, v, t, args)
}

// counted says of the length t what is known of it: what is nothing has no elements.
func (p *printer) counted(v function.Value, t term) error {
	if len(v.Args) == 0 {
		return nil
	}
	in, err := p.value(v.Args[0])
	if err != nil {
		return err
	}
	if none := falseOr(in.empty); none != "false" {
		p.line("(assert (=> %s %s))", none, p.compare(function.Eq, t, p.number(t, 0)))
	}
	return nil
}

// below says of the key t of a loop that it is from 0 on and below what the keys are below, where the loop goes on.
func (p *printer) below(v function.Value, t term) error {
	goes, err := p.truth(v.Args[0])
	if err != nil {
		return err
	}
	most, err := p.value(v.Args[1])
	if err != nil {
		return err
	}
	if t.kind != function.Whole || most.kind != function.Whole {
		return fmt.Errorf("a key that is a %s below a %s", t.kind, most.kind)
	}
	p.line("(assert (=> %s %s))", goes, and(p.compare(function.Ge, t, p.number(t, 0)), p.compare(function.Lt, t, most)))
	return nil
}

// shortest is the least length of what the Length v is of: a text that is known and not empty has one above 0. A constant
// that is no text may be nothing, which has the length 0.
func (p *printer) shortest(v function.Value) int64 {
	if len(v.Args) > 0 {
		if of := p.Of.Values[v.Args[0]]; of.Does == function.Constant && of.Of.Kind == function.NoNumber && of.Constant != "" && of.Constant != model.Nothing {
			return 1
		}
	}
	return 0
}

func name(at int) string { return "v" + strconv.Itoa(at) }

// leavesOpen says that the value may have more than one result, so that an answer tells which.
func (p *printer) leavesOpen(at int) {
	if !slices.Contains(p.free, at) {
		p.free = append(p.free, at)
	}
}

// declared is a value of the kind of t of which nothing else is known.
func (p *printer) declared(name string, t term) term {
	t.is = name
	p.line("(declare-const %s %s)", name, t.sort())
	if t.kind == function.Number || t.kind == function.Other || t.kind == function.NoNumber {
		t.none = name + ".none"
		p.line("(declare-const %s Bool)", t.none)
	}
	switch t.kind {
	case function.Other:
		t.number = name + ".number"
		p.line("(declare-const %s Bool)", t.number)
	case function.NoNumber:
		t.kind, t.number = function.Other, "false"
	}
	if t.empty = "false"; t.kind == function.Other && t.may {
		t.empty = name + ".nothing"
		p.line("(declare-const %s Bool)", t.empty)
		p.line("(assert (not %s))", and(t.empty, t.number)) // no number is nothing
	}
	return t
}

func (t term) sort() string {
	switch {
	case t.kind == function.Truth:
		return "Bool"
	case t.kind == function.Whole && t.bits == 0:
		return "Int"
	case t.kind == function.Whole:
		return "(_ BitVec " + strconv.Itoa(t.bits) + ")"
	}
	return "Real"
}

// constant is the constant s of the kind of t.
func (p *printer) constant(at int, t term, s string) (term, error) {
	t.may, t.empty = false, "false"
	switch t.kind {
	case function.Truth:
		t.is = s
		if s != "true" && s != "false" {
			return t, fmt.Errorf("%q is no truth", s)
		}
		return t, nil
	case function.Whole:
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			return t, fmt.Errorf("%q is no whole number", s)
		}
		t.is, t.whole = whole(t, n), n
		return t, nil
	case function.NoNumber:
		t.kind, t.is, t.none, t.number, t.empty = function.Other, decimal(new(big.Rat)), "false", "false", strconv.FormatBool(s == model.Nothing)
		return t, nil
	}
	// A floating number is the nearest one to what is written, which may be 0 where that is not.
	near, err := strconv.ParseFloat(s, 64)
	number := new(big.Rat).SetFloat64(near)
	if number == nil || errors.Is(err, strconv.ErrSyntax) { // it has no value that this reads
		p.leavesOpen(at)
		return p.declared(name(at), t), nil
	}
	t.is, t.none = decimal(number), "false"
	if float64(float32(near)) != near {
		p.leavesOpen(at)
		t.near, t.is = near, p.about(name(at), near)
	}
	if t.kind == function.Other { // that it reads as a number does not say that it is one
		t.number = name(at) + ".number"
		p.line("(declare-const %s Bool)", t.number)
	}
	return t, nil
}

// number is the whole number n in the sort of t.
func (p *printer) number(t term, n int64) term {
	t.is = whole(t, big.NewInt(n))
	return t
}

func whole(t term, n *big.Int) string {
	if t.bits > 0 {
		if n.Sign() < 0 {
			n = new(big.Int).Add(n, new(big.Int).Lsh(big.NewInt(1), uint(t.bits)))
		}
		return "(_ bv" + n.String() + " " + strconv.Itoa(t.bits) + ")"
	}
	if n.Sign() < 0 {
		return "(- " + new(big.Int).Neg(n).String() + ")"
	}
	return n.String()
}

// decimal is a number that has an end as decimals, which every floating one has.
func decimal(r *big.Rat) string {
	digits, _ := r.FloatPrec()
	out := new(big.Rat).Abs(r).FloatString(max(digits, 1))
	if r.Sign() < 0 {
		out = "(- " + out + ")"
	}
	return out
}

// met is the value that came by the way control took into the block.
func (p *printer) met(at int, v function.Value, t term) (term, error) {
	if len(v.Args) != len(p.Of.Blocks[v.Block].In) {
		return t, fmt.Errorf("%d values for %d ways", len(v.Args), len(p.Of.Blocks[v.Block].In))
	}
	if p.Always {
		if _, err := p.reach(v.Block); err != nil {
			return t, err
		}
	}
	p.choose(v.Block)
	var out term
	for i, x := range slices.Backward(v.Args) {
		a, err := p.value(x)
		if err != nil {
			return t, err
		}
		if a, err = p.in(a, t); err != nil {
			return t, err
		}
		if i == len(v.Args)-1 {
			out = a
			continue
		}
		came := fmt.Sprintf("(= way%d %d)", v.Block, i)
		if p.Always {
			came = fmt.Sprintf("came%d.%d", v.Block, i)
		}
		out = chosen(came, a, out)
	}
	return p.define(at, out), nil
}

// in is the value a in the kind of t, which is a's or that of anything.
func (p *printer) in(a, t term) (term, error) {
	a.over, a.whole, a.near, a.empty = "", nil, 0, falseOr(a.empty)
	if t.kind != function.Other && t.kind != function.NoNumber {
		if a.kind != t.kind || a.bits != t.bits || a.signed != t.signed {
			return a, fmt.Errorf("a %s of %d bits is no %s of %d", a.kind, a.bits, t.kind, t.bits)
		}
		return a, nil
	}
	a.is = asReal(a)
	switch a.kind {
	case function.Truth: // where a truth counts as a number, it is 1 or 0
		a.none, a.number = "false", "true"
	case function.Whole:
		a.none, a.number = "false", "true"
	case function.Number:
		a.number = "true"
	}
	a.kind, a.bits, a.signed = function.Other, 0, false
	return a, nil
}

// asReal is the number a as a real.
func asReal(a term) string {
	switch {
	case a.kind == function.Truth:
		return "(ite " + a.is + " " + decimal(big.NewRat(1, 1)) + " " + decimal(new(big.Rat)) + ")"
	case a.kind == function.Whole && a.bits > 0:
		return "(to_real " + integer(a) + ")"
	case a.kind == function.Whole:
		return "(to_real " + a.is + ")"
	}
	return a.is
}

// integer is the whole number a as one without a width.
func integer(a term) string {
	switch {
	case a.whole != nil:
		return whole(term{}, a.whole)
	case a.bits > 0:
		return "(" + a.either("s", "u") + "bv_to_int " + a.is + ")"
	}
	return a.is
}

// either is the word for a signed number or that for another.
func (t term) either(signed, unsigned string) string {
	if t.signed {
		return signed
	}
	return unsigned
}

func chosen(when string, a, b term) term {
	pick := func(x, y string) string {
		if x == y {
			return x
		}
		return "(ite " + when + " " + x + " " + y + ")"
	}
	a.is, a.none, a.number, a.empty = pick(a.is, b.is), pick(a.none, b.none), pick(a.number, b.number), pick(a.empty, b.empty)
	return a
}

// define gives the value its name.
func (p *printer) define(at int, t term) term {
	part := func(suffix, sort, is string) string {
		if is == "" || is == "true" || is == "false" {
			return is
		}
		p.line("(define-fun %s%s () %s %s)", name(at), suffix, sort, is)
		return name(at) + suffix
	}
	t.over = part(".over", "Bool", t.over)
	t.none, t.number, t.empty = part(".none", "Bool", t.none), part(".number", "Bool", t.number), part(".nothing", "Bool", t.empty)
	t.is = part("", t.sort(), t.is)
	return t
}

// given holds the value to be the one an answer gave.
func (p *printer) given(v int, is string) error {
	t, err := p.value(v)
	if err != nil {
		return err
	}
	so, err := p.so(t, is)
	if err != nil {
		return err
	}
	if p.stops && p.Of.Values[v].Overflow == function.WrapsStops {
		so = and("(not stops)", so) // it has a result, so control came past it
	}
	if p.reasons {
		p.supposed(reason(v), so)
		return nil
	}
	p.line("(assert %s)", so)
	return nil
}

// supposed is what holds only in a question that names it: the next one may name less.
func (p *printer) supposed(name, so string) {
	p.line("(declare-const %s Bool)", name)
	p.line("(assert (=> %s %s))", name, so)
}

// check asks the engine; with reasons it names what is supposed.
func check(q function.Question, reasons bool) string {
	if !reasons {
		return "(check-sat)\n"
	}
	names := []string{asked}
	for _, v := range slices.Sorted(maps.Keys(q.Given)) {
		names = append(names, reason(v))
	}
	return "(check-sat-assuming (" + strings.Join(names, " ") + "))\n"
}

// less says whether the question is the one before with some of its values not given: then what was said for that one holds.
func less(q, before function.Question) bool {
	for v, is := range q.Given {
		if was, given := before.Given[v]; !given || was != is {
			return false
		}
	}
	of := before.Of == q.Of
	q.Given, before.Given = nil, nil
	return of && reflect.DeepEqual(q, before)
}

// reason is what the engine calls the value given of v where it says what an answer rests on.
func reason(v int) string { return reasonOf + strconv.Itoa(v) }

const reasonOf = "given"

// asked is the name of what is asked itself among the reasons.
const asked = "asked"

// so is that the value t is the one given.
func (p *printer) so(t term, is string) (string, error) {
	switch {
	case is == model.Nothing:
		return falseOr(t.empty), nil
	case is == function.NoNumberAtAll && t.number != "":
		return and("(not "+t.number+")", "(not "+falseOr(t.empty)+")"), nil
	case is == function.NotANumber && t.none != "":
		return and(t.none, cmp.Or(t.number, "true")), nil
	case t.kind == function.Truth && (is == "true" || is == "false"):
		return "(= " + t.is + " " + is + ")", nil
	case t.kind == function.Whole:
		n, ok := new(big.Int).SetString(is, 10)
		if !ok {
			return "", fmt.Errorf("%q is no whole number", is)
		}
		return "(= " + t.is + " " + whole(t, n) + ")", nil
	}
	n, ok := new(big.Rat).SetString(is)
	if !ok || t.none == "" {
		return "", errors.New("the value given is " + is)
	}
	of := func(n *big.Int) string { return decimal(new(big.Rat).SetInt(n)) } // a third has no end as decimals
	return and("(= (* "+t.is+" "+of(n.Denom())+") "+of(n.Num())+")", "(not "+t.none+")", cmp.Or(t.number, "true")), nil
}
