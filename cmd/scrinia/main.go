// Command scrinia indexes source code into a graph on this machine and answers GraphQL questions about it.
//
//	scrinia index [path]           index a checkout
//	scrinia ask '{ … }'            answer a GraphQL document
//	scrinia recipes [words…]       tested documents, found by the words of a question
//	scrinia code store.go:22       the code around a line or a function, with its facts
//	scrinia serve [name…]          keep graphs in memory for the commands that ask
//	scrinia overview               what is in the repository, at a glance
//	scrinia schema [type…]         the schema, only the types named, or what -search finds in it
//	scrinia list                   what is indexed
//	scrinia remove <path|name>     delete an index
//	scrinia doctor                 which languages can be read here, and what the others need
//	scrinia version
//
// docs/manual.md is the manual.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// The exit statuses. An index run that ends with units failed still publishes what it read.
const (
	exitOK        = 0
	exitFault     = 1 // something went wrong that the command line is not the cause of
	exitUsage     = 2 // the command line, the configuration or the document is wrong
	exitPartial   = 3 // index: some files or functions could not be read; the graph says which
	exitCancelled = 5
)

// failure is an error with the exit status it ends the command with.
type failure struct {
	code int
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

func usage(format string, args ...any) error {
	return failure{exitUsage, fmt.Errorf(format, args...)}
}

// failed is err as a failure, and whether it is one: a refusal of package local is one of the command line.
func failed(err error) (f failure, is bool) {
	if errors.As(err, &f) {
		return f, true
	}
	var r local.Refused
	if errors.As(err, &r) {
		return failure{exitUsage, err}, true
	}
	return failure{}, false
}

// command is one subcommand.
type command struct {
	name, args, about string
	run               func(ctx context.Context, std streams, args []string) error
}

type streams struct{ out, err io.Writer }

func commands() []command {
	return []command{
		{"index", "[flags] [path…]", "index a checkout (the current directory without a path)", runIndex},
		{"ask", "[flags] <document>…", "answer GraphQL documents about an indexed checkout", runAsk},
		{"recipes", "[words…|name]", "list the questions there is a tested document for, or print the one nearest to the words", runRecipes},
		{"code", "[flags] <file:line|function>…", "show a line or a function as code, with what the graph knows of it", runCode},
		{"serve", "[flags] [name…]", "keep graphs in memory, so that ask, code and overview answer at once", runServe},
		{"overview", "[flags]", "what is in the repository, at a glance", runOverview},
		{"schema", "[-search words] [type…]", "print the GraphQL schema, only the types named, or what a search finds in it", runSchema},
		{"list", "", "list what is indexed", runList},
		{"remove", "<path|name>", "delete the index of a checkout", runRemove},
		{"doctor", "", "say which languages can be read here, and what the others need", runDoctor},
		{"version", "", "print the version", runVersion},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, streams{os.Stdout, os.Stderr}, os.Args[1:])
	stop()
	os.Exit(code)
}

// run runs the command args name and is its exit status.
func run(ctx context.Context, std streams, args []string) int {
	if len(args) == 0 {
		help(std.err)
		return exitUsage
	}
	switch args[0] {
	case "help", "-h", "-help", "--help":
		help(std.out)
		return exitOK
	case "-version", "--version":
		args[0] = "version"
	}
	for _, c := range commands() {
		if c.name != args[0] {
			continue
		}
		err := c.run(ctx, std, args[1:])
		f, known := failed(err)
		switch {
		case err == nil, errors.Is(err, flag.ErrHelp):
			return exitOK
		case ctx.Err() != nil:
			fmt.Fprintln(std.err, "scrinia: stopped")
			return exitCancelled
		case known:
			if f.err != nil {
				fmt.Fprintln(std.err, "scrinia:", f.err)
			}
			return f.code
		default:
			fmt.Fprintln(std.err, "scrinia:", err)
			return exitFault
		}
	}
	fmt.Fprintf(std.err, "scrinia: there is no command %q\n\n", args[0])
	help(std.err)
	return exitUsage
}

func help(w io.Writer) {
	fmt.Fprint(w, "Scrinia indexes source code into a graph on this machine and answers questions about it.\n\nCommands:\n")
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-9s %-30s %s\n", c.name, c.args, c.about)
	}
	fmt.Fprint(w, "\nscrinia <command> -h lists a command's flags.\n\nStart with:\n  cd your/repository\n  scrinia index\n  scrinia overview\n")
}

// flags is the flag set of command name; its -h text begins with the command's own line.
func flags(name string, std streams) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(std.err)
	fs.Usage = func() {
		for _, c := range commands() {
			if c.name == name {
				fmt.Fprintf(std.err, "scrinia %s %s\n  %s\n", c.name, c.args, c.about)
			}
		}
		fs.PrintDefaults()
	}
	return fs
}

// parse reads args; a wrong flag is a usage failure (the flag package has printed what is wrong).
func parse(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return err
	}
	return failure{exitUsage, nil}
}

// version is set when a release is built (-ldflags "-X main.version=v0.1.0").
var version = ""

func runVersion(_ context.Context, std streams, _ []string) error {
	v := version
	if v == "" {
		info, _ := debug.ReadBuildInfo()
		v = builtVersion(info)
	}
	fmt.Fprintln(std.out, "scrinia", v)
	return nil
}

// builtVersion is the module version `go install module@version` records in the program. A build it records none for is
// named by its commit.
func builtVersion(info *debug.BuildInfo) string {
	if info == nil {
		return "development build"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	v := "development build"
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			v += " " + s.Value
		}
	}
	return v
}
