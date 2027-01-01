package python

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang/python/pyemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

func decodeNothing([]byte) (struct{}, error) { return struct{}{}, nil }

// memberRows are the rows of body b that name a member of a value of no established class, in op order: an opaque
// call as "call NAME recv=<op of the receiver> args=N", an opaque value as "read NAME from=<op>". A call's argument
// count is its Extra operands: positional arguments (a *xs or **kw each one), then keyword arguments, the
// receiver not among them.
func memberRows(b *model.Body) []string {
	var out []string
	for i, k := range b.Ops.Kind {
		if k != model.OpOpaqueCall && k != model.OpOpaqueValue {
			continue
		}
		s := b.Opaques.Sym[b.Ops.A[i]] // operand A of both is the opaque record
		if s == model.NoSym {
			continue
		}
		name := b.Strings.At(b.Syms.Name[s])
		if k == model.OpOpaqueValue {
			v, _ := b.AsOpaqueValue(model.OpIx(i))
			out = append(out, fmt.Sprintf("read %s from=%s", name, kindOf(b, v.Inputs()[0])))
			continue
		}
		v, _ := b.AsOpaqueCall(model.OpIx(i))
		recv := "none"
		if v.Receiver() != model.NoOp {
			recv = kindOf(b, v.Receiver())
		}
		out = append(out, fmt.Sprintf("call %s recv=%s args=%d", name, recv, len(v.Args())))
	}
	return out
}

func kindOf(b *model.Body, v model.ValIx) string {
	return strings.TrimPrefix(b.Ops.Kind[v].String(), "Op")
}

// bodyOf is the body of the function named name in the translation of one file.
func bodyOf(t *testing.T, src, name string) *model.Body {
	t.Helper()
	p, err := exec.LookPath("python3")
	require.NoError(t, err)
	py, err := pyemit.New(context.Background(), p)
	require.NoError(t, err)
	l, err := New(py, nil)
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{"m.py": src}, decodeNothing)
	require.Empty(t, tr.Errs)
	var names []string
	for n, b := range tr.Bodies {
		if n == name || strings.HasSuffix(n, "."+name) {
			return b
		}
		names = append(names, n)
	}
	sort.Strings(names)
	require.FailNow(t, "no body named "+name, "%v", names)
	return nil
}

// TestMemberNames: the name of a member read or called on a value whose class the source does not fix is stored
// (the model's record of a callee or member: the opaque record's symbol), the value the member is read from as the
// call's receiver. Truths from the source.
func TestMemberNames(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"close and read differ", "import lib\ndef f(p):\n    h = lib.open(p)\n    d = h.read()\n    h.close()\n    return d\n",
			[]string{"call read recv=Use args=0", "call close recv=Use args=0"}},
		{"read of an attribute against a call", "def f(o):\n    a = o.attr\n    o.method()\n    return a\n",
			[]string{"read attr from=Use", "call method recv=Use args=0"}},
		{"chained call on a call result", "import lib\ndef f(p):\n    return lib.open(p).read()\n",
			[]string{"call read recv=Call args=0"}},
		{"a method called on self", "class C:\n    def m(self):\n        self.close()\n",
			[]string{"call close recv=Use args=0"}},
		{"a method value passed without calling", "def f(o):\n    cb = o.close\n    return cb\n",
			[]string{"read close from=Use"}},
		{"keyword and star arguments are one operand each", "def f(o, xs, kw):\n    o.write(1, *xs, k=2, **kw)\n",
			[]string{"call write recv=Use args=4"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fn := "f"
			if strings.HasPrefix(tt.src, "class") {
				fn = "m"
			}
			require.Equal(t, tt.want, memberRows(bodyOf(t, tt.src, fn)))
		})
	}
}

// TestMemberCallKeywords: the keyword and the star arguments of a call on a member of an untyped value are stated
// as call arguments rows at their positions among the call's arguments (the receiver is none of them).
func TestMemberCallKeywords(t *testing.T) {
	b := bodyOf(t, "def f(o, xs, kw):\n    o.write(1, *xs, k=2, **kw)\n", "f")
	var forms []string
	for r := range b.CallArgs.Op {
		forms = append(forms, fmt.Sprintf("%d:%d:%s", b.CallArgs.Index[r], b.CallArgs.Form[r], b.Keyword(r)))
	}
	require.Equal(t, []string{
		fmt.Sprintf("1:%d:", model.ArgSpread), fmt.Sprintf("2:%d:", model.ArgSpread), fmt.Sprintf("3:%d:k", model.ArgKeyword)}, forms)
}
