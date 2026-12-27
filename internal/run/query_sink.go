package run

import "context"

// querySinkKey is the context key of the sink a piece of work's queries also report to (WithQuerySink).
type querySinkKey struct{}

// WithQuerySink returns ctx carrying s: a held graph's queries run under the returned context report their
// QueryAnswered, QueryPlaced and QueryProgress events to s as well as to the holder's sink, so a reader that runs many
// pieces of work over one held graph (a service answering several callers at once) can tell whose queries visited what. s receives them serially. A context already carrying a sink carries both:
// the events reach the outer sink too.
func WithQuerySink(ctx context.Context, s Sink) context.Context {
	if outer := QuerySinkOf(ctx); outer != nil {
		s = bothSinks{s, outer}
	}
	return context.WithValue(ctx, querySinkKey{}, s)
}

// QuerySinkOf is the query sink ctx carries (WithQuerySink), or nil.
func QuerySinkOf(ctx context.Context) Sink {
	s, _ := ctx.Value(querySinkKey{}).(Sink)
	return s
}

// bothSinks delivers each event to the inner sink, then to the outer.
type bothSinks [2]Sink

func (b bothSinks) Emit(e Event) {
	b[0].Emit(e)
	b[1].Emit(e)
}
