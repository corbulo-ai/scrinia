// Package kafkajs is the catalogue of KafkaJS (npm:kafkajs): a consumer's run registers the eachMessage (or
// eachBatch) handler, which the consumer calls later, per message of the topics it subscribed to (a
// registered function is called).
//
// Keys: types/index.d.ts declares `export type Consumer = { …; run(config?: ConsumerRunConfig): Promise<void>; … }`
// (ConsumerRunConfig: eachBatch, eachMessage), so consumer.run(cfg) is (npm:kafkajs, Consumer, run). Read at 2.2.4
// (src/consumer/index.js run, src/consumer/runner.js: eachMessage is awaited per message with { topic, partition,
// message, heartbeat, pause }, the message's key and value bytes from the broker; partitions run concurrently up to
// partitionsConsumedConcurrently).
package kafkajs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"kafkajs"}

const pkg = "npm:kafkajs"

// Package is the KafkaJS catalogue package; its topics are Kafka's, which every Kafka client speaks.
var Package = &c.Package{ID: 75, Name: "kafkajs", Entries: entries(), Protocol: "kafka"}

func entries() []c.Entry {
	run := s.AsyncMade(1)
	for _, member := range []string{"eachMessage", "eachBatch"} {
		h := s.A0.At(member)
		run.Wire(c.Wiring{Kind: c.WireRegister, Handler: s.P(h), Entry: model.EntryConsumer, Runs: model.RunsConcurrent})
	}
	return []c.Entry{c.Rule(c.M(pkg, "Consumer", "run"), run.Entry())}
}
