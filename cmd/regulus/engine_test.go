package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/verification/function"
	"github.com/corbulo-ai/scrinia/verification/smt"
)

// engine is the program the tests ask, from the environment.
func engine(t *testing.T) smt.Engine {
	t.Helper()
	path := os.Getenv("CORBULO_Z3")
	if path == "" {
		t.Skip("CORBULO_Z3 is not set: it is the path of the program Z3")
	}
	return smt.Engine{Path: path, Time: 10 * time.Second, Memory: 1 << 30}
}

// model is a function of one block whose place fails if its last value holds.
type model struct {
	function.Function
	runs []int
}

func (m *model) add(does function.Operation, of function.Domain, overflow function.Overflow, args ...int) int {
	m.Values = append(m.Values, function.Value{Does: does, Of: of, Args: args, Overflow: overflow})
	return len(m.Values) - 1
}

func (m *model) constant(of function.Domain, s string) int {
	m.Values = append(m.Values, function.Value{Does: function.Constant, Of: of, Constant: s})
	return len(m.Values) - 1
}

func (m *model) asks(truth int) function.Question {
	of := m.Function
	if of.Blocks == nil {
		of.Blocks = []function.Block{{ID: "entry", Runs: m.runs}}
	}
	return function.Question{Of: &of, Place: function.Failure{Place: "f:1", Block: len(of.Blocks) - 1, If: truth, Past: len(of.Blocks[len(of.Blocks)-1].Runs)}}
}

func verdict(t *testing.T, e smt.Engine, q function.Question) function.Verdict {
	t.Helper()
	a, err := e.Ask(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return a.Verdict
}

func bits(signed bool, widths ...int) function.Domain {
	return function.Domain{Kind: function.Whole, Bits: widths, Signed: signed}
}

var (
	truth   = function.Domain{Kind: function.Truth}
	number  = function.Domain{Kind: function.Number}
	other   = function.Domain{Kind: function.Other}
	endless = function.Domain{Kind: function.Whole, Signed: true}
	i8, u8  = bits(true, 8), bits(false, 8)
)

// TestValues: an operation on constants has the values given and no other. "any" is every value of the domain.
func TestValues(t *testing.T) {
	e := engine(t)
	for _, c := range []struct {
		does     function.Operation
		of       function.Domain
		overflow function.Overflow
		args     string
		is       string
	}{
		{function.Add, i8, function.Wraps, "100 27", "127"},
		{function.Add, i8, function.Wraps, "100 28", "-128"},
		{function.Add, u8, function.Wraps, "200 56", "0"},
		{function.Add, i8, function.AnyValue, "100 28", "any"},
		{function.Add, i8, function.AnyValue, "100 27", "127"},
		{function.Add, i8, function.WrapsStops, "100 28", "-128"},
		{function.Add, i8, function.Stops, "100 28", "any"}, // where control does not come past it
		{function.Add, endless, function.Never, "100 28", "128"},
		{function.Sub, u8, function.Wraps, "3 4", "255"},
		{function.Mul, i8, function.Wraps, "16 16", "0"},
		{function.Mul, u8, function.AnyValue, "16 16", "any"},
		{function.Neg, i8, function.Wraps, "-128", "-128"},
		{function.Neg, i8, function.AnyValue, "-128", "any"},
		{function.Neg, u8, function.Wraps, "1", "255"},
		// Rounded toward 0 or down: the graph does not say which.
		{function.Quo, i8, function.Wraps, "7 2", "3"},
		{function.Quo, i8, function.Wraps, "-7 2", "-3 -4"},
		{function.Quo, i8, function.Wraps, "7 -2", "-3 -4"},
		{function.Quo, i8, function.Wraps, "-7 -2", "3"},
		{function.Quo, i8, function.Wraps, "-6 2", "-3"},
		{function.Quo, i8, function.Wraps, "-1 2", "0 -1"},
		{function.Quo, i8, function.Wraps, "-128 -1", "-128"},
		{function.Quo, i8, function.AnyValue, "-128 -1", "any"},
		{function.Quo, i8, function.Wraps, "7 0", "any"},
		{function.Quo, u8, function.Wraps, "255 2", "127"},
		{function.Quo, u8, function.Wraps, "255 0", "any"},
		{function.Rem, i8, function.Never, "-7 2", "-1 1"},
		{function.Rem, i8, function.Never, "7 -2", "1 -1"},
		{function.Rem, i8, function.Never, "-7 -2", "-1"},
		{function.Rem, i8, function.Never, "7 0", "any"},
		{function.Rem, u8, function.Never, "7 4", "3"},
		{function.Rem, endless, function.Never, "7 3", "1"},
		{function.Rem, endless, function.Never, "-7 3", "-1 2"},
		{function.Rem, endless, function.Never, "7 -3", "1 -2"},
		{function.Rem, endless, function.Never, "-7 -3", "-1"},
		{function.Rem, endless, function.Never, "-6 3", "0"},
		{function.Rem, endless, function.Never, "7 0", "any"},
		{function.Min, i8, function.Never, "-1 1", "-1"},
		{function.Min, u8, function.Never, "255 1", "1"},
		{function.Max, endless, function.Never, "-1 1", "1"},
		{function.And, i8, function.Never, "-1 7", "7"},
		{function.Or, i8, function.Never, "8 1", "9"},
		{function.Xor, i8, function.Never, "5 5", "0"},
		{function.AndNot, i8, function.Never, "7 2", "5"},
		{function.Not, i8, function.Never, "0", "-1"},
		{function.Shl, i8, function.Wraps, "1 7", "-128"},
		{function.Shl, i8, function.Wraps, "3 7", "-128"},
		{function.Shl, i8, function.AnyValue, "3 7", "any"},
		{function.Shl, u8, function.AnyValue, "1 7", "128"},
		{function.Shr, i8, function.Never, "-128 7", "-1"},
		{function.Shr, u8, function.Never, "128 7", "1"},
		{function.UShr, i8, function.Never, "-128 7", "1"},
	} {
		t.Run(fmt.Sprintf("%s %s %v %s", c.does, c.args, c.of.Signed, c.overflow), func(t *testing.T) {
			t.Parallel()
			var m model
			var args []int
			for _, a := range strings.Fields(c.args) {
				args = append(args, m.constant(c.of, a))
			}
			at := m.add(c.does, c.of, c.overflow, args...)
			m.are(t, e, at, c.of, c.is)
		})
	}
}

// are checks that the value has the values given and no other.
func (m *model) are(t *testing.T, e smt.Engine, at int, of function.Domain, is string) {
	t.Helper()
	values := strings.Fields(is)
	if is == "any" {
		values = []string{"0", "77"}
	}
	none := m.constant(truth, "true")
	for _, v := range values {
		is := m.add(function.Eq, truth, "", at, m.constant(of, v))
		if got := verdict(t, e, m.asks(is)); got != function.Possible {
			t.Errorf("it is %s: %s", v, got)
		}
		none = m.add(function.Both, truth, "", none, m.add(function.Neither, truth, "", is))
	}
	want := function.Impossible
	if is == "any" {
		want = function.Possible
	}
	if got := verdict(t, e, m.asks(none)); got != want {
		t.Errorf("it is none of %v: %s", values, got)
	}
}

// TestResize: a whole number in another width.
func TestResize(t *testing.T) {
	e := engine(t)
	i16, u16 := bits(true, 16), bits(false, 16)
	for _, c := range []struct {
		from, to function.Domain
		overflow function.Overflow
		of, is   string
	}{
		{i16, i8, function.Wraps, "256", "0"},
		{i16, i8, function.Wraps, "255", "-1"},
		{i16, i8, function.AnyValue, "127", "127"},
		{i16, i8, function.AnyValue, "128", "any"},
		{i16, i8, function.Stops, "256", "any"},
		{i8, i16, function.AnyValue, "-1", "-1"},
		{i8, u16, function.Wraps, "-1", "65535"},
		{i8, u16, function.AnyValue, "-1", "any"},
		{u8, i16, function.AnyValue, "255", "255"},
		{u8, i8, function.Wraps, "255", "-1"},
		{u8, i8, function.AnyValue, "255", "any"},
		{i8, u8, function.AnyValue, "5", "5"},
	} {
		t.Run(fmt.Sprint(c.from, c.to, c.overflow, c.of), func(t *testing.T) {
			t.Parallel()
			var m model
			m.are(t, e, m.add(function.Resize, c.to, c.overflow, m.constant(c.from, c.of)), c.to, c.is)
		})
	}
}

// TestStopping: what stops at an overflow says that it was none only where control comes past it.
func TestStopping(t *testing.T) {
	e := engine(t)
	for _, c := range []struct {
		overflow      function.Overflow
		past          bool
		fails, always function.Verdict // the question whether it is 0, and whether 256 always gives 0
	}{
		{function.Stops, true, function.Impossible, function.Possible},
		{function.Stops, false, function.Possible, function.Possible},
		{function.WrapsStops, true, function.Possible, function.Possible},
		{function.WrapsStops, false, function.Possible, function.Impossible},
		{function.Wraps, false, function.Possible, function.Impossible},
	} {
		var m model
		n := m.add(function.Parameter, bits(true, 16), "")
		small := m.add(function.Resize, i8, c.overflow, n)
		if c.past {
			m.runs = []int{small}
		}
		zero := m.add(function.Eq, truth, "", small, m.constant(endless, "0"))
		is := m.add(function.Both, truth, "", zero, m.add(function.Ne, truth, "", n, m.constant(endless, "0")))
		if got := verdict(t, e, m.asks(is)); got != c.fails {
			t.Errorf("%s, past it %v: it may be 0: %s, want %s", c.overflow, c.past, got, c.fails)
		}
		q := m.asks(zero)
		q.Always, q.Given = true, map[int]string{n: "256"}
		if got := verdict(t, e, q); got != c.always {
			t.Errorf("%s, past it %v: 256 may give another: %s, want %s", c.overflow, c.past, got, c.always)
		}
	}
}

// TestNumbers: a floating number may be none, and then it is not equal to, below or above any; a value of any kind is
// compared as a number only where it is one.
func TestNumbers(t *testing.T) {
	e := engine(t)
	compares := []function.Operation{function.Eq, function.Lt, function.Le, function.Gt, function.Ge}
	none := func(m *model, x, y int, but ...function.Operation) int {
		all := m.constant(truth, "true")
		for _, does := range compares {
			if !slices.Contains(but, does) {
				all = m.add(function.Both, truth, "", all, m.add(function.Neither, truth, "", m.add(does, truth, "", x, y)))
			}
		}
		return all
	}
	for name, c := range map[string]struct {
		is   func(m *model) int
		want function.Verdict
	}{
		"a number compares in no way": {func(m *model) int {
			return none(m, m.add(function.Parameter, number, ""), m.constant(number, "1.5"))
		}, function.Possible},
		"a whole number does": {func(m *model) int {
			return none(m, m.add(function.Parameter, i8, ""), m.constant(number, "1.5"))
		}, function.Impossible},
		"a number differs from itself": {func(m *model) int {
			x := m.add(function.Parameter, number, "")
			return m.add(function.Ne, truth, "", x, x)
		}, function.Possible},
		"a whole number does not differ from itself": {func(m *model) int {
			x := m.add(function.Parameter, i8, "")
			return m.add(function.Ne, truth, "", x, x)
		}, function.Impossible},
		"what is above a number is one": {func(m *model) int {
			x, y := m.add(function.Parameter, number, ""), m.constant(number, "0")
			return m.add(function.Both, truth, "", m.add(function.Gt, truth, "", x, y), m.add(function.Eq, truth, "", x, y))
		}, function.Impossible},
		"what is not at most 0 may be none": {func(m *model) int {
			x, y := m.add(function.Parameter, number, ""), m.constant(number, "0")
			return m.add(function.Both, truth, "", m.add(function.Neither, truth, "", m.add(function.Le, truth, "", x, y)), m.add(function.Neither, truth, "", m.add(function.Gt, truth, "", x, y)))
		}, function.Possible},
		"a number between two whole ones": {func(m *model) int {
			x := m.add(function.Parameter, number, "")
			return m.add(function.Both, truth, "", m.add(function.Gt, truth, "", x, m.constant(i8, "0")), m.add(function.Lt, truth, "", x, m.constant(i8, "1")))
		}, function.Possible},
		"a text is above 0 and is not": {func(m *model) int {
			x, y := m.add(function.Unknown, other, ""), m.constant(endless, "0")
			return m.add(function.Both, truth, "", m.add(function.Gt, truth, "", x, y), m.add(function.Eq, truth, "", x, y))
		}, function.Possible},
		// A whole number is rounded where it is compared with a floating one.
		"a wide number is not above the one below it": {func(m *model) int {
			x := m.constant(bits(true, 64), "9007199254740993")
			return m.add(function.Neither, truth, "", m.add(function.Gt, truth, "", x, m.constant(number, "9007199254740992")))
		}, function.Possible},
		"a small one is": {func(m *model) int {
			x := m.constant(bits(true, 64), "4097")
			return m.add(function.Neither, truth, "", m.add(function.Gt, truth, "", x, m.constant(number, "4096")))
		}, function.Impossible},
		// A constant may be a narrow floating number, or a wide one.
		"0.1 is another where it is narrow": {func(m *model) int {
			x, y := m.add(function.Parameter, number, ""), m.constant(number, "0.1")
			return m.add(function.Both, truth, "", m.add(function.Eq, truth, "", x, y), m.add(function.Ne, truth, "", x, y))
		}, function.Possible},
		"0.1 is above 0": {func(m *model) int {
			return m.add(function.Le, truth, "", m.constant(number, "0.1"), m.constant(endless, "0"))
		}, function.Impossible},
		"1e-50 may be 0": {func(m *model) int {
			return m.add(function.Eq, truth, "", m.constant(number, "1e-50"), m.constant(endless, "0"))
		}, function.Possible},
		"0.5 is itself": {func(m *model) int {
			return m.add(function.Ne, truth, "", m.constant(number, "0.5"), m.constant(number, "0.5"))
		}, function.Impossible},
		"what no number holds is above all": {func(m *model) int {
			return m.add(function.Lt, truth, "", m.constant(number, "1e300"), m.constant(number, "2"))
		}, function.Impossible},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var m model
			if got := verdict(t, e, m.asks(c.is(&m))); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
		})
	}
}

// TestDivided: what a place divides are numbers, and a truth that counts as one is 1 or 0.
func TestDivided(t *testing.T) {
	e := engine(t)
	var m model
	x, y := m.add(function.Parameter, truth, ""), m.add(function.Unknown, other, "")
	either := m.add(function.Choice, other, "", m.add(function.Unknown, truth, ""), x, y)
	q := m.asks(m.add(function.Eq, truth, "", either, m.constant(endless, "0")))
	q.Place.Numbers = []int{either}
	for given, want := range map[string]function.Verdict{"false": function.Possible, "true": function.Impossible} {
		q.Given = map[int]string{x: given, y: "1"}
		if got := verdict(t, e, q); got != want {
			t.Errorf("a truth that is %s: %s, want %s", given, got, want)
		}
	}
	q.Given = map[int]string{y: function.NoNumberAtAll, x: "true"}
	if got := verdict(t, e, q); got != function.Impossible {
		t.Errorf("a value that is no number: %s", got)
	}
}

// TestLength: a length is not negative, and that of a text that is known is above 0 where it is not empty. A constant
// that is no text may be nothing.
func TestLength(t *testing.T) {
	e := engine(t)
	text := function.Domain{Kind: function.NoNumber}
	for _, c := range []struct {
		of    function.Domain
		is    string
		below string
		want  function.Verdict
	}{{other, "nil", "0", function.Impossible}, {other, "nil", "1", function.Possible}, {text, "", "1", function.Possible}, {text, "ab", "1", function.Impossible}} {
		for _, width := range []function.Domain{endless, i8} {
			var m model
			length := m.add(function.Length, width, "", m.constant(c.of, c.is))
			if got := verdict(t, e, m.asks(m.add(function.Lt, truth, "", length, m.constant(endless, c.below)))); got != c.want {
				t.Errorf("the length of a %s %q is below %s: %s, want %s", c.of.Kind, c.is, c.below, got, c.want)
			}
		}
	}
}

// TestPlatform: a width the platform decides is that of the question, and there is no question without it.
func TestPlatform(t *testing.T) {
	e := engine(t)
	var m model
	n := m.add(function.Parameter, bits(true, 64), "")
	q := m.asks(m.add(function.Both, truth, "", m.add(function.Eq, truth, "", m.add(function.Resize, bits(true, 32, 64), function.Wraps, n), m.constant(endless, "0")),
		m.add(function.Ne, truth, "", n, m.constant(endless, "0"))))
	for width, want := range map[int]function.Verdict{32: function.Possible, 64: function.Impossible} {
		q.Bits = width
		if got := verdict(t, e, q); got != want {
			t.Errorf("%d bits: %s, want %s", width, got, want)
		}
	}
	q.Bits = 0
	if a, err := e.Ask(context.Background(), q); err == nil {
		t.Errorf("no width: %v", a)
	}
}

// TestWays: control comes to a block by one way, and a value that several ways bring is that of the way taken.
//
//	0: if n > 0 goto 1 else goto 2; 1: goto 3; 2: may raise to 3, else ends; 3: v = 1 by 1, n by 2, k from nowhere
func TestWays(t *testing.T) {
	e := engine(t)
	build := func(ways ...function.Way) (*model, int, int) {
		var m model
		n := m.add(function.Parameter, i8, "")
		above := m.add(function.Gt, truth, "", n, m.constant(endless, "0"))
		k := m.add(function.Unknown, i8, "")
		args := []int{m.constant(i8, "1"), n, k}[:len(ways)]
		v := m.add(function.Meet, i8, "", args...)
		m.Values[v].Block = 3
		m.Blocks = []function.Block{{ID: "a"}, {ID: "b", In: []function.Way{{From: 0, When: above, Is: true}}}, {ID: "c", In: []function.Way{{From: 0, When: above}}}, {ID: "d", In: ways}}
		return &m, n, v
	}
	b, c := function.Way{From: 1, When: function.Always}, function.Way{From: 2, When: function.Always}
	raises, nowhere := c, function.Way{From: function.Nowhere, When: function.Always}
	raises.MayRaise = true
	for name, x := range map[string]struct {
		ways   []function.Way
		equals string
		given  string
		want   function.Verdict // whether v may be what it equals
		always function.Verdict // whether it may be another with n given
	}{
		"the way of the constant":             {[]function.Way{b, c}, "1", "5", function.Possible, function.Impossible},
		"the way of n brings what it is":      {[]function.Way{b, c}, "0", "0", function.Possible, function.Impossible},
		"n is not above 0 there":              {[]function.Way{b, c}, "2", "2", function.Impossible, function.Possible},
		"a failure may bring n":               {[]function.Way{b, raises}, "0", "0", function.Possible, function.Possible},
		"other code may lead to it":           {[]function.Way{b, c, nowhere}, "2", "5", function.Possible, function.Possible},
		"what other code leads to counts not": {[]function.Way{b, c, nowhere}, "1", "5", function.Possible, function.Impossible},
	} {
		m, n, v := build(x.ways...)
		q := m.asks(m.add(function.Eq, truth, "", v, m.constant(endless, x.equals)))
		a, err := e.Ask(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		if a.Verdict != x.want {
			t.Errorf("%s: %s, want %s", name, a.Verdict, x.want)
		}
		if way, ok := a.Ways[3]; a.Verdict == function.Possible && (!ok || way < 0 || way >= len(x.ways)) {
			t.Errorf("%s: the way taken is %v", name, a.Ways)
		}
		q.Always, q.Given = true, map[int]string{n: x.given}
		if got := verdict(t, e, q); got != x.always {
			t.Errorf("%s: it may be another with n = %s: %s, want %s", name, x.given, got, x.always)
		}
	}
}

// TestAnswer: the values of an answer are read back as they are, and hold when they are given.
func TestAnswer(t *testing.T) {
	e := engine(t)
	var m model
	a, b, c, d := m.add(function.Parameter, bits(true, 64), ""), m.add(function.Parameter, u8, ""), m.add(function.Parameter, number, ""), m.add(function.Parameter, truth, "")
	f, g := m.add(function.Parameter, endless, ""), m.add(function.Parameter, other, "")
	all := d
	for v, is := range map[int]string{a: "-9223372036854775808", b: "200", f: "-12345678901234567890", g: "-0.25"} {
		all = m.add(function.Both, truth, "", all, m.add(function.Eq, truth, "", v, m.constant(map[bool]function.Domain{true: number, false: endless}[v == g], is)))
	}
	all = m.add(function.Both, truth, "", all, m.add(function.Ne, truth, "", c, c))
	q := m.asks(all)
	q.Place.Numbers = []int{g}
	got, err := e.Ask(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{a: "-9223372036854775808", b: "200", c: function.NotANumber, d: "true", f: "-12345678901234567890", g: "-1/4"}
	for v, is := range want {
		if got.Values[v] != is {
			t.Errorf("the value %d is %q, want %q", v, got.Values[v], is)
		}
	}
	q.Given, q.Always = got.Values, true
	if got := verdict(t, e, q); got != function.Impossible {
		t.Errorf("with the values given it may be otherwise: %s", got)
	}
}

// TestReasons: with values given, the engine says without which of them it need not be impossible.
func TestReasons(t *testing.T) {
	e := engine(t)
	var m model
	a, b, c, d := m.add(function.Parameter, endless, ""), m.add(function.Parameter, truth, ""), m.add(function.Parameter, other, ""), m.add(function.Parameter, number, "")
	zero := m.constant(endless, "0")
	either := m.add(function.Either, truth, "", m.add(function.Eq, truth, "", a, zero), b)
	q := m.asks(either)
	q.Always = true
	for name, x := range map[string]struct {
		given map[int]string
		want  []int
	}{
		"one of them":           {map[int]string{a: "0", b: "false", c: function.NoNumberAtAll, d: "1/3"}, []int{a}},
		"the other":             {map[int]string{a: "1", b: "true", c: "7", d: function.NotANumber}, []int{b}},
		"without any it may be": {nil, nil},
	} {
		q.Given = x.given
		got, err := e.Ask(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if (got.Verdict == function.Impossible) != (x.given != nil) || !reflect.DeepEqual(got.RestsOn, x.want) {
			t.Errorf("%s: %s for %v, want it for %v", name, got.Verdict, got.RestsOn, x.want)
		}
	}
	q = m.asks(m.add(function.Eq, truth, "", zero, zero))
	q.Always, q.Given = true, map[int]string{a: "5"}
	if got, err := e.Ask(t.Context(), q); err != nil || got.Verdict != function.Impossible || got.RestsOn == nil || len(got.RestsOn) != 0 {
		t.Errorf("whatever is given: %+v, %v", got, err)
	}
}

// TestSure: a question that takes each assignment as one to the variable read has the new value.
func TestSure(t *testing.T) {
	e := engine(t)
	var m model
	which := m.add(function.Unknown, truth, "")
	m.Values[which].Cause = function.WhichOne
	v := m.add(function.Choice, i8, "", which, m.constant(i8, "1"), m.constant(i8, "0"))
	q := m.asks(m.add(function.Eq, truth, "", v, m.constant(endless, "0")))
	for sure, want := range map[bool]function.Verdict{false: function.Possible, true: function.Impossible} {
		q.Sure = sure
		if got := verdict(t, e, q); got != want {
			t.Errorf("sure %v: %s, want %s", sure, got, want)
		}
	}
}

// hard is a question that takes the engine long: the factors of a number of two primes.
func hard() function.Question {
	var m model
	wide := bits(false, 128)
	a, b := m.add(function.Parameter, wide, ""), m.add(function.Parameter, wide, "")
	product := m.add(function.Mul, wide, function.Stops, a, b)
	m.runs = []int{product}
	is := m.add(function.Eq, truth, "", product, m.constant(wide, "1000000016000000063"))
	for _, v := range []int{a, b} {
		is = m.add(function.Both, truth, "", is, m.add(function.Gt, truth, "", v, m.constant(wide, "1")))
	}
	return m.asks(is)
}

// TestBounds: a question that takes more than its time or memory is undecided, and one that ends is the caller's error.
func TestBounds(t *testing.T) {
	e := engine(t)
	e.Time = 200 * time.Millisecond
	a, err := e.Ask(context.Background(), hard())
	if err != nil || a.Verdict != function.Undecided || a.Why == "" {
		t.Errorf("little time: %v, %v", a, err)
	}
	e.Time, e.Memory = 20*time.Second, 20<<20
	if a, err = e.Ask(context.Background(), hard()); err != nil || a.Verdict != function.Undecided || !strings.Contains(a.Why, "MiB") {
		t.Errorf("little memory: %v, %v", a, err)
	}
	ended, end := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer end()
	e.Memory = 1 << 30
	if a, err = e.Ask(ended, hard()); !errors.Is(err, context.DeadlineExceeded) || a.Verdict != "" {
		t.Errorf("a caller that ends: %v, %v", a, err)
	}
}

// TestCaught: an operation always fails and that is caught, and behind it stands a place that may fail. What it fails with is told: that
// the operations before a place do not fail is not taken for granted of the one that did, and does not make the place fail whatever is so.
func TestCaught(t *testing.T) {
	var m model
	always, may := m.constant(truth, "true"), m.add(function.Parameter, truth, "")
	m.Complete = true
	m.Blocks = []function.Block{{ID: "entry", Place: "f:1"},
		{ID: "past", Place: "f:2", In: []function.Way{{From: 0, When: always, Past: true}}},
		{ID: "handler", Place: "f:3", In: []function.Way{{From: 0, When: always, Is: true}}},
		{ID: "behind", Place: "f:4", In: []function.Way{{From: 1, When: function.Always}, {From: 2, When: function.Always}}}}
	q := m.asks(may)
	found, err := function.Examine(t.Context(), engine(t), q.Of, q.Place)
	ok(t, err)
	if len(found) != 1 || len(found[0].Needs) != 1 {
		t.Errorf("it rests on what the function is given, and it is %+v", found)
	}
	// Where it is asked with the operation taken not to fail, that contradicts itself, and is no answer.
	q.Always, q.Given = true, map[int]string{may: "true"}
	if is := verdict(t, engine(t), q); is != function.Undecided {
		t.Errorf("what cannot be so is said to make it %s", is)
	}
}
