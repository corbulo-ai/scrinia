// Package bullmq is the catalogue of BullMQ (npm:bullmq): a processor function a Worker is constructed with, which the
// worker calls later, per job taken from its queue (a registered function is called); and a job added to a
// queue, which invokes the processor of the workers of that queue (invocation by name, the queue's name).
//
// Keys: the entry exports the classes Worker and Queue (dist/esm/classes/worker.d.ts: `constructor(name: string,
// processor?: string | URL | null | Processor<DataType, ResultType, NameType>, opts?: WorkerOptions, Connection?:
// typeof RedisConnection)`; queue.d.ts: `constructor(name: string, opts?: QueueOptions, Connection?: typeof
// RedisConnection)`, `add(name: NameType, data: DataType, opts?: JobsOptions): Promise<Job<...>>`, `addBulk(jobs)`),
// so new Worker(queue, fn) is (npm:bullmq, Worker, constructor). A string or URL processor names a sandboxed file, no
// function of the program. Queue#add(name, data) adds a job named name to the queue its receiver was constructed for:
// the worker of that queue receives every job whatever its name, so the queue's name joins them — the Worker's
// argument 0, and the Queue's member name (QueueBase: `readonly name: string`, set from the constructor's argument
// 0), which add's topic reads.
package bullmq

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"bullmq"}

const pkg = "npm:bullmq"

// Package is the BullMQ catalogue package.
var Package = &c.Package{ID: 72, Name: "bullmq", Entries: entries()}

func entries() []c.Entry {
	name := s.Self.At("name")
	// add(name, data, opts) and addBulk(jobs) publish to the receiver's queue (its name); the job's data is the
	// message; the result is the job the library makes
	add := func(n uint8, data c.Endpoint) func() *s.S {
		return func() *s.S {
			return s.AsyncMade(n).Label(model.LabelPublish).Role(model.EffectTopic, name).Role(model.EffectData, data)
		}
	}
	// the processor runs per job, concurrently up to opts.concurrency, with the job (its data a message from
	// outside the program) and a token; its result is the job's return value, kept by the library. The queue's name
	// is the subscription's topic.
	return []c.Entry{
		s.R("constructor", func() *s.S {
			return s.Sig(4).Void().Into(name, s.A0).Role(model.EffectTopic, s.A0).Calls(c.Callback{Function: s.A1, When: c.WhenRepeated,
				Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputMessage}, c.Made()}}).
				Wire(c.Wiring{Kind: c.WireRegister, Handler: s.P(s.A1), Entry: model.EntryConsumer, Runs: model.RunsConcurrent})
		}).Rule(c.M(pkg, "Worker", "constructor")),
		s.R("constructor", func() *s.S { return s.Sig(3).Void().Into(name, s.A0) }).Rule(c.M(pkg, "Queue", "constructor")),
		s.R("add", add(3, s.A1)).Rule(c.M(pkg, "Queue", "add")),
		s.R("addBulk", add(1, s.A0)).Rule(c.M(pkg, "Queue", "addBulk")),
	}
}
