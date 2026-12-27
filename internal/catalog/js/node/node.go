// Package node is the catalogue of Node.js's core (tier Standard): the built-in modules (node:fs, node:path,
// node:http, node:child_process, node:crypto, node:events, node:stream, node:url, node:buffer, node:os,
// node:zlib, node:worker_threads, node:timers, node:util, node:dns, node:net, node:assert, node:test) and the
// globals @types/node adds (process, Buffer).
//
// Node's own JavaScript is not on the indexing machine and its bindings are C++: these are hand contracts (LIB-4),
// and a callee of a built-in module without one is a typed gap with reason Runtime (the Standard tier). The package's paths are
// every built-in module the language recognises (lang/typescript StandardModules, passed in by the registry), so a
// built-in module is Standard even where no contract names it yet.
//
// Keys: a module's function is (node:<name>, "", name), also when the
// module's declaration is `export =` an object (path, events: the object's members are the module's exports), and
// a class's member is (node:<name>, Class, member); process is a global of type NodeJS.Process, so process.exit is
// (globalThis, NodeJS.Process, exit) and a read of process.env.X is a member rule on NodeJS.ProcessEnv.
package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// New is the Node.js core catalogue package over the built-in modules named in modules (with the node: scheme).
func New(modules []string) *c.Package {
	return &c.Package{ID: 36, Name: "nodejs", Standard: true, Paths: modules,
		Entries: entries(), Members: members(), Cells: childCells()}
}

func entries() []c.Entry {
	var out []c.Entry
	for _, part := range [][]c.Entry{processEntries(), fsEntries(), pathEntries(), httpEntries(), netEntries(), childEntries(),
		workerEntries(), osEntries(), timerEntries(), utilEntries(), cryptoEntries(), zlibEntries(), bufferEntries(),
		eventEntries(), streamEntries(), assertEntries(), testEntries()} {
		out = append(out, part...)
	}
	return out
}

// mod is a module of Node's core: fn names its functions, cls a class member.
type mod string

func (m mod) fn(name string) c.Callee        { return c.Fn(string(m), name) }
func (m mod) cls(recv, name string) c.Callee { return c.M(string(m), recv, name) }

// rows states each row as a function of every module in mods (fs and its node:fs alias spellings are one module).
func (m mod) rows(rows []s.Row) []c.Entry {
	var out []c.Entry
	for _, r := range rows {
		out = append(out, r.Rule(m.fn(r.Name)))
	}
	return out
}

// methods states each row as a member of every receiver class.
func (m mod) methods(rows []s.Row, recvs ...string) []c.Entry {
	var out []c.Entry
	for _, r := range rows {
		for _, recv := range recvs {
			out = append(out, r.Rule(m.cls(recv, r.Name)))
		}
	}
	return out
}

const process = "NodeJS.Process"

// processEntries: the process global. exit and abort end the process (no finally block runs; bound only when
// process is the global, which the language's resolver establishes: a local named process is not this).
func processEntries() []c.Entry {
	g := mod(s.Global)
	rows := []s.Row{
		s.R("exit", func() *s.S { return s.Exit(1) }),
		s.R("abort", func() *s.S { return s.Exit(0) }),
		s.R("reallyExit", func() *s.S { return s.Exit(1) }),
		s.R("nextTick", func() *s.S { return s.Timer(2, 0, 1, c.WhenLater) }),
		s.R("cwd", func() *s.S { return s.Sig(0).External(s.R0, model.InputHost).Label(model.LabelEnvRead) }),
		s.R("chdir", func() *s.S { return s.Sig(1).Void().Label(model.LabelFile).Role(model.EffectPath, s.A0).Throws() }),
		s.R("kill", func() *s.S { return s.Test(2).Label(model.LabelProcExec).Throws() }),
		s.R("uptime", func() *s.S { return s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead) }),
		s.R("hrtime", func() *s.S { return s.Sig(1).Fresh().Label(model.LabelTimeRead) }),
		s.R("memoryUsage", func() *s.S { return s.Sig(0).Fresh().Label(model.LabelEnvRead) }),
		s.R("cpuUsage", func() *s.S { return s.Sig(1).Fresh().Label(model.LabelEnvRead) }),
		s.R("emitWarning", func() *s.S { return s.Log(4) }),
		// on and its kin register the listener in argument 1 under the process event named in argument 0; under
		// "unhandledRejection" the runtime calls it with each rejection no handler on its promise takes, instead of
		// ending the process (Node process.md, Event 'unhandledRejection')
		s.R("on", func() *s.S { return rejectionListener(c.WhenRepeated) }), // `): this`
		s.R("addListener", func() *s.S { return rejectionListener(c.WhenRepeated) }),
		s.R("prependListener", func() *s.S { return rejectionListener(c.WhenRepeated) }),
		s.R("once", func() *s.S { return rejectionListener(c.WhenLater) }),
		s.R("prependOnceListener", func() *s.S { return rejectionListener(c.WhenLater) }),
		s.R("send", func() *s.S { return s.Publish(4).Label(model.LabelProcExec) }),
	}
	return append(g.methods(rows, process),
		c.Rule(g.cls("NodeJS.HRTime", "bigint"), s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead).Entry()),
	)
}

// rejectionListener is a process listener registration whose event, written as "unhandledRejection", makes the
// listener the process-wide rejection handler.
func rejectionListener(when c.When) *s.S {
	return s.Listener(2, 0, 1, when).Alias(s.Self).LabelIfText(model.LabelRejectionHandler, s.A0, "unhandledRejection")
}

// members: process.env.X is a read of the environment variable X (as os.Getenv in Go), process.env a read of the
// whole environment (as os.environ in Python); process.argv is the command line.
func members() []c.MemberRule {
	return []c.MemberRule{
		c.MemberOf(c.Member{Pkg: s.Global, Type: "NodeJS.ProcessEnv"}, c.MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Input: model.InputEnv,
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, KeyIsMember: true}}}),
		// the environment itself, read whole: parse(process.env), const { PORT } = process.env
		c.MemberOf(c.Member{Pkg: s.Global, Type: process, Name: "env"}, c.MemberRule{Input: model.InputEnv}),
		c.MemberOf(c.Member{Pkg: s.Global, Type: process, Name: "argv"}, c.MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Input: model.InputArgs,
			Wiring: []c.Wiring{{Kind: c.WireRequestParam, Source: model.InputArgs}}}),
		// an inbound message's headers (a server's request, a client's response; express's Request inherits it):
		// a value from outside, with no wiring since the class serves both directions
		c.MemberOf(c.Member{Pkg: "node:http", Type: "IncomingMessage", Name: "headers"}, c.MemberRule{Input: model.InputHeader}),
	}
}
