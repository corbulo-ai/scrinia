package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/corbulo-ai/scrinia/verification/function"
	codemodel "github.com/corbulo-ai/scrinia/verification/model"
)

// spent says of each place of the models, once it is decided, how long it took, and what the engine and the reading of code have
// taken so far for all of them, the places beside one another each counted: a session that is cut has said where its time went.
type spent struct {
	now    func() time.Time
	tell   func(line string)
	engine function.Engine
	by     function.Grower

	asked, read atomic.Int64 // nanoseconds
}

func (s *spent) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	return timed{s, s.engine}.Ask(ctx, q)
}

func (s *spent) Keep() (kept function.Engine, end func() error) { return timed{s, s.engine}.Keep() }

// timed is an engine whose time is added to what is spent.
type timed struct {
	of     *spent
	engine function.Engine
}

func (t timed) Keep() (kept function.Engine, end func() error) {
	if k, can := t.engine.(function.Keeper); can {
		kept, end = k.Keep()
		return timed{t.of, kept}, end
	}
	return t, func() error { return nil }
}

func (t timed) Ask(ctx context.Context, q function.Question) (function.Answer, error) {
	defer t.of.adds(&t.of.asked, t.of.now())
	return t.engine.Ask(ctx, q)
}

func (s *spent) Grow(ctx context.Context, of *codemodel.Model, what []string) (*codemodel.Model, error) {
	defer s.adds(&s.read, s.now())
	return s.by.Grow(ctx, of, what)
}

func (s *spent) adds(to *atomic.Int64, since time.Time) { to.Add(int64(s.now().Sub(since))) }

// watch says it of each place, and passes on what it is told.
func (s *spent) watch(next func(string) func(string, int)) func(string) func(string, int) {
	return func(line string) func(string, int) {
		done, start := next(line), s.now()
		return func(place string, questions int) {
			done(place, questions)
			s.tell(fmt.Sprintf("event prove decided %s in %d ms, %d questions; so far the engine %d ms, reading code %d ms\n", place,
				s.now().Sub(start).Milliseconds(), questions, time.Duration(s.asked.Load()).Milliseconds(), time.Duration(s.read.Load()).Milliseconds()))
		}
	}
}
