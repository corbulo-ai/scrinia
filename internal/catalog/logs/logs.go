// Package logs is the catalogue of the logging libraries of Go, TypeScript/JavaScript, Python, Java and Ruby: the calls that
// write a log record have the effect Log. Rust's logging macros are in catalog/rust/logging, Go's log and log/slog and the
// Cosmos SDK's logger in catalog/ported, the console of JavaScript in catalog/js/web.
//
// Where a record ends up is configured (standard error, a file, a server), and a library's own code says so of one case only:
// zerolog reports a record it could not write to standard error, klog opens its files itself. A call that logs is so labelled
// here by what it is for, and a question about files, the network or lost errors is not filled with log calls.
//
// Each rule states the effect alone. What a call does with its arguments is its library's to say: the summary of its source
// where the run holds it (pipeline.summaryPackage keeps it beside such a rule), else open. A call that only makes or
// configures a logger (With, Named, SetLevel) or starts a record (zerolog's Info) writes nothing and has no rule.
package logs

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"zerolog", "logrus", "hclog", "logr", "klog", "glog", "winston", "log4js", "loglevel", "loguru", "structlog"}

// The packages, one for each language.
var (
	Go         = &c.Package{ID: 336, Name: "logs-go", Entries: goEntries()}
	TypeScript = &c.Package{ID: 337, Name: "logs-typescript", Entries: typeScriptEntries()}
	Python     = &c.Package{ID: 338, Name: "logs-python", Entries: pythonEntries()}
	Java       = &c.Package{ID: 339, Name: "logs-java", Entries: javaEntries()}
	Ruby       = &c.Package{ID: 340, Name: "logs-ruby", Entries: rubyEntries()}
)

// owner is a package or a type whose calls of names write a record. contract: the type is an interface, whose every
// implementation logs.
type owner struct {
	pkg, recv string
	contract  bool
	names     []string
	source    string
}

func rules(owners []owner) []c.Entry {
	var out []c.Entry
	for _, o := range owners {
		for _, n := range o.names {
			out = append(out, c.Entry{Callee: c.Callee{Pkg: o.pkg, Recv: o.recv, Name: n}, Labels: []model.LabelKind{model.LabelLog},
				Contract: o.contract, Source: o.source})
		}
	}
	return out
}

// contracts are the rules of the languages whose methods can be overridden: the type is an interface or a class, and a call
// that names its method is for logging whichever implementation or override runs (catalog.Entry.Contract).
func contracts(owners []owner) []c.Entry {
	for i := range owners {
		owners[i].contract = true
	}
	return rules(owners)
}

// each are the names of words with each of the suffixes: each("Info Warn", "", "f") is Info, Infof, Warn, Warnf.
func each(words string, suffixes ...string) []string {
	var out []string
	for _, w := range strings.Fields(words) {
		for _, s := range suffixes {
			out = append(out, w+s)
		}
	}
	return out
}

func join(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func goEntries() []c.Entry {
	const (
		zerolog  = "github.com/rs/zerolog@v1.35.1 event.go (Msg, Msgf, MsgFunc and Send write the event), log.go, log/log.go"
		zap      = "go.uber.org/zap logger.go, sugar.go, zapcore/entry.go (CheckedEntry.Write)"
		logrus   = "github.com/sirupsen/logrus entry.go, logger.go, exported.go, logrus.go (the interfaces)"
		klog     = "k8s.io/klog/v2 klog.go"
		glog     = "github.com/golang/glog glog.go"
		hclog    = "github.com/hashicorp/go-hclog logger.go: type Logger interface"
		logr     = "github.com/go-logr/logr logr.go: Logger.Info, Logger.Error, type LogSink interface"
		kit      = "github.com/go-kit/log log.go: type Logger interface { Log(keyvals ...interface{}) error }"
		ethereum = "github.com/ethereum/go-ethereum@v1.17.0 log/root.go, log/logger.go: type Logger interface"
		comet    = "github.com/cometbft/cometbft@v0.40.1 libs/log/logger.go: type Logger interface"
	)
	levels := "Trace Debug Print Info Warn Warning Error Fatal Panic Log"
	kdepth := each("Info Warning Error Fatal Exit", "", "Depth", "ln", "lnDepth", "f", "fDepth")
	gdepth := each("Info Warning Error Fatal Exit", "", "Depth", "Depthf", "ln", "f", "Context", "Contextf", "ContextDepth", "ContextDepthf")
	ginfo := each("Info", "", "Depth", "Depthf", "ln", "f", "Context", "Contextf", "ContextDepth", "ContextDepthf")
	out := []owner{
		{pkg: "github.com/rs/zerolog", recv: "Event", names: []string{"Msg", "Msgf", "MsgFunc", "Send"}, source: zerolog},
		{pkg: "github.com/rs/zerolog", recv: "Logger", names: []string{"Print", "Printf", "Println", "Write"}, source: zerolog},
		{pkg: "github.com/rs/zerolog/log", names: []string{"Print", "Printf"}, source: zerolog},

		{pkg: "go.uber.org/zap", recv: "Logger", names: each("Debug Info Warn Error DPanic Panic Fatal Log", ""), source: zap},
		{pkg: "go.uber.org/zap", recv: "SugaredLogger", names: each("Debug Info Warn Error DPanic Panic Fatal Log", "", "f", "w", "ln"), source: zap},
		{pkg: "go.uber.org/zap/zapcore", recv: "CheckedEntry", names: []string{"Write"}, source: zap},

		{pkg: "github.com/sirupsen/logrus", names: each("Trace Debug Print Info Warn Warning Error Fatal Panic", "", "f", "ln", "Fn"), source: logrus},
		{pkg: "github.com/sirupsen/logrus", recv: "Logger", names: each(levels, "", "f", "ln", "Fn"), source: logrus},
		{pkg: "github.com/sirupsen/logrus", recv: "Entry", names: each(levels, "", "f", "ln"), source: logrus},
		{pkg: "github.com/sirupsen/logrus", recv: "StdLogger", contract: true, names: each("Print Fatal Panic", "", "f", "ln"), source: logrus},
		{pkg: "github.com/sirupsen/logrus", recv: "FieldLogger", contract: true, source: logrus,
			names: each("Debug Info Print Warn Warning Error Fatal Panic", "", "f", "ln")},
		{pkg: "github.com/sirupsen/logrus", recv: "Ext1FieldLogger", contract: true, names: each("Trace", "", "f", "ln"), source: logrus},

		{pkg: "k8s.io/klog/v2", names: join(kdepth, []string{"InfoS", "InfoSDepth", "ErrorS", "ErrorSDepth"}), source: klog},
		{pkg: "k8s.io/klog/v2", recv: "Verbose", source: klog,
			names: []string{"Info", "InfoDepth", "Infoln", "InfolnDepth", "Infof", "InfofDepth", "InfoS", "InfoSDepth", "Error", "ErrorS"}},
		{pkg: "github.com/golang/glog", names: gdepth, source: glog},
		{pkg: "github.com/golang/glog", recv: "Verbose", names: ginfo, source: glog},

		{pkg: "github.com/hashicorp/go-hclog", recv: "Logger", contract: true, names: each("Log Trace Debug Info Warn Error", ""), source: hclog},
		{pkg: "github.com/go-logr/logr", recv: "Logger", names: []string{"Info", "Error"}, source: logr},
		{pkg: "github.com/go-logr/logr", recv: "LogSink", contract: true, names: []string{"Info", "Error"}, source: logr},
		{pkg: "github.com/go-kit/log", recv: "Logger", contract: true, names: []string{"Log"}, source: kit},
		{pkg: "github.com/go-kit/kit/log", recv: "Logger", contract: true, names: []string{"Log"}, source: kit},

		{pkg: "github.com/ethereum/go-ethereum/log", names: each("Trace Debug Info Warn Error Crit", ""), source: ethereum},
		{pkg: "github.com/ethereum/go-ethereum/log", recv: "Logger", contract: true, source: ethereum,
			names: each("Log Trace Debug Info Warn Error Crit Write", "")},
	}
	for _, pkg := range []string{"github.com/cometbft/cometbft/libs/log", "github.com/cometbft/cometbft/v2/libs/log", "github.com/tendermint/tendermint/libs/log"} {
		out = append(out, owner{pkg: pkg, recv: "Logger", contract: true, names: each("Debug Info Warn Error", ""), source: comet})
	}
	return rules(out)
}

func typeScriptEntries() []c.Entry {
	const (
		winston  = "winston@3.17.0 index.d.ts: class Logger, and the default logger's functions"
		pino     = "pino@9.6.0 pino.d.ts: interface BaseLogger"
		bunyan   = "@types/bunyan index.d.ts: class Logger"
		log4js   = "log4js@6.9.1 types/log4js.d.ts: interface Logger"
		loglevel = "loglevel@1.9.2 index.d.ts: interface Logger, RootLogger"
	)
	npm := strings.Fields("error warn info http verbose debug silly")
	syslog := strings.Fields("emerg alert crit warning notice help data prompt input")
	six := strings.Fields("trace debug info warn error fatal")
	return contracts([]owner{
		{pkg: "npm:winston", names: join(npm, []string{"log"}), source: winston},
		{pkg: "npm:winston", recv: "default", names: join(npm, []string{"log"}), source: winston},
		{pkg: "npm:winston", recv: "Logger", names: join(npm, syslog, []string{"log"}), source: winston},
		{pkg: "npm:pino", recv: "pino.BaseLogger", names: six, source: pino},
		{pkg: "npm:pino", recv: "default.BaseLogger", names: six, source: pino},
		{pkg: "npm:pino", recv: "BaseLogger", names: six, source: pino},
		{pkg: "npm:bunyan", recv: "Logger", names: six, source: bunyan},
		{pkg: "npm:bunyan", recv: "default", names: six, source: bunyan},
		{pkg: "npm:log4js", recv: "Logger", names: join(six, []string{"log", "mark"}), source: log4js},
		{pkg: "npm:loglevel", names: join(strings.Fields("trace debug info warn error"), []string{"log"}), source: loglevel},
		{pkg: "npm:loglevel", recv: "default", names: join(strings.Fields("trace debug info warn error"), []string{"log"}), source: loglevel},
		{pkg: "npm:loglevel", recv: "Logger", names: join(strings.Fields("trace debug info warn error"), []string{"log"}), source: loglevel},
		{pkg: "npm:loglevel", recv: "RootLogger", names: join(strings.Fields("trace debug info warn error"), []string{"log"}), source: loglevel},
	})
}

func pythonEntries() []c.Entry {
	const (
		std       = "Python 3.12 Library Reference, logging: Module-Level Functions, Logger Objects, LoggerAdapter Objects"
		loguru    = "loguru 0.7 _logger.py: class Logger, whose one instance the module exports as logger"
		structlog = "structlog 24 typing.py: class FilteringBoundLogger, what get_logger gives by default"
	)
	names := strings.Fields("debug info warning warn error exception critical fatal log")
	return contracts([]owner{
		{pkg: "py:logging", names: names, source: std},
		{pkg: "py:logging", recv: "Logger", names: join(names, []string{"handle"}), source: std},
		{pkg: "py:logging", recv: "LoggerAdapter", names: names, source: std},
		{pkg: "py:loguru.logger", names: strings.Fields("trace debug info success warning error critical exception log"), source: loguru},
		{pkg: "py:structlog.typing", recv: "FilteringBoundLogger", source: structlog,
			names: join(strings.Fields("debug info warning warn error exception critical fatal msg log"),
				strings.Fields("adebug ainfo awarning awarn aerror aexception acritical afatal amsg alog"))},
	})
}

// signatures are the names of a method's overloads as Java's callees are named: the method with its erased parameter types,
// of which "Level" and the java.lang classes are written short here.
func signatures(level, name string, params ...string) []string {
	full := strings.NewReplacer("Level", level, "String", "java.lang.String", "Object", "java.lang.Object", "Throwable", "java.lang.Throwable",
		"Supplier", "java.util.function.Supplier", "Bundle", "java.util.ResourceBundle", "Record", "java.util.logging.LogRecord")
	var out []string
	for _, p := range params {
		out = append(out, name+"("+full.Replace(p)+")")
	}
	return out
}

func javaEntries() []c.Entry {
	const (
		jul         = "Java 21 java.util.logging.Logger"
		system      = "Java 21 java.lang.System.Logger: the log methods"
		julLevel    = "java.util.logging.Level"
		systemLevel = "java.lang.System$Logger$Level"
	)
	names := join(
		signatures(julLevel, "log", "Record", "Level,String", "Level,Supplier", "Level,String,Object", "Level,String,Object[]", "Level,String,Throwable",
			"Level,Throwable,Supplier"),
		signatures(julLevel, "logp", "Level,String,String,String", "Level,String,String,Supplier", "Level,String,String,String,Object",
			"Level,String,String,String,Object[]", "Level,String,String,String,Throwable", "Level,String,String,Throwable,Supplier"),
		signatures(julLevel, "logrb", "Level,String,String,String,String", "Level,String,String,String,String,Object",
			"Level,String,String,String,String,Object[]", "Level,String,String,Bundle,String,Object[]", "Level,Bundle,String,Object[]",
			"Level,String,String,String,String,Throwable", "Level,String,String,Bundle,String,Throwable", "Level,Bundle,String,Throwable"),
		signatures(julLevel, "entering", "String,String", "String,String,Object", "String,String,Object[]"),
		signatures(julLevel, "exiting", "String,String", "String,String,Object"),
		signatures(julLevel, "throwing", "String,String,Throwable"))
	for _, level := range strings.Fields("severe warning info config fine finer finest") {
		names = append(names, signatures(julLevel, level, "String", "Supplier")...)
	}
	return contracts([]owner{
		{pkg: "java:java.util.logging", recv: "Logger", source: jul, names: names},
		{pkg: "java:java.lang", recv: "System$Logger", source: system, names: signatures(systemLevel, "log", "Level,String", "Level,Supplier",
			"Level,Object", "Level,String,Throwable", "Level,Supplier,Throwable", "Level,String,Object[]", "Level,Bundle,String,Throwable",
			"Level,Bundle,String,Object[]")},
	})
}

func rubyEntries() []c.Entry {
	const std = "Ruby 3.4 logger 1.6 lib/logger.rb: class Logger (add, log, <<, debug, info, warn, error, fatal, unknown)"
	return contracts([]owner{{pkg: "ruby", recv: "Logger", names: strings.Fields("add log << debug info warn error fatal unknown"), source: std}})
}
