// Package grpc is the catalogue of google.golang.org/grpc's service registration: a service descriptor
// lists each method's handler under its name (MethodDesc, StreamDesc) and names the service (ServiceDesc), and
// RegisterService hands the descriptor and the service implementation to the server, which runs a method's handler
// for each incoming call on a goroutine of its own. testdata/wiring_oracles.txt cites the library lines.
//
// Read at google.golang.org/grpc v1.78.0, the version of the shipped stub.
package grpc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	module = "google.golang.org/grpc"
	pkg    = module
)

// Package is the gRPC catalogue package.
var Package = &c.Package{ID: 53, Name: "grpc", Entries: entries(), Tables: tables()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	var out []c.Entry
	for _, recv := range []string{"Server", "ServiceRegistrar"} {
		e := c.Rule(c.M(pkg, recv, "RegisterService"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Table: &a0, Handler: &a1,
			Entry: model.EntryRPC, Runs: model.RunsConcurrent}}})
		e.Module, e.Versions = module, c.Versions{Min: "v1.78.0", Max: "v1.78.0"}
		out = append(out, e)
	}
	return out
}

func tables() []c.TableRule {
	return []c.TableRule{
		c.TableOf(c.Member{Pkg: pkg, Type: "MethodDesc", Name: "Handler"}, c.TableRule{Key: "MethodName"}),
		c.TableOf(c.Member{Pkg: pkg, Type: "StreamDesc", Name: "Handler"}, c.TableRule{Key: "StreamName"}),
		c.TableOf(c.Member{Pkg: pkg, Type: "ServiceDesc", Name: "ServiceName"}, c.TableRule{Name: true}),
	}
}
