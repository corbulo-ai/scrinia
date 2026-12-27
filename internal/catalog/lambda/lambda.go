// Package lambda is the catalogue of github.com/aws/aws-lambda-go/lambda's entry: the handler function a Lambda
// program starts with, which the runtime calls later, per invocation (a registered function is called).
//
// Read at v1.47.0 (lambda/entry.go:44-75): Start, StartWithContext and StartWithOptions wrap the handler (a function of
// one of the accepted signatures, checked by reflection: handler.go NewHandler) and serve invocations from the
// Lambda runtime API until the process ends; the event each invocation decodes into the handler's input comes from
// outside the program.
package lambda

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	module = "github.com/aws/aws-lambda-go"
	pkg    = module + "/lambda"
)

// Package is the AWS Lambda Go catalogue package.
var Package = &c.Package{ID: 70, Name: "lambda", Entries: entries()}

func entries() []c.Entry {
	at := func(name string, handler uint8, params uint8) c.Entry {
		h := c.Arg(handler)
		e := c.Rule(c.Fn(pkg, name), c.Entry{
			Summary: &c.Summary{Params: params, Variadic: name == "StartWithOptions", NoReturn: true,
				Callbacks: []c.Callback{{Function: h, When: c.WhenRepeated}}},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &h, Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}})
		e.Module, e.Versions = module, c.Versions{Min: "v1.47.0", Max: "v1.47.0"}
		return e
	}
	return []c.Entry{at("Start", 0, 1), at("StartWithContext", 1, 2), at("StartWithOptions", 0, 2)}
}
