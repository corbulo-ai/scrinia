// Package systemd is the catalogue of systemd's files (format unitfile): how the host runs a service, when a timer starts
// it, and the variables it is started with.
package systemd

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the systemd catalogue package.
var Package = &c.Package{ID: 206, Name: "systemd", Docs: []c.DocRule{
	{Format: "unitfile", Match: c.DocMatch{Exts: []string{".service"}}, Interp: c.InterpUnit, Entries: service(true), Source: source},
	// One service is one process at a time, started once however often it is asked to; a template (NAME@.service) is one for
	// each instance.
	{Format: "unitfile", Match: c.DocMatch{Exts: []string{".service"}, Except: []string{"@.service"}}, Interp: c.InterpUnit,
		Entries: []c.DocEntry{{At: []string{"units", "*", "Service"}, Form: c.FormValue, ScalarOnly: true, Role: model.KeyRunCopies,
			Default: "1", Scopes: unit(false)}},
		Source: "systemd.unit(5) (a unit started again while it runs is left as it is; templates and their instances)"},
	root(c.DocMatch{States: []c.DocText{installed("WantedBy"), installed("RequiredBy")}}),
	root(c.DocMatch{Dirs: []string{"systemd/system"}}),
	{Format: "unitfile", Match: c.DocMatch{Exts: []string{".conf"}}, Interp: c.InterpUnit, Entries: service(false),
		Source: "systemd.unit(5) (NAME.service.d/*.conf: settings read after the unit's own); " + source},
	{Format: "unitfile", Match: c.DocMatch{Exts: []string{".timer"}}, Interp: c.InterpUnit, Entries: timer(),
		Source: "systemd.timer(5) (OnCalendar, OnActiveSec, OnBootSec, OnStartupSec, OnUnitActiveSec, OnUnitInactiveSec, OnClockChange, OnTimezoneChange; Unit: the service of " +
			"the timer's name by default)"},
}}

// root is the rule that a service which names no user runs as root. It holds of a service of the system manager alone; one of a
// user's manager runs as that user. A file says which it is where match holds.
func root(match c.DocMatch) c.DocRule {
	match.Exts, match.Outside = []string{".service"}, []string{"user"}
	return c.DocRule{Format: "unitfile", Match: match, Interp: c.InterpUnit,
		Entries: []c.DocEntry{{At: []string{"units", "*", "Service"}, Form: c.FormValue, ScalarOnly: true, Role: model.KeyRunUser,
			Default: "root", DefaultKey: "User", Scopes: unit(false)}},
		Source: "systemd.exec(5) (User: root by default for services of the system manager; for those of a user, that user), systemd.unit(5) " +
			"(unit search paths: systemd/system and systemd/user), systemd.special(7) (units managed by the system manager)"}
}

// installed is a service that member name of its section Install has the system manager start: a user's manager has no such target.
func installed(name string) c.DocText {
	return c.DocText{At: []string{"units", "*", "Install", name}, Words: []string{"multi-user.target", "graphical.target", "sysinit.target", "network.target",
		"network-online.target", "local-fs.target", "remote-fs.target", "rescue.target", "emergency.target", "getty.target", "reboot.target",
		"halt.target", "poweroff.target"}}
}

// source names the manuals of systemd 249. Its defaults are those the tool documents: a host may state others in system.conf.
const source = "systemd 249: systemd.service(5) (ExecStart; Restart: no by default; RestartSec: 100ms; RuntimeMaxSec; TimeoutSec; WatchdogSec), systemd.exec(5) " +
	"(Environment, EnvironmentFile, PassEnvironment, WorkingDirectory, User, DynamicUser, Limit…), systemd.kill(5) (KillSignal: SIGTERM by default), " +
	"systemd-system.conf(5) (DefaultTimeoutStopSec: 90s, DefaultStartLimitIntervalSec: 10s, DefaultStartLimitBurst: 5), " +
	"systemd.resource-control(5) (MemoryMax, TasksMax), systemd.unit(5) (After, StartLimitIntervalSec, StartLimitBurst)"

// unit is the scope of the service a file speaks of; changes says that another file declares it.
func unit(changes bool) []c.DocScope {
	return []c.DocScope{{Depth: 1, Kind: model.DataScopeService, Changes: changes}}
}

// service are the settings of a service: its own, with the values documented for those it does not state, or those of a
// file that changes it.
func service(own bool) []c.DocEntry {
	scope := unit(!own)
	at := func(section, name string) []string { return []string{"units", "*", section, name} }
	of := func(unsaid, section, name string, role model.KeyRole) c.DocEntry {
		if !own {
			unsaid = ""
		}
		return c.DocEntry{At: at(section, name), Form: c.FormValue, Role: role, Default: unsaid, Scopes: scope}
	}
	is := func(role model.KeyRole, unsaid, name string) c.DocEntry { return of(unsaid, "Service", name, role) }
	out := []c.DocEntry{
		is(model.KeyRunEntrypoint, "", "ExecStart"),
		is(model.KeyRunDirectory, "", "WorkingDirectory"),
		is(model.KeyRunUser, "", "User"),
		is(model.KeyRunUser, "", "DynamicUser"), // yes: a user made when it starts, of the name User gives
		is(model.KeyRunRestart, "no", "Restart"),
		is(model.KeyRunRestartWait, "100ms", "RestartSec"),
		of("5", "Unit", "StartLimitBurst", model.KeyRunStartsMax),
		of("", "Service", "StartLimitBurst", model.KeyRunStartsMax),
		of("10s", "Unit", "StartLimitIntervalSec", model.KeyRunStartsWindow),
		of("", "Unit", "StartLimitInterval", model.KeyRunStartsWindow), // its name before systemd 230, in either section
		of("", "Service", "StartLimitInterval", model.KeyRunStartsWindow),
		is(model.KeyRunTimeLimit, "", "RuntimeMaxSec"),
		is(model.KeyRunStopTime, "90s", "TimeoutStopSec"),
		is(model.KeyRunStopSignal, "SIGTERM", "KillSignal"),
		is(model.KeyRunAlive, "", "WatchdogSec"),
		is(model.KeyRunMemory, "", "MemoryMax"),
		{At: at("Unit", "After"), Form: c.FormNames, Role: model.KeyRunAfter, Scopes: scope},
		{At: at("Service", "Environment"), Form: c.FormElement, Role: model.KeySets, Bare: model.KeyPasses, Cell: model.CellEnv, Scopes: scope},
		{At: at("Service", "PassEnvironment"), Form: c.FormElement, Role: model.KeySets, Bare: model.KeyPasses, Cell: model.CellEnv, Scopes: scope},
		{At: at("Service", "EnvironmentFile"), Form: c.FormScalar, Role: model.KeyImportsAll, Cell: model.CellFile, Scopes: scope},
	}
	for _, name := range limits {
		out = append(out, is(model.KeyRunLimit, "", name))
	}
	return out
}

// limits are the settings that limit what a service takes and fail what it asks for past that, or end it. LimitRSS is none:
// it has no effect on Linux.
var limits = []string{"LimitNOFILE", "LimitNPROC", "LimitAS", "LimitDATA", "LimitSTACK", "LimitFSIZE", "LimitMEMLOCK", "LimitLOCKS",
	"LimitSIGPENDING", "LimitMSGQUEUE", "LimitCPU", "LimitRTTIME", "TasksMax"}

// timer are the settings that say when a timer starts its service.
func timer() []c.DocEntry {
	var out []c.DocEntry
	for _, name := range []string{"OnCalendar", "OnActiveSec", "OnBootSec", "OnStartupSec", "OnUnitActiveSec", "OnUnitInactiveSec",
		"OnClockChange", "OnTimezoneChange"} {
		out = append(out, c.DocEntry{At: []string{"units", "*", "Timer", name}, Form: c.FormValue, Role: model.KeyRunSchedule, Scopes: unit(true)})
	}
	return out
}
