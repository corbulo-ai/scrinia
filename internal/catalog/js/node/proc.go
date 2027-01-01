package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// childEntries: node:child_process runs the command, file or module in argument 0 in another process. spawn, fork, exec and
// execFile leave it running and come back at once, whatever timeout they are given: that is the program's (node v22.12.0
// lib/child_process.js:122-166, 231-252, 323-458, 745-790). exec and execSync give their text to a shell (231-252, normalizeExecArgs); the
// others do where their options say so (shape.ShellOption), but not fork, which sets shell to false (122-166). The Sync forms wait for it to end (823-895), as untilEnded says.
func childEntries() []c.Entry {
	cp := mod("node:child_process")
	nowhere := c.Endpoint{} // a role of the call, with no operand
	out := []c.Entry{
		// exec and execFile return the ChildProcess; the callback, when given, receives (error, stdout, stderr)
		c.Rule(cp.fn("exec"), s.ErrorFirst(3, c.LastFuncIndex, c.Made(), c.Made()).Fresh().Label(model.LabelProcExec).Role(model.EffectCommandLine, s.A0).Role(model.EffectWaitNothing, nowhere).Entry()),
		c.Rule(cp.fn("execFile"), s.ShellOption(s.ErrorFirst(4, c.LastFuncIndex, c.Made(), c.Made()).Fresh().Label(model.LabelProcExec).Role(model.EffectWaitNothing, nowhere), true).Entry()),
		c.Rule(cp.fn("execSync"), untilEnded(s.Sig(2).Label(model.LabelProcExec).Role(model.EffectCommandLine, s.A0).Throws(), 1).Entry()),
		c.Rule(cp.fn("execFileSync"), s.ShellOption(untilEnded(s.Sig(3).Label(model.LabelProcExec).Throws(), 2), false).Entry()),
		c.Rule(cp.fn("spawn"), s.ShellOption(s.Sig(3).Label(model.LabelProcExec).Fresh().Role(model.EffectWaitNothing, nowhere), false).Entry()),
		c.Rule(cp.fn("spawnSync"), s.ShellOption(untilEnded(s.Sig(3).Label(model.LabelProcExec).Fresh(), 2), false).Entry()),
		c.Rule(cp.fn("fork"), s.Sig(3).Label(model.LabelProcExec).Role(model.EffectCommand, s.A0).RoleIf(model.EffectCommandArg, s.A1, *c.Arity(s.A1, c.FormList)).Fresh().Role(model.EffectWaitNothing, nowhere).Entry()),
		c.Rule(cp.cls("ChildProcess", "kill"), s.Test(1).Label(model.LabelProcExec).Entry()),
		c.Rule(cp.cls("ChildProcess", "send"), s.Test(4).Label(model.LabelProcExec, model.LabelPublish).Entry()),
	}
	return out
}

// syncOptions is the type whose members the Sync forms read; a member is known by its name, whatever type declares it.
const syncOptions = "SpawnSyncOptions"

func childCells() []c.Cell {
	const at = "node v22.12.0 "
	return []c.Cell{
		{Name: syncCell("timeout"), Field: &c.FieldRef{Pkg: "node:child_process", Type: syncOptions, Name: "timeout"},
			Source: at + "lib/child_process.js:833 (validateTimeout(options.timeout)), src/spawn_sync.cc:838-844"},
		{Name: syncCell("killSignal"), Field: &c.FieldRef{Pkg: "node:child_process", Type: syncOptions, Name: "killSignal"},
			Source: at + "lib/child_process.js:839 (sanitizeKillSignal(options.killSignal)), src/spawn_sync.cc:853-858"},
	}
}

func syncCell(member string) string { return "node:child_process." + syncOptions + "." + member }

// untilEnded states how long a Sync form whose options are its argument last waits (node v22.12.0 src/spawn_sync.cc): until
// the program ends. At options.timeout, a number of milliseconds (setTimer 483-499: only one above zero sets it), the
// program is sent options.killSignal, SIGTERM when there is none (391), and its pipes are closed (Kill, 599-641); the call
// goes on until it has ended. The list of arguments before the options may be left out (lib/child_process.js:263-268,
// 545-554): the argument there is then the options, where it is no list and the last one.
func untilEnded(e *s.S, last uint8) *s.S {
	e.Role(model.EffectWaitUnlimited, c.Endpoint{})
	of := func(options c.Endpoint, when ...c.Condition) {
		timeout, signal := c.CellOf(options, syncCell("timeout")), c.CellOf(options, syncCell("killSignal"))
		e.RoleIf(model.EffectWaitOwner, options, when...)
		for _, r := range []model.EffectRole{model.EffectWait, model.EffectWaitMilliseconds, model.EffectWaitNoneUnlimited, model.EffectWaitZeroUnlimited} {
			e.RoleIf(r, timeout, when...)
		}
		e.RoleIf(model.EffectWaitSignal, signal, when...)
	}
	of(c.Arg(last), *c.Arity(c.Arg(last), c.FormPassed)) // a spread may or may not pass it
	if last > 1 {
		of(c.Arg(last-1), *c.Arity(c.Arg(last), c.FormAbsent), *c.Arity(c.Arg(last-1), c.FormNotList))
	}
	return e
}

// workerEntries: node:worker_threads runs the module in argument 0 on a new thread (Spawn, X-26); messages between
// threads are published (W10).
func workerEntries() []c.Entry {
	w := mod("node:worker_threads")
	post := []s.Row{s.R("postMessage", func() *s.S { return s.Publish(2) })}
	out := w.methods(post, "Worker", "MessagePort", "BroadcastChannel")
	return append(out,
		c.Rule(w.cls("Worker", "constructor"), s.Sig(2).Void().Label(model.LabelSpawn).Role(model.EffectPath, s.A0).Entry()),
		c.Rule(w.cls("Worker", "terminate"), s.AsyncMade(0).Label(model.LabelCancel).Entry()),
		c.Rule(w.fn("receiveMessageOnPort"), s.Sig(1).Maybe().Entry()),
	)
}

// osEntries: node:os reads the host (the value differs per machine).
func osEntries() []c.Entry {
	o := mod("node:os")
	var out []c.Entry
	for _, f := range []string{"hostname", "platform", "arch", "type", "release", "version", "machine", "cpus", "totalmem",
		"freemem", "homedir", "tmpdir", "userInfo", "networkInterfaces", "loadavg", "endianness", "availableParallelism"} {
		out = append(out, ruleAt(o.fn(f), s.Sig(1).External(s.R0, model.InputHost).Label(model.LabelEnvRead)))
	}
	return append(out, c.Rule(o.fn("uptime"), s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead).Entry()))
}

// timerEntries: node:timers is the timer globals' module; node:timers/promises' timers resolve later with the
// value given.
func timerEntries() []c.Entry {
	t, tp := mod("node:timers"), mod("node:timers/promises")
	rows := []s.Row{
		s.R("setTimeout", func() *s.S { return s.Timer(3, 0, 2, c.WhenLater) }),
		s.R("setInterval", func() *s.S { return s.Timer(3, 0, 2, c.WhenRepeated) }),
		s.R("setImmediate", func() *s.S { return s.Timer(2, 0, 1, c.WhenLater) }),
		s.R("clearTimeout", func() *s.S { return s.Cancel(1) }),
		s.R("clearInterval", func() *s.S { return s.Cancel(1) }),
		s.R("clearImmediate", func() *s.S { return s.Cancel(1) }),
	}
	return append(t.rows(rows),
		c.Rule(tp.fn("setTimeout"), s.AsyncMade(3).Into(s.R0.Elem(), s.A1).Label(model.LabelSchedule).Entry()),
		c.Rule(tp.fn("setImmediate"), s.AsyncMade(2).Into(s.R0.Elem(), s.A0).Label(model.LabelSchedule).Entry()),
		c.Rule(tp.fn("setInterval"), s.Sig(3).Fresh().Into(s.R0.Elem(), s.A1).Label(model.LabelSchedule).Entry()),
	)
}

// utilEntries: node:util's helpers. promisify's result calls the function later with a callback appended: a
// function value whose contract is the wrapped function's (Open here).
func utilEntries() []c.Entry {
	u := mod("node:util")
	return []c.Entry{
		c.Rule(u.fn("promisify"), s.Sig(1).Fresh().Derive(s.A0).Open().Entry()),
		c.Rule(u.fn("callbackify"), s.Sig(1).Fresh().Derive(s.A0).Open().Entry()),
		c.Rule(u.fn("deprecate"), s.Sig(3).Fresh().Derive(s.A0).Open().Entry()),
		c.Rule(u.fn("inspect"), s.Pure(2, s.A0, s.A0.Elem()).Entry()),
		c.Rule(u.fn("format"), s.Pure(1, s.A0).Variadic().Entry()),
		c.Rule(u.fn("isDeepStrictEqual"), s.Test(2).Entry()),
		// parseArgs(config) parses config.args when given, else process.argv; an option's default
		// (config.options[name].default) also reaches the values, below a part no endpoint names: Open
		c.Rule(u.fn("parseArgs"), s.Sig(1).Fresh().DeriveInto(s.R0.Elem(), s.A0.At("args").Elem()).Label(model.LabelEnvRead).External(s.R0.Elem(), model.InputArgs).
			Throws().Open().Wire(c.Wiring{Kind: c.WireRequestParam, Source: model.InputArgs}).Entry()),
		c.Rule(u.fn("styleText"), s.Pure(2, s.A1).Entry()),
	}
}
