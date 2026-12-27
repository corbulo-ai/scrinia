package python

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// impliedRows are what body b runs with no call written, in order: each op marked OpOverloadable by its kind, and each
// call by the method it names.
func impliedRows(b *model.Body) []string {
	out := []string{}
	for i, k := range b.Ops.Kind {
		switch {
		case b.Ops.Flags[i]&model.OpOverloadable != 0:
			out = append(out, "open "+k.String())
		case k == model.OpFuncRef:
			out = append(out, "call "+b.Strings.At(b.Syms.Name[b.Ops.A[i]]))
		default:
		}
	}
	return out
}

// TestWhatRunsWithNoCall: an operator, a test, a loop, a formatted string or a hash runs nothing of the program on a
// value of a builtin type; the class's own method, or nothing, on a value of a class of the repository; and is marked on
// a value of no known type, one whose class has a base not known, or one a decorator or a deriving class gives the
// method. Truths from the source and the Language Reference, 3.3.
func TestWhatRunsWithNoCall(t *testing.T) {
	src := `import lib
from dataclasses import dataclass

class None_:
    pass

class Has:
    def __add__(self, o): return 1
    def __eq__(self, o): return True
    def __bool__(self): return True
    def __iter__(self):
        yield 1
    def __contains__(self, k): return True
    def __str__(self): return ""
    def __hash__(self): return 1

class Steps:
    def __iter__(self): return iter([])

class Outside(lib.Base):
    pass

@dataclass
class Data:
    n: int
    def data_equal(self): return self == 1
    def data_tested(self): return not self

class Above:
    pass

class Below(Above):
    def __bool__(self): return True

def builtin(n: int, s: str, xs: list, d: dict):
    a = n + 1 - 2 * n
    b = s + "x" == s.strip()
    if n and s or xs:
        pass
    for x in xs:
        pass
    for i in range(len(xs)):
        pass
    return f"{n}{s}", {s: 1}, {n}, s in d, d.get(s), d[s], not xs, None == n, (1, 2) + (3,)

def none(p: None_):
    if p:
        pass
    return p == 1, f"{p}", {p}, not p

def add(p: Has): return p + 1
def add_right(p: Has): return 1 + p
def equal(p: Has, q: Has): return p == q
def differs(p: Has): return p != 1
def tested(p: Has):
    if p:
        pass
def either(p: Has): return p or 1
def loop(p: Has):
    for x in p:
        pass
def steps(p: Steps):
    for x in p:
        pass
def member(p: Has): return 1 in p
def text(p: Has): return f"{p}"
def key(p: Has): return {p: 1}
def got(p: Has, d: dict): return d.get(p)
def added(p: Has):
    p += 1

def u_add(v): return v + 1
def u_equal(v): return v == 1
def u_same(v): return v is None
def u_negated(v): return -v
def u_not(v): return not v
def u_tested(v):
    while v:
        pass
def u_both(v, w): return v and w
def u_loop(v):
    for x in v:
        pass
def u_comp(v): return [x for x in v if x]
def u_member(v, xs: list): return v in xs
def u_text(v): return f"{v}"
def u_set(v): return {v}
def u_added(v):
    v += 1

def extended(v):
    out = []
    out += v
    return not out
def extended_by_list(xs: list):
    out = []
    out += xs
    return out == xs
def counted(v):
    n = 0
    n += v

def outside(p: Outside): return p == 1
def above(p: Above):
    if p:
        pass
`
	for name, want := range map[string][]string{
		"builtin": {"call strip", "call len", "call range", "call get"},
		"none":    {},
		"add":     {"call __add__"}, "add_right": {}, // __radd__ is not defined: TypeError, and nothing runs
		"equal": {"call __eq__"}, "differs": {"open Operator"}, "tested": {"call __bool__"}, "either": {"call __bool__"},
		"loop": {"call __iter__"}, "steps": {"call __iter__", "open IterNext"}, "member": {"call __contains__"},
		"text": {"call __str__"}, "key": {"call __hash__"}, "got": {"call __hash__", "call get"}, "added": {"call __add__"},
		"u_add": {"open Operator"}, "u_equal": {"open Operator"}, "u_same": {}, "u_negated": {"open Operator"},
		"u_not": {"open Convert"}, "u_tested": {"open Convert"}, "u_both": {"open Convert"}, "u_loop": {"open IterNext"},
		"u_member": {"open Operator"}, "u_text": {"open Convert"}, "u_set": {"open Convert"}, "u_added": {"open Operator"},
		"extended": {"open Convert"}, "extended_by_list": {}, "counted": {"open Operator"},
		"outside": {"open Operator"}, "data_equal": {"open Operator"}, "data_tested": {}, "above": {"open Convert"},
	} {
		assert.Equal(t, want, impliedRows(bodyOf(t, src, name)), name)
	}
}
