package shellrun

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/shellline"
)

// test is a test of [[ … ]].
func (r *runner) test(at int, c *shellline.Condition) Lit {
	switch c.Op {
	case "!":
		return r.test(at, c.X).not()
	case "&&", "||":
		and := c.Op == "&&"
		first := r.test(at, c.X)
		if and {
			return r.branch(at, first, func() Lit { return r.test(at, c.Y) }, func() Lit { return no })
		}
		return r.branch(at, first, func() Lit { return yes }, func() Lit { return r.test(at, c.Y) })
	}
	if len(c.Words) == 0 {
		return r.cond(Cond{Kind: Holds, Test: "[[", At: at})
	}
	a := r.value(c.Words[0].Parts)
	if len(c.Words) == 1 {
		return r.one(at, c.Op, a)
	}
	switch c.Op {
	case "=", "==":
		return r.matches(at, a, c.Words[1].Parts)
	case "!=":
		return r.matches(at, a, c.Words[1].Parts).not()
	case "=~", "<", ">":
		return r.cond(Cond{Kind: Holds, Test: c.Op, X: a, Y: r.value(c.Words[1].Parts), At: at})
	}
	return r.two(c.Op, a, r.value(c.Words[1].Parts))
}

// bracket is [ … ] or test with ws, read by how many they are, as POSIX has it.
func (r *runner) bracket(at int, ws []Word) Lit {
	for i, w := range ws {
		if w.Group {
			side := func(in []Word) Lit {
				return r.bracket(at, append(append(append([]Word{}, ws[:i]...), in...), ws[i+1:]...))
			}
			switch l := r.now(w.If); l {
			case yes:
				return side(w.X)
			case no:
				return side(w.Y)
			}
			return r.either(w.If, side(w.X), side(w.Y))
		}
	}
	for _, w := range ws {
		if w.Many {
			return r.cond(Cond{Kind: Asked, Words: ws, At: at})
		}
	}
	op := func(i int) string { s, _ := ws[i].Value.text(); return s }
	unary := func(i int) bool { s := op(i); return len(s) == 2 && s[0] == '-' && s != "-a" && s != "-o" }
	switch len(ws) {
	case 0:
		return no
	case 1:
		return r.filled(ws[0].Value)
	case 2:
		if op(0) == "!" {
			return r.filled(ws[1].Value).not()
		}
		if unary(0) {
			return r.one(at, op(0), ws[1].Value)
		}
	case 3:
		switch o := op(1); o {
		case "==":
			if r.call.Shell == Any || r.call.Shell == Dash {
				r.differs(at)
				return r.cond(Cond{Kind: Asked, Words: ws, At: at})
			}
			return r.same(ws[0].Value, ws[2].Value)
		case "=":
			return r.same(ws[0].Value, ws[2].Value)
		case "!=":
			return r.same(ws[0].Value, ws[2].Value).not()
		case "-a":
			return r.and(r.filled(ws[0].Value), r.filled(ws[2].Value))
		case "-o":
			return r.or(r.filled(ws[0].Value), r.filled(ws[2].Value))
		case "-eq", "-ne", "-lt", "-le", "-gt", "-ge":
			return r.two(o, ws[0].Value, ws[2].Value)
		}
		if op(0) == "!" {
			return r.bracket(at, ws[1:]).not()
		}
	case 4:
		if op(0) == "!" {
			return r.bracket(at, ws[1:]).not()
		}
	}
	for i := 1; i+1 < len(ws); i++ { // -o binds looser than -a; brackets and operators as texts are not taken apart
		if s := op(i); s == "(" || s == ")" || s == "!" || op(0) == "(" {
			return r.cond(Cond{Kind: Asked, Words: ws, At: at})
		}
	}
	for _, o := range []string{"-o", "-a"} {
		for i := 1; i+1 < len(ws); i++ {
			if op(i) == o && i < 4 {
				a, b := r.bracket(at, ws[:i]), r.bracket(at, ws[i+1:])
				if o == "-o" {
					return r.or(a, b)
				}
				return r.and(a, b)
			}
		}
	}
	return r.cond(Cond{Kind: Asked, Words: ws, At: at})
}

// one is a test of one word.
func (r *runner) one(at int, op string, v Value) Lit {
	switch op {
	case "", "-n":
		return r.filled(v)
	case "-z":
		return r.filled(v).not()
	case "-d", "-e", "-f", "-s", "-x", "-r", "-w", "-L", "-h":
		return r.asked(v, most, func(v Value) Lit {
			if p, ok := r.path(Word{Value: v}); ok && r.call.File != nil {
				if holds, known := r.call.File(op, p, len(r.out.Runs)); known {
					return litOf(holds)
				}
			}
			if len(v) == 0 {
				return no
			}
			return r.cond(Cond{Kind: File, Test: op, X: v, At: at})
		})
	}
	return r.cond(Cond{Kind: Holds, Test: op, X: v, At: at})
}

// two compares two numbers.
func (r *runner) two(op string, a, b Value) Lit {
	choices := each(a, b)
	return r.asked(a, choices, func(a Value) Lit {
		return r.asked(b, choices, func(b Value) Lit {
			s, one := a.text()
			t, other := b.text()
			if one && other {
				x, errX := decimal(s)
				y, errY := decimal(t)
				if errX == nil && errY == nil {
					return litOf(compare(op, x, y))
				}
				return no // an error, whose status is no success
			}
			if n, err := decimal(t); other && err == nil && n >= 0 && n < longest && len(a) == 1 && a[0].Kind == Argument && a[0].Name == "#" {
				return r.counted(op, a[0], int(n))
			}
			return r.cond(Cond{Kind: Compares, Test: op, X: a, Y: b})
		})
	})
}

// counted compares how many arguments there are with n: every such question is one of "at least so many", so that one answers another.
func (r *runner) counted(op string, of Piece, n int) Lit {
	least := func(n int) Lit {
		if known, err := strconv.Atoi(of.Text); err == nil && of.N == r.inRound && known <= r.skipped {
			return r.count(n - (r.skipped - known))
		}
		return r.cond(Cond{Kind: Compares, Test: "-ge", X: Value{of}, Y: textValue(strconv.Itoa(n))})
	}
	if n == 0 && (op == "-ge" || op == "-lt") {
		return litOf(op == "-ge")
	}
	switch op {
	case "-ge":
		return least(n)
	case "-lt":
		return least(n).not()
	case "-gt":
		return least(n + 1)
	case "-le":
		return least(n + 1).not()
	}
	is := least(n + 1).not()
	if n > 0 {
		is = r.and(least(n), is)
	}
	if op == "-ne" {
		return is.not()
	}
	return is
}

func compare(op string, x, y int64) bool {
	switch op {
	case "-eq":
		return x == y
	case "-ne":
		return x != y
	case "-lt":
		return x < y
	case "-le":
		return x <= y
	case "-gt":
		return x > y
	}
	return x >= y
}

func decimal(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if t := strings.TrimLeft(strings.TrimPrefix(s, "-"), "0"); t != "" && strings.IndexByte("123456789", t[0]) >= 0 { // 010 is ten here
		if strings.HasPrefix(s, "-") {
			t = "-" + t
		}
		s = t
	}
	return parseDecimal(s)
}
