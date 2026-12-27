package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// view is which program a resolution is for: the type checker's (conditions include "types", declaration files
// are candidates) or the run time's (no "types", no declaration files).
type view uint8

const (
	viewTypes view = iota + 1
	viewRuntime
)

var viewNames = map[view]string{viewTypes: "types", viewRuntime: "runtime"}

// outcomeKind is how one dependency resolved.
type outcomeKind uint8

const (
	outExact      outcomeKind = iota + 1 // one file of the checkout
	outClosed                            // the views reach different files: all are stored, each with its condition
	outStandard                          // a Node built-in module (Standard tier)
	outUnresolved                        // nothing in the checkout provides it, with a typed reason
	outOpen                              // the module that runs is not established: named at run time, or only its declaration file is reached
	outStub                              // nothing in the checkout provides it; the stub artifact holds its entry (Known tier)
	outNone                              // no module under this configuration (the classic JSX runtime: its factory is a binding of the file)
)

var outcomeNames = map[outcomeKind]string{outExact: "exact", outClosed: "closed", outStandard: "standard",
	outUnresolved: "unresolved", outOpen: "open", outStub: "stub", outNone: "none"}

// alt is one alternative of an outcome: the file a view reached and the condition key or package field it
// matched under ("" for a path the specifier names).
type alt struct {
	view view
	key  string
	path string
}

// outcome is the resolution of one dependency under one configuration.
type outcome struct {
	kind   outcomeKind
	alts   []alt        // exact: one; closed: one per view
	std    string       // standard: the module's identity ("node:fs")
	reason model.Reason // unresolved and open
	detail string       // what was tried or found (build-output mapping, the locked version)
	method string       // how it resolved: relative, paths, baseUrl, imports, self, package, classic, reference
	locked string       // unresolved bare specifier: the exact version a lockfile records
	spec   string       // the specifier resolved when the fact states none of its own (the JSX runtime's module)
}

// hit is what one view reached.
type hit struct {
	path, key, method, detail string
}

// miss is why a view reached nothing.
type miss struct {
	reason  model.Reason
	detail  string
	blocked bool // a null exports or imports target: resolution stops here
}

func missing(detail string) *miss {
	return &miss{reason: model.ReasonMissingDependency, detail: detail}
}

func unsupported(detail string) *miss {
	return &miss{reason: model.ReasonUnsupportedConstruct, detail: detail}
}

func misconfigured(detail string) *miss {
	return &miss{reason: model.ReasonConfiguration, detail: detail}
}
