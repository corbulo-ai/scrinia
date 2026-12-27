package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// emitters are the interfaces declaring EventEmitter's listener members themselves (with typed overloads): a member
// is keyed on the declaring interface, so each is stated. @types/node 25.3.3 declares them on the global
// NodeJS.EventEmitter, which the events module's EventEmitter extends; its event-map classes (fs.FSWatcher,
// stream.Readable, child_process.ChildProcess, …) inherit them through EventEmitter.InternalEventEmitter (link
// follows the bases to the rule on NodeJS.EventEmitter); the classes below redeclare them.
var emitters = []struct {
	m    mod
	recv string
}{{"globalThis", "NodeJS.EventEmitter"}, {"node:http", "Server"}, {"node:https", "Server"},
	{"node:net", "Socket"}, {"node:fs", "ReadStream"}, {"node:fs", "WriteStream"},
	{"node:http", "OutgoingMessage"}, {"node:http", "ClientRequest"}, {"node:http", "IncomingMessage"}}

// eventEntries (inventory S17): on and its kin register the listener in argument 1 under the event in argument 0
// (W8), called after the call returns any number of times (once: at most once); emit publishes its arguments to
// the event's listeners (W10), which run before emit returns. The event name is each call's topic, so an emit of a
// constant name reaches the listeners registered under it (invocation by name).
func eventEntries() []c.Entry {
	listener := func(when c.When) func() *s.S {
		return func() *s.S { return s.Listener(2, 0, 1, when).Alias(s.Self).Role(model.EffectTopic, s.A0) }
	}
	rows := []s.Row{
		s.R("on", listener(c.WhenRepeated)),
		s.R("addListener", listener(c.WhenRepeated)),
		s.R("prependListener", listener(c.WhenRepeated)),
		s.R("once", listener(c.WhenLater)),
		s.R("prependOnceListener", listener(c.WhenLater)),
		s.R("off", func() *s.S { return s.Sig(2).Alias(s.Self) }),
		s.R("removeListener", func() *s.S { return s.Sig(2).Alias(s.Self) }),
		s.R("removeAllListeners", func() *s.S { return s.Sig(1).Alias(s.Self) }),
		s.R("emit", func() *s.S { return s.Publish(2).Throws().Role(model.EffectTopic, s.A0).Role(model.EffectData, s.A1) }),
	}
	var out []c.Entry
	for _, e := range emitters {
		out = append(out, e.m.methods(rows, e.recv)...)
	}
	ev := mod("node:events")
	// a call on an instance of node:events' EventEmitter is named on that class (the members its interface inherits
	// from NodeJS.EventEmitter are named on the receiver's declared type, link's UncheckedType row): the same rows,
	// but on and once, which the namespace's functions share (below)
	for _, r := range rows {
		if r.Name != "on" && r.Name != "once" {
			out = append(out, r.Rule(ev.cls("EventEmitter", r.Name)))
		}
	}
	// events.once(emitter, name) resolves with the next event's arguments; events.on iterates them
	waiters := []s.Row{
		s.R("once", func() *s.S { return s.AsyncMade(3).Event(c.EventJoin, s.A0).Label(model.LabelJoin) }),
		s.R("on", func() *s.S { return s.Sig(3).Fresh() }),
	}
	out = append(out, ev.rows(waiters)...)
	// node:events' class EventEmitter merges with a namespace EventEmitter declaring the functions on and once
	// (EventEmitter.on(emitter, name)), and an instance's on and once (NodeJS.EventEmitter's, which the class's
	// interface extends) are named on the same identity, node:events EventEmitter#on (§2: the namespace's function
	// names the namespace). One rule per key states both by the call's form: a function in argument 1 is an instance's
	// listener, registered under the event in argument 0; otherwise the namespace's waiter, whose promise or iterator
	// the rule leaves unstated.
	both := func(when c.When) func() *s.S {
		return func() *s.S {
			e, h := s.A0, s.A1
			fn := c.Arity(h, c.FormFunction)
			return s.Sig(3).Calls(c.Callback{Function: h, When: when, If: fn}).
				Wire(c.Wiring{Kind: c.WireRegister, Path: &e, Handler: &h, If: fn}).Role(model.EffectTopic, e)
		}
	}
	out = append(out, ev.methods([]s.Row{s.R("on", both(c.WhenRepeated)), s.R("once", both(c.WhenLater))}, "EventEmitter")...)
	return append(out, c.Rule(mod("globalThis").cls("NodeJS.EventEmitter", "listenerCount"), s.Test(2).Entry()))
}

// streamEntries: data written into a stream becomes the stream's elements; pipe sends the receiver's elements into
// the destination (whose write runs per chunk, later) and returns it; pipeline and finished report completion.
func streamEntries() []c.Entry {
	st, sp := mod("node:stream"), mod("node:stream/promises")
	write := []s.Row{
		s.R("write", func() *s.S {
			return s.Test(3).Into(s.Self.Elem(), s.A0).Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater, Params: []c.Passed{c.Made()}})
		}),
		s.R("end", func() *s.S {
			return s.Sig(3).Alias(s.Self).Into(s.Self.Elem(), s.A0).Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater})
		}),
	}
	read := []s.Row{
		s.R("read", func() *s.S { return s.ReadElem(1) }),
		s.R("pipe", func() *s.S { return s.Sig(2).Alias(s.A0).Into(s.A0.Elem(), s.Self.Elem()) }),
		s.R("unpipe", func() *s.S { return s.Sig(1).Alias(s.Self) }),
		s.R("push", func() *s.S { return s.Insert(2, s.A0) }),
		s.R("pause", func() *s.S { return s.Sig(0).Alias(s.Self) }),
		s.R("resume", func() *s.S { return s.Sig(0).Alias(s.Self) }),
		s.R("destroy", func() *s.S { return s.Sig(1).Alias(s.Self).Label(model.LabelCancel) }),
		s.R("[Symbol.asyncIterator]", func() *s.S { return s.Elements(0, s.Self.Elem()) }),
	}
	out := append(st.methods(write, "Writable", "Duplex"), st.methods(read, "Readable", "Duplex")...)
	return append(out,
		c.Rule(st.cls("typeof Readable", "from"), s.Sig(2).Fresh().Into(s.R0.Elem(), s.A0.Elem()).Entry()),
		// pipeline(source, ...transforms, destination, callback) returns the destination, the argument before the
		// callback, which no endpoint names: the result is one of the arguments from 1 on, and the source's data is
		// written into the later streams (transforms change it: Open)
		c.Rule(st.fn("pipeline"), s.Sig(2).Variadic().Copy(s.A1).Into(s.A1.Elem(), s.A0.Elem()).
			Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater, Params: []c.Passed{c.Made()}}).Open().Entry()),
		// finished returns a function that removes its listeners
		c.Rule(st.fn("finished"), s.ErrorFirst(3, c.LastFuncIndex).Fresh().Entry()),
		c.Rule(sp.fn("pipeline"), s.AsyncMade(2).Variadic().Into(s.A1.Elem(), s.A0.Elem()).Event(c.EventJoin, s.A0).Entry()),
		c.Rule(sp.fn("finished"), s.AsyncMade(2).Event(c.EventJoin, s.A0).Entry()),
		// createInterface(options) reads options.input; createInterface(input, output, completer, terminal) reads A0
		c.Rule(mod("node:readline").fn("createInterface"), s.Sig(4).Fresh().DeriveInto(s.R0.Elem(), s.A0.At("input").Elem(), s.A0.Elem()).Entry()),
	)
}
