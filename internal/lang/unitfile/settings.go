package unitfile

import (
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// kind is how a setting's value is read.
type kind uint8

const (
	other       kind = iota // a setting nothing is made of: the text of its line, or of each one where it has several
	assignments             // NAME=value words, quoted or not; of two for one name the last counts
	names                   // words, quoted or not, each one the setting takes (accepts): variables, exit statuses
	unsets                  // names of variables, or assignments, taken out of what any other setting gives the service
	units                   // names of units: no quotes, a backslash is part of the name, and an empty value takes nothing back
	times                   // the texts of all lines, each a moment or a time after an event: an empty one of any takes all of a timer back
	files                   // the paths of all lines; a minus before one says that the file may be missing
	command                 // the words of the command each line states
	single                  // one text: the last line that states one the service manager takes (accepts)
)

// setting is a setting by its section and name: how it is read and which texts the service manager takes. One it does not take
// it skips, and what was stated before stands; a text that is fatal, it does not load the unit for.
type setting struct {
	kind    kind
	accepts func(text string) bool
	fatal   bool
	minus   bool // a minus before the text says to go on without it: such a text is skipped, never fatal
	resets  bool // an empty value takes back what was stated; of any other single setting it is one more text not taken
	becomes func(text string) string
	runs    bool // the text is a command, checked as ExecStart is
}

// settings are the settings something is made of (systemd.service(5), .exec(5), .kill(5), .resource-control(5), .unit(5),
// .timer(5), and what systemd 249 does with each text).
var settings = func() map[string]setting {
	span := setting{kind: single, accepts: isSpan}
	starts := setting{kind: single, accepts: isCount}
	out := map[string]setting{
		"Unit.After": {kind: units}, "Unit.StartLimitIntervalSec": span, "Unit.StartLimitInterval": span, "Service.StartLimitInterval": span,
		"Unit.StartLimitBurst": starts, "Service.StartLimitBurst": starts,
		"Service.ExecStart": {kind: command}, "Service.Environment": {kind: assignments}, "Service.PassEnvironment": {kind: names, accepts: variable.MatchString}, "Service.UnsetEnvironment": {kind: unsets},
		"Service.EnvironmentFile": {kind: files},
		"Service.Restart":         {kind: single, accepts: func(s string) bool { return slices.Contains(restarts, s) }},
		"Service.Type":            {kind: single, accepts: func(s string) bool { return slices.Contains(types, s) }},
		"Service.RestartSec":      span, "Service.TimeoutStartSec": span, "Service.TimeoutStopSec": span, "Service.RuntimeMaxSec": span, "Service.WatchdogSec": span,
		"Service.KillSignal":       {kind: single, accepts: isSignal},
		"Service.User":             {kind: single, accepts: isUser, fatal: true, resets: true},
		"Service.Group":            {kind: single, accepts: isUser, fatal: true, resets: true},
		"Service.BusName":          {kind: single, accepts: busName.MatchString},
		"Service.PAMName":          {kind: single, accepts: func(s string) bool { return s != "" }, resets: true},
		"Service.KillMode":         {kind: single, accepts: func(s string) bool { return slices.Contains(killModes, s) }, resets: true},
		"Unit.SuccessAction":       {kind: single, accepts: func(s string) bool { return slices.Contains(actions, s) }},
		"Service.DynamicUser":      {kind: single, accepts: isBool, fatal: true, becomes: boolean},
		"Service.RemainAfterExit":  {kind: single, accepts: isBool, becomes: boolean},
		"Service.WorkingDirectory": {kind: single, accepts: isDirectory, fatal: true, minus: true, resets: true, becomes: directory},
		"Service.MemoryMax":        {kind: single, accepts: func(s string) bool { return isShare(s) || isSize(s) && !isZero(s) }, resets: true},
		"Service.TasksMax":         {kind: single, accepts: func(s string) bool { return isShare(s) || isCount(s) && !isZero(s) }, resets: true},
	}
	for _, name := range []string{"SuccessExitStatus", "RestartPreventExitStatus", "RestartForceExitStatus"} {
		out["Service."+name] = setting{kind: names, accepts: isStatus}
	}
	for _, name := range []string{"ExecCondition", "ExecStartPre", "ExecStartPost", "ExecReload", "ExecStop", "ExecStopPost"} {
		out["Service."+name] = setting{runs: true}
	}
	for _, name := range []string{"OnActiveSec", "OnBootSec", "OnStartupSec", "OnUnitActiveSec", "OnUnitInactiveSec"} {
		out["Timer."+name] = setting{kind: times, accepts: isSpan}
	}
	for _, name := range []string{"OnClockChange", "OnTimezoneChange"} {
		out["Timer."+name] = setting{kind: single, accepts: isBool, becomes: boolean}
	}
	out["Timer.OnCalendar"] = setting{kind: times, accepts: isCalendar}
	out["Timer.Unit"] = setting{kind: single, accepts: func(s string) bool { return unitName.MatchString(s) && path.Ext(s) != ".timer" }}
	for _, name := range []string{"LimitNOFILE", "LimitNPROC", "LimitLOCKS", "LimitSIGPENDING"} {
		out["Service."+name] = setting{kind: single, accepts: limit(count)}
	}
	for _, name := range []string{"LimitAS", "LimitDATA", "LimitSTACK", "LimitFSIZE", "LimitMEMLOCK", "LimitMSGQUEUE"} {
		out["Service."+name] = setting{kind: single, accepts: limit(size)}
	}
	for _, name := range []string{"LimitCPU", "LimitRTTIME"} {
		out["Service."+name] = setting{kind: single, accepts: limit(span1)}
	}
	return out
}()

var (
	restarts  = []string{"no", "on-success", "on-failure", "on-abnormal", "on-watchdog", "on-abort", "always"}
	types     = []string{"simple", "exec", "forking", "oneshot", "dbus", "notify", "notify-reload", "idle"}
	killModes = []string{"control-group", "process", "mixed", "none"}
	actions   = strings.Fields("none reboot reboot-force reboot-immediate poweroff poweroff-force poweroff-immediate exit exit-force " +
		"soft-reboot soft-reboot-force kexec kexec-force halt halt-force halt-immediate")
	signals = strings.Fields("HUP INT QUIT ILL TRAP ABRT BUS FPE KILL USR1 SEGV USR2 PIPE ALRM TERM STKFLT CHLD CONT STOP TSTP TTIN TTOU URG " +
		"XCPU XFSZ VTALRM PROF WINCH IO PWR SYS")

	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	variable   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	unitName   = regexp.MustCompile(`^[A-Za-z0-9:_.\\@%-]+\.(service|socket|device|mount|automount|swap|target|path|timer|slice|scope)$`)
	control    = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	special    = regexp.MustCompile(`[\x00-\x1f\x7f"'\\]`) // what no name of a program may hold
	busName    = regexp.MustCompile(`^[A-Za-z_-][A-Za-z0-9_-]*(\.[A-Za-z_-][A-Za-z0-9_-]*)+$`)
	statusName = regexp.MustCompile(`^[A-Z][A-Z_]*$`)
	realTime   = regexp.MustCompile(`^(SIG)?RT(MIN(\+([0-9]|[12][0-9]|30))?|MAX(-([0-9]|[12][0-9]|30))?)$`)
	share      = regexp.MustCompile(`^(100(\.0{1,2})?|\d{1,2}(\.\d{1,2})?)%$`)
	spanPart   = regexp.MustCompile(`^\s*\+?([0-9]+(?:\.[0-9]+)?|\.[0-9]+)\s*(seconds|second|sec|s|minutes|minute|min|months|month|M|msec|ms|m|hours|hour|hr|h|days|day|d|weeks|week|w|years|year|y|usec|us|µs|μs)?`)
	sizePart   = regexp.MustCompile(`^\s*\+?(\d+(?:\.\d*)?)\s*([EPTGMKB]?)`)
)

// What a manual of systemd lists and version 249 skips: texts of a setting, settings that change what another one says, and
// specifiers.
var (
	laterTexts = map[string][]string{
		"Service.Type":       {"notify-reload"},
		"Unit.SuccessAction": {"soft-reboot", "soft-reboot-force", "kexec", "kexec-force", "halt", "halt-force", "halt-immediate"},
	}
	laterSettings = []string{
		"Service.ExitType",     // when the service counts as ended, and so when it is started again
		"Service.RestartSteps", // with the next, a wait that grows from RestartSec
		"Service.RestartMaxDelaySec",
		"Service.RuntimeRandomizedExtraSec", // a time added to RuntimeMaxSec
	}
	laterSpecifiers = "dDqyY"
)

// later reports a line of a unit written for a service manager after version 249, which skips it: it is read as the later
// manual says, and what an older one makes of the unit differs. Of a setting nothing is made of, that is not looked at.
func later(section, key, value string) bool {
	name := section + "." + key
	if slices.Contains(laterSettings, name) || slices.Contains(laterTexts[name], value) {
		return true
	}
	if _, read := settings[name]; !read {
		return false
	}
	for i := 0; i+1 < len(value); i++ {
		if value[i] == '%' {
			i++ // a percent after it is one, and starts nothing
			if strings.IndexByte(laterSpecifiers, value[i]) >= 0 {
				return true
			}
		}
	}
	return false
}

// isBool reports a word for yes or no (systemd.syntax(7)); boolean is which.
func isBool(s string) bool {
	return slices.Contains([]string{"1", "yes", "y", "true", "t", "on", "0", "no", "n", "false", "f", "off"}, strings.ToLower(s))
}

func boolean(s string) string {
	if slices.Contains([]string{"1", "yes", "y", "true", "t", "on"}, strings.ToLower(s)) {
		return "yes"
	}
	return "no"
}

// span1 is a time in seconds, its parts added up (systemd.time(7)): 1h 30min.
func span1(s string) (total float64, ok bool) {
	unit := map[string]float64{"": 1, "s": 1, "sec": 1, "second": 1, "seconds": 1, "m": 60, "min": 60, "minute": 60, "minutes": 60, "h": 3600, "hr": 3600,
		"hour": 3600, "hours": 3600, "d": 86400, "day": 86400, "days": 86400, "w": 604800, "week": 604800, "weeks": 604800, "M": 2629800, "month": 2629800,
		"months": 2629800, "y": 31557600, "year": 31557600, "years": 31557600, "ms": 1e-3, "msec": 1e-3, "us": 1e-6, "usec": 1e-6, "µs": 1e-6, "μs": 1e-6}
	for strings.Trim(s, blank) != "" {
		m := spanPart.FindStringSubmatch(s)
		if m == nil {
			return 0, false
		}
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, false
		}
		total, ok = total+n*unit[m[2]], true
		s = s[len(m[0]):]
	}
	return total, ok
}

func isSpan(s string) bool {
	if s == "infinity" {
		return true
	}
	_, ok := span1(s)
	return ok
}

// size is a number of bytes, its parts added up, the largest unit first: 1G 5M.
func size(s string) (total float64, ok bool) {
	const units = "BKMGTPE"
	last := len(units)
	for strings.Trim(s, blank) != "" {
		m := sizePart.FindStringSubmatch(s)
		if m == nil {
			return 0, false
		}
		u := max(strings.Index(units, m[2]), 0)
		if u >= last {
			return 0, false
		}
		last = u
		n, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, false
		}
		for range u {
			n *= 1024
		}
		total, ok = total+n, true
		s = s[len(m[0]):]
	}
	return total, ok
}

func isSize(s string) bool {
	_, ok := size(s)
	return ok || s == "infinity"
}

// count is a number, in the notation of C: 0x10 and 010 are one of base 16 and of base 8.
func count(s string) (float64, bool) {
	s = strings.TrimPrefix(strings.TrimLeft(s, blank), "+")
	if strings.Contains(s, "_") || strings.HasPrefix(strings.ToLower(s), "0o") || strings.HasPrefix(strings.ToLower(s), "0b") {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 0, 64)
	return float64(n), err == nil
}

func isCount(s string) bool {
	_, ok := count(s)
	return ok || s == "infinity"
}

func isZero(s string) bool {
	n, ok := size(s)
	return ok && n < 1
}

func isShare(s string) bool { return share.MatchString(s) && strings.Trim(s, "0.%") != "" }

// limit accepts one limit, or a soft and a hard one, the soft one not above the other.
func limit(read func(string) (float64, bool)) func(string) bool {
	one := func(s string) (float64, bool) {
		if s == "infinity" {
			return 1e300, true
		}
		return read(s)
	}
	return func(s string) bool {
		soft, hard, two := strings.Cut(s, ":")
		a, ok := one(soft)
		if !two || !ok {
			return ok
		}
		b, ok := one(hard)
		return ok && a <= b
	}
}

// lastSignal is Linux's highest signal (signal(7): SIGRTMAX).
const lastSignal = 64

func isSignal(s string) bool {
	if n, err := strconv.Atoi(s); err == nil {
		return n > 0 && n <= lastSignal
	}
	return slices.Contains(signals, strings.TrimPrefix(s, "SIG")) || realTime.MatchString(s)
}

// isStatus reports how a process can end: a number an exit gives, the name of one (systemd.exec(5), process exit codes) or a
// signal.
func isStatus(s string) bool {
	if _, err := strconv.ParseUint(s, 10, 8); err == nil {
		return true
	}
	return statusName.MatchString(s) || isSignal(s) && strings.Trim(s, "0123456789") != ""
}

// isUser reports a name or a number of a user, by the lenient rules a unit is read with (systemd.io, user names).
func isUser(s string) bool {
	if strings.Trim(s, "0123456789") == "" {
		n, err := strconv.ParseUint(s, 10, 32)
		return err == nil && n != 1<<32-1 && n != 1<<16-1 && (s == "0" || s[0] != '0')
	}
	if s == "." || s == ".." || strings.ContainsAny(s, ":/") || s[0] == '-' && strings.Trim(s[1:], "0123456789") == "" {
		return false
	}
	return !control.MatchString(s)
}

// isDirectory reports a path from the root without a step up, or ~, the home of the user; a minus before it says that it may
// be missing. directory is the path.
func isDirectory(s string) bool {
	s = strings.TrimPrefix(s, "-")
	return s == "~" || isPath(s)
}

func directory(s string) string {
	if s = strings.TrimPrefix(s, "-"); s != "~" {
		s = path.Clean(s)
	}
	return s
}

func isPath(s string) bool {
	return strings.HasPrefix(s, "/") && !slices.Contains(strings.Split(s, "/"), "..")
}
