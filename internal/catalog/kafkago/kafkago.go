// Package kafkago is the catalogue of github.com/segmentio/kafka-go's reader and writer: a reader of a topic, whose
// ReadMessage returns the next message published to it (a consumer's loop calls its handler with each), and a writer
// to a topic, whose WriteMessages publishes (the payload hop and the invocation by name, memgraph's network run: the
// topic is the binding key).
//
// Read at v0.4.47 (reader.go NewReader, ReadMessage, FetchMessage; writer.go Writer.Topic, WriteMessages; message.go
// Message: Value is the bytes published). A message's own Topic field, used by a Writer with no Topic, is not stated:
// such a write names no topic.
package kafkago

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"kafkago", "segmentio"}

const pkg = "github.com/segmentio/kafka-go"

// Package is the kafka-go catalogue package; its topics are Kafka's, which every Kafka client speaks.
var Package = &c.Package{ID: 76, Name: "kafka-go", Entries: entries(), Protocol: "kafka"}

func entries() []c.Entry {
	at := func(e c.Entry) c.Entry {
		e.Module, e.Versions = pkg, c.Versions{Min: "v0.4.47", Max: "v0.4.47"}
		return e
	}
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	// ReadMessage and FetchMessage wait for the reader's next message: it comes from the broker, of the topic the
	// reader was made for (the receiver's origins end at NewReader, the subscription)
	read := c.Entry{Labels: []model.LabelKind{model.LabelBlocking}, Summary: &c.Summary{Params: 1, NResults: 2, Results: fresh,
		Flows:     []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}},
		Externals: []c.External{{To: c.Res(0), Source: model.InputMessage, Body: "Value"}}}}
	return []c.Entry{
		// reader.go NewReader makes a reader of config.Topic
		at(c.Rule(c.Fn(pkg, "NewReader"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectTopic, At: c.Arg(0).At("Topic")}}, RolesComplete: true,
			Summary: &c.Summary{Params: 1, NResults: 1, Results: fresh}})),
		at(c.Rule(c.M(pkg, "Reader", "ReadMessage"), read)),
		at(c.Rule(c.M(pkg, "Reader", "FetchMessage"), read)),
		// writer.go WriteMessages publishes the messages to the writer's Topic
		at(c.Rule(c.M(pkg, "Writer", "WriteMessages"), c.Entry{Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: c.Recv().At("Topic")}, {Role: model.EffectData, At: c.Arg(1)}}, RolesComplete: true,
			RolesVariadic: true, Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1}})),
	}
}
