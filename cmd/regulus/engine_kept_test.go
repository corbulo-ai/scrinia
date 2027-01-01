package main

import (
	"context"
	"testing"

	"github.com/corbulo-ai/scrinia/verification/function"
	"github.com/corbulo-ai/scrinia/verification/smt"
)

// kept is the engine with one process that is asked one question after another: to start one costs more than most questions do.
type kept struct {
	smt.Engine
	process *smt.Process
}

func keptEngine(t *testing.T) *kept {
	t.Helper()
	k := &kept{Engine: engine(t)}
	t.Cleanup(func() {
		if k.process != nil {
			ok(t, k.process.End())
		}
	})
	return k
}

// Ask asks the process, and a new one what that does not decide.
func (k *kept) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	if k.process == nil {
		p, err := k.Start(context.WithoutCancel(ctx))
		if err != nil {
			return function.Answer{}, err
		}
		k.process = p
	}
	answer, err := k.process.Ask(q)
	if err != nil || answer.Verdict == function.Undecided {
		_ = k.process.End() // the new one says it if it fails too
		k.process = nil
		return k.Engine.Ask(ctx, q)
	}
	return answer, nil
}

// both are two kept engines, for a prover that asks two questions at once.
type both chan *kept

func keptEngines(t *testing.T) both {
	t.Helper()
	b := make(both, 2)
	for range cap(b) {
		b <- keptEngine(t)
	}
	return b
}

func (b both) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	k := <-b
	defer func() { b <- k }()
	return k.Ask(ctx, q)
}

// TestKept: a process that was asked before finds the same as a new one, also after a question that it cannot read.
func TestKept(t *testing.T) {
	k := keptEngine(t)
	number := function.Domain{Kind: function.Whole, Bits: []int{32}, Signed: true}
	for range 3 {
		for _, c := range []struct {
			at, is string
			want   function.Verdict
		}{{"0", "0", function.Possible}, {"1", "0", function.Impossible}} {
			m := &model{}
			q := m.asks(m.add(function.Eq, function.Domain{Kind: function.Truth}, "", m.constant(number, c.at), m.constant(number, c.is)))
			a, err := k.Ask(t.Context(), q)
			ok(t, err)
			alone, err := k.Engine.Ask(t.Context(), q)
			ok(t, err)
			if a.Verdict != c.want || alone.Verdict != c.want {
				t.Errorf("%s = %s is %s, and %s to a new process", c.at, c.is, a.Verdict, alone.Verdict)
			}
		}
		first := k.process
		if _, err := k.Ask(t.Context(), function.Question{Of: &function.Function{Values: []function.Value{{Does: "Nothing"}}, Blocks: []function.Block{{ID: "entry"}}}}); err == nil || k.process == first {
			t.Errorf("a question that cannot be read: %v", err)
		}
	}
}
