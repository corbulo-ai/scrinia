package lang

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// bld builds one body by hand: every op in one block, ended by ret.
type bld struct {
	*model.BodyBuilder
	t  *testing.T
	ty model.TypeIx
}

func newBld(t *testing.T) *bld {
	b := &bld{BodyBuilder: model.NewBodyBuilder(), t: t}
	b.ty = b.AddType(model.TypeSpec{Kind: model.TypeUnresolved, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	b.StartBlock(b.NewBlock())
	return b
}

func (b *bld) h() model.OpHead {
	return model.OpHead{Prov: model.Prov(model.BasisSyntax, model.CompletenessExact), Type: b.ty}
}

// stmt is the head of an op that yields no value.
func (b *bld) stmt() model.OpHead {
	return model.OpHead{Prov: model.Prov(model.BasisSyntax, model.CompletenessExact), Type: model.NoType}
}

func (b *bld) local(name string, role model.LocalRole) model.LocalIx {
	return b.AddLocal(b.String(name), b.ty, role, 0, model.Site{})
}

// param defines parameter i and returns a use of it.
func (b *bld) param(i uint32, name string) (model.LocalIx, model.ValIx) {
	l := b.local(name, model.LocalParam)
	b.Param(b.h(), model.ParamPositional, l, i)
	return l, b.Use(b.h(), l)
}

func (b *bld) sym(kind model.SymKind, pkg, recv, name string) model.SymIx {
	r := model.NoStr
	if recv != "" {
		r = b.String(recv)
	}
	return b.AddSym(kind, b.String(pkg), b.String(name), r, 0, model.NoStr, model.NoStr, model.NoStr, 0)
}

// sumFn is a reference to the function pkg.name.
func (b *bld) sumFn(pkg, name string) model.ValIx {
	return b.FuncRef(b.h(), model.FuncRefFunction, b.sym(model.SymFunction, pkg, "", name), model.NoOp)
}

func (b *bld) call(callee model.ValIx, args ...model.ValIx) model.ValIx {
	return b.Call(b.h(), model.CallPlain, callee, model.NoOp, args...)
}

func (b *bld) ret(vals ...model.ValIx) *model.Body {
	b.Return(model.Site{}, model.Prov(model.BasisSyntax, model.CompletenessExact), vals...)
	body, err := b.Finish()
	require.NoError(b.t, err)
	return body
}

// source serves hand-built code by callee; a callee in missing cannot be read, for the reason given.
type source struct {
	code    map[CalleeName]*SummaryCode
	missing map[CalleeName]model.Reason
}

func (s source) SummaryCode(c CalleeName) (*SummaryCode, model.Reason, error) {
	if r, ok := s.missing[c]; ok {
		return nil, r, nil
	}
	if code, ok := s.code[c]; ok {
		return code, model.ReasonInvalid, nil
	}
	return nil, model.ReasonMissingDependency, nil
}

func (source) Version(string) string { return "" }

// rules are catalogue rules by callee.
type rules map[CalleeName][]LibraryRule

func (r rules) RulesOf(c CalleeName, _ string) []LibraryRule { return r[c] }

// DeriveBodies derives nothing: these summaries are read without conditions (internal/e2e reads them from source).
func (r rules) DeriveBodies(*model.Body, map[SummaryClosure]*model.Body, func(CalleeName) bool) (*model.Derived, map[SummaryClosure]*model.Derived, error) {
	return nil, nil, nil
}

// lines is a summary as text, one line per row, sorted.
func lines(s *LibrarySummary) []string {
	var out []string
	if s.Complete() {
		out = append(out, "complete")
	}
	if s.Panics {
		out = append(out, "panics")
	}
	if s.NoReturn {
		out = append(out, "noreturn")
	}
	for _, f := range s.Flows {
		out = append(out, fmt.Sprintf("flow %d->%d %s", f.From, f.To, f.How))
	}
	for _, w := range s.Writes {
		out = append(out, fmt.Sprintf("writes %d<-%d", w.Below, w.From))
	}
	for _, c := range s.Callbacks {
		l := fmt.Sprintf("callback %d", c.Input)
		if c.Method != nil {
			l += "." + c.Method.Name
		}
		l += "("
		for i, a := range c.Args {
			if i > 0 {
				l += ","
			}
			l += fmt.Sprintf("%d<-%d", a.Param, a.From)
		}
		l += ")"
		for _, r := range c.Results {
			l += fmt.Sprintf(" result %d->%d", r.Result, r.To)
		}
		if c.Later {
			l += " later"
		}
		out = append(out, l)
	}
	for _, e := range s.Effects {
		out = append(out, fmt.Sprintf("effect %s %s@%d", e.Label, e.Role, e.Input))
	}
	for kind, names := range map[string][]CalleeName{"read": s.Read, "stop": s.Stops, "named": s.Named} {
		for _, n := range names {
			out = append(out, kind+" "+calleeText(n))
		}
	}
	for _, o := range s.Open {
		l := "open " + o.Reason.String()
		if o.About != "" {
			l += " " + o.About
		}
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func name(n string) CalleeName { return CalleeName{Pkg: "lib", Name: n} }

// Each case builds the body of the function its comment writes, and states the summary read from that source.
func TestSummarize(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		build func(t *testing.T) (*SummaryCode, source, rules)
		want  []string
	}{
		{
			// f(a, b) { return a }: the first input reaches the result unchanged.
			name: "an input returned unchanged is a copy",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				b.param(1, "b")
				return &SummaryCode{Name: name("f"), Body: b.ret(a), Params: 2, Results: 1}, source{}, nil
			},
			want: []string{"complete", "flow 0->0 Copy", "read lib.f"},
		},
		{
			// f(a) { return a + a }: computed from the input.
			name: "an operation on an input is derived",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				return &SummaryCode{Name: name("f"), Body: b.ret(b.Operator(b.h(), model.OperatorAdd, a, a)), Params: 1, Results: 1}, source{}, nil
			},
			want: []string{"complete", "flow 0->0 Derived", "read lib.f"},
		},
		{
			// f(o, v) { o.x = v; o.y = 1 }: memory below input 0 is written from input 1 and from a value the
			// library makes; nothing is returned.
			name: "a write below an input",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, o := b.param(0, "o")
				_, v := b.param(1, "v")
				b.FieldWrite(b.stmt(), model.AssignReference, o, b.sym(model.SymField, "lib", "", "x"), v)
				b.FieldWrite(b.stmt(), model.AssignReference, o, b.sym(model.SymField, "lib", "", "y"), b.Zero(b.h()))
				return &SummaryCode{Name: name("f"), Body: b.ret(), Params: 2}, source{}, nil
			},
			want: []string{"complete", "read lib.f", "writes 0<--2", "writes 0<-1"},
		},
		{
			// f(a) { const o = {}; o.x = a; return o }: the object the library makes holds the input.
			name: "an object made holding an input is derived from it",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				l := b.local("o", model.LocalVar)
				b.Define(b.stmt(), model.AssignReference, l, b.ConstructObject(b.h(), model.ObjectValue))
				b.FieldWrite(b.stmt(), model.AssignReference, b.Use(b.h(), l), b.sym(model.SymField, "lib", "", "x"), a)
				return &SummaryCode{Name: name("f"), Body: b.ret(b.Use(b.h(), l)), Params: 1, Results: 1}, source{}, nil
			},
			want: []string{"complete", "flow 0->0 Derived", "read lib.f"},
		},
		{
			// f(xs, cb) { return cb(xs[0]) }: input 1 is invoked with a part of input 0; its result is returned.
			name: "a callback with its argument and its result",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, xs := b.param(0, "xs")
				_, cb := b.param(1, "cb")
				r := b.call(cb, b.ElemRead(b.h(), model.ElemIndex, xs, b.Zero(b.h())))
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 2, Results: 1}, source{}, nil
			},
			want: []string{"callback 1(0<-0) result 0->0", "complete", "read lib.f"},
		},
		{
			// f(a) { return a.trim() }: the member trim of input 0 is invoked; which function runs is the input's.
			name: "a method of an input is a callback of that method",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				m := b.FieldRead(b.h(), a, b.sym(model.SymField, "", "", "trim"))
				r := b.Call(b.h(), model.CallPlain, m, a)
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 1, Results: 1}, source{}, nil
			},
			want: []string{"callback 0.trim() result 0->0", "complete", "read lib.f"},
		},
		{
			// f(o, v) { return o.keep(v) } where the call names the method Box.keep, whose code returns its
			// argument: the declared method is read (v reaches the result unchanged), and the method is also a
			// callback of input 0 — the object handed in decides which keep runs.
			name: "a method named statically on an input is read and is a callback of the input",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, o := b.param(0, "o")
				_, v := b.param(1, "v")
				m := b.FuncRef(b.h(), model.FuncRefMethod, b.sym(model.SymMethod, "lib", "Box", "keep"), model.NoOp)
				r := b.Call(b.h(), model.CallPlain, m, o, v)
				k := newBld(t)
				_, kv := k.param(0, "v")
				keep := CalleeName{Pkg: "lib", Recv: "Box", Name: "keep"}
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 2, Results: 1},
					source{code: map[CalleeName]*SummaryCode{keep: {Name: keep, Body: k.ret(kv), Params: 1, Results: 1}}}, nil
			},
			want: []string{"callback 0.keep(0<-1)", "complete", "flow 1->0 Copy", "read lib.Box.keep", "read lib.f"},
		},
		{
			// f(cmd) { exec(cmd) }: exec is ruled (a process is run; its first operand is the command): the summary
			// stops there, with the effect about input 0.
			name: "a ruled callee is a stop with its effect",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, cmd := b.param(0, "cmd")
				b.call(b.sumFn("proc", "exec"), cmd)
				rule := LibraryRule{Labels: []model.LabelKind{model.LabelProcExec},
					Roles: []RuleRole{{Role: model.EffectCommand, At: RulePos{Kind: model.PositionArg, Index: 0, Whole: true}}}}
				return &SummaryCode{Name: name("f"), Body: b.ret(), Params: 1}, source{}, rules{{Pkg: "proc", Name: "exec"}: {rule}}
			},
			want: []string{"complete", "effect ProcExec EffectCommand@0", "read lib.f", "stop proc.exec"},
		},
		{
			// f(a) { log(); return wrap(a) } with wrap(c) { return c + c }: wrap is handed the input and is followed;
			// log is handed nothing and gives nothing back, so it is named and never read (its code is not held).
			name: "a callee handed an input is followed, another is named",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				b.call(b.sumFn("lib", "log"))
				r := b.call(b.sumFn("lib", "wrap"), a)
				w := newBld(t)
				_, c := w.param(0, "c")
				wrap := &SummaryCode{Name: name("wrap"), Body: w.ret(w.Operator(w.h(), model.OperatorAdd, c, c)), Params: 1, Results: 1}
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 1, Results: 1},
					source{code: map[CalleeName]*SummaryCode{name("wrap"): wrap}, missing: map[CalleeName]model.Reason{name("log"): model.ReasonMissingDependency}}, nil
			},
			want: []string{"complete", "flow 0->0 Derived", "named lib.log", "read lib.f", "read lib.wrap"},
		},
		{
			// f(a) { return far(a) }: far cannot be read (its package is not held): open with that reason, and no
			// flow is claimed.
			name: "a callee that cannot be read opens the summary",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				r := b.call(b.sumFn("far", "get"), a)
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 1, Results: 1},
					source{missing: map[CalleeName]model.Reason{{Pkg: "far", Name: "get"}: model.ReasonMissingDependency}}, nil
			},
			want: []string{"named far.get", "open MissingDependency far.get", "read lib.f"},
		},
		{
			// f(a) { <code built at run time>(a) }: a not-modelled op opens the summary with its record's reason.
			name: "a not-modelled op opens the summary",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, a := b.param(0, "a")
				rec := b.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueValue, Reason: model.ReasonDynamicCode, Sym: model.NoSym})
				return &SummaryCode{Name: name("f"), Body: b.ret(b.OpaqueValue(b.h(), rec, a)), Params: 1, Results: 1}, source{}, nil
			},
			want: []string{"flow 0->0 Derived", "open DynamicCode", "read lib.f"},
		},
		{
			// f(h) { tbl.run(1) } where tbl is a library global: the callee is a member of a value that is no input.
			name: "a call through a value that is no input is an open dispatch",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				b.param(0, "h")
				tbl := b.GlobalRead(b.h(), b.sym(model.SymGlobal, "lib", "", "tbl"))
				m := b.FieldRead(b.h(), tbl, b.sym(model.SymField, "", "", "run"))
				r := b.Call(b.h(), model.CallPlain, m, tbl, b.Zero(b.h()))
				return &SummaryCode{Name: name("f"), Body: b.ret(r), Params: 1, Results: 1}, source{}, nil
			},
			want: []string{"open OpenDispatch", "read lib.f"},
		},
		{
			// f(g) { return function () { return g() } }: the closure the callable returns captures input 0 and
			// invokes it when it runs, after f returned; the function returned is made over the input.
			name: "a returned closure invoking an input is a later callback",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				g, _ := b.param(0, "g")
				clo := b.sym(model.SymFunction, "lib", "f", "func1")
				c := newBld(t)
				cg := c.local("g", model.LocalCapture)
				c.CaptureIn(c.h(), model.CaptureByReference, cg, 0)
				inner := c.ret(c.call(c.Use(c.h(), cg)))
				return &SummaryCode{Name: name("f"), Body: b.ret(b.Closure(b.h(), clo, g)), Params: 1, Results: 1,
					Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: inner}}, source{}, nil
			},
			want: []string{"callback 0() later", "complete", "flow 0->0 Derived", "read lib.f"},
		},
		{
			// f(xs, g) { each(xs, function (x) { g(x) }) } with the rule of each: it invokes its last function-valued
			// argument with a part of argument 0. The closure runs before f returns, handed parts of input 0, and
			// hands them to input 1.
			name: "a closure handed to a ruled callee runs with what the rule hands it",
			build: func(t *testing.T) (*SummaryCode, source, rules) {
				b := newBld(t)
				_, xs := b.param(0, "xs")
				g, _ := b.param(1, "g")
				clo := b.sym(model.SymFunction, "lib", "f", "func1")
				b.call(b.sumFn("std", "each"), xs, b.Closure(b.h(), clo, g))
				c := newBld(t)
				cg := c.local("g", model.LocalCapture)
				c.CaptureIn(c.h(), model.CaptureByReference, cg, 0)
				_, x := c.param(0, "x")
				c.call(c.Use(c.h(), cg), x)
				inner := c.ret()
				rule := LibraryRule{Callbacks: []RuleCallback{{Function: RulePos{Kind: model.PositionArg, LastFunc: true, Whole: true},
					Params: []*RulePos{{Kind: model.PositionArg, Index: 0}}}}}
				return &SummaryCode{Name: name("f"), Body: b.ret(), Params: 2,
					Closures: map[SummaryClosure]*model.Body{{Pkg: "lib", Recv: "f", Name: "func1"}: inner}}, source{}, rules{{Pkg: "std", Name: "each"}: {rule}}
			},
			want: []string{"callback 1(0<-0)", "complete", "read lib.f", "stop std.each"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			code, src, rs := tt.build(t)
			if rs == nil {
				rs = rules{}
			}
			s, err := NewOpSummarizer(src, rs).Summarize(LibraryCallable{Pkg: code.Name.Pkg, Name: code.Name.Name}, code)
			require.NoError(t, err, "%v", err)
			require.Equal(t, tt.want, lines(s))
		})
	}
}
