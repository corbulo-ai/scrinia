// Package netrpc is the catalogue of net/rpc's registrations: a registered object's exported methods of the
// args/reply shape are the service's entries, each served under the service name (the name given, else the
// object's type name) and run by reflection for every request a connection reads.
// testdata/wiring_oracles.txt cites, per rule, where the library selects the methods and where it calls them.
//
// Read at the standard library of go1.25.7, the module toolchain.
package netrpc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "net/rpc"

// Package is the net/rpc catalogue package.
var Package = &c.Package{ID: 52, Name: "netrpc", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	// Each served method is selected by its shape (suitableMethods) and called by reflection on a goroutine of its
	// own per request (ServeCodec: go service.call), so two requests run it at once.
	served := func(path, handler *c.Endpoint) []c.Wiring {
		return []c.Wiring{{Kind: c.WireRegister, Path: path, Handler: handler, Entry: model.EntryRPC, Runs: model.RunsConcurrent,
			Methods: &c.MethodFilter{Form: c.MethodsShape, Shape: model.ShapeArgsReply, Key: c.KeyType}}}
	}
	return []c.Entry{
		c.Rule(c.Fn(pkg, "Register"), c.Entry{Wiring: served(nil, &a0)}),
		c.Rule(c.Fn(pkg, "RegisterName"), c.Entry{Wiring: served(&a0, &a1)}),
		c.Rule(c.M(pkg, "Server", "Register"), c.Entry{Wiring: served(nil, &a0)}),
		c.Rule(c.M(pkg, "Server", "RegisterName"), c.Entry{Wiring: served(&a0, &a1)}),
	}
}
