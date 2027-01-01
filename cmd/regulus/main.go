// Command regulus says of code what is formally verified of it: it reads one generation of a repository in a local index
// store through the graph's own documents, makes models of the code (package verification/bindings) and has them
// checked by the programs Z3 and TLC.
//
//	regulus rules | rule <number>
//	regulus [-in PATH|NAME] [-memory SIZE] [-cpus N] [-generation N] [-json] [-cpuprofile F] [-memprofile F] map|model|prove …
//
// Without -in it reads the graph that scrinia index made of the checkout it is run in. -store, -project and -repository name a
// graph in another store, and -claim and -width say in bytes and processors what -memory and -cpus say.
//
// rules lists the rules that the program has and rule prints one, and neither needs a store. map lists what can be
// verified, model makes the models of the code behind rows of the graph and runs none, and prove runs them: of a kind of the map,
// of a document, of one rule (prove rule <number>), of all (prove rules), or of a row about one function or about locks.
//
// The exit status is 0 answered, 1 fault, 2 refused, 3 stale or needs re-index. When its answers go to a pipe and the process
// that started it is gone, the run is cancelled. Events go to stderr.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification/component"
)

// program is regulus, with what it has of the process.
var program = readcmd.Program{Name: "regulus", Say: say, Now: time.Now}

// say writes messages and events to stderr.
func say(text string) { fmt.Fprint(os.Stderr, text) }

// events is where the program says how it gets on, in lines that begin with "event": nowhere without -verbose. What a rule could not be
// asked is no event of that kind and is always said.
var events io.Writer = os.Stderr

// options are the program's flags.
type options struct {
	readcmd.Flags
	in        string         // the indexed checkout, by a path in it or by its name; "" is the current directory
	memory    local.ByteSize // what the run may take; 0: half of what is free
	verbose   bool           // say how the run gets on: loading, queries, times
	z3        z3             // prove: the engine and what one question to it may take
	tlc       circles        // prove, of a row about locks or of models: the engine and what one question to it may take
	placeTime time.Duration  // prove, of models: what one place may take
	kindTime  time.Duration  // map: what one list of a kind may take; 0: mapKindTime
	order     string         // map: what puts the places of a kind in order; "" is the usual one
	names     ownNames       // of one rule: the repository's names in the place of an example's
	ready     bool           // rules: only those that run as they are
	typed     bool           // the command has a document or names of its own, and no more than a row, rule or kind of the program's
}

func main() { os.Exit(program.Run(os.Args[1:], os.Stdout, os.Getppid, answer)) }

func answer(ctx context.Context, args []string) int {
	o, command, err := parseOptions(args)
	if err != nil {
		program.Tell(err)
		return readcmd.ExitCode(err)
	}
	if printed(command) {
		return printRules(o, command, os.Stdout)
	}
	p := program
	if !o.verbose {
		events = io.Discard
		p.Say = func(text string) {
			if !strings.HasPrefix(text, "event ") {
				say(text)
			}
		}
	}
	return p.Observed(ctx, o.Flags, func() int {
		return p.Hold(ctx, o.Flags, true, func(pin *held.Pin, scratch string) (int, func() int) {
			return verify(ctx, o, pin, command, scratch)
		})
	})
}

// verify runs the command on the held generation. What it gives as after is left to do when the generation is no longer
// needed.
func verify(ctx context.Context, o options, pin *held.Pin, command, scratch string) (code int, after func() int) {
	if kind, candidate, is := listed(command); is {
		return runMap(ctx, o, pin, kind, candidate), nil
	}
	if of, is := models(command); is {
		return runModel(ctx, o, pin, of), nil
	}
	row, _ := proves(command)
	switch {
	case ofRules(row):
		return runRules(ctx, o, pin, readcmd.NewAnswers(pin.ClaimLeft), row, scratch, os.Stdout), nil
	case component.Proves(row):
		return readLocks(ctx, o, pin, row, scratch)
	}
	return runProve(ctx, o, pin, row, scratch, os.Stdout), nil
}

// known refuses what is no command, before a generation is held for it.
func known(command string) error {
	_, _, lists := listed(command)
	_, makes := models(command)
	_, runs := proves(command)
	if lists || makes || runs || printed(command) {
		return nil
	}
	return fmt.Errorf("no command %q: want rules, rule <number>, map, model <kind or document>, prove <kind or document>, prove rule <number> or prove rules", command)
}

// help is what -h prints above the flags.
const help = `Regulus lists what there is to verify in a codebase, and makes and runs models of it.
It reads the graph that "scrinia index" makes, so run that first.

  cd your/repository
  scrinia index
  regulus map

Commands, after the flags:
  map                      what there is to verify: the places, the rules for each, and what to read first
  map <target> [name]      one kind of place, or one of them
  model <target> [name]    models of the code, without running them
  model <document>         the same for the rows of a GraphQL document
  model rule <number>      the same for the locations of one rule
  rules                    all rules; with -ready those that run as they are
  rule <number>            the file of one rule, with -name OLD=NEW with your names in it
  prove rule <number>      run one rule (needs Z3: see -z3)
  prove rules              run all that need no names of your repository
  prove <target> [name]    run the built-in rules
  prove <document>         run a rule of your own

Flags:
`

// parseOptions reads the flags; the arguments after them are the command.
func parseOptions(args []string) (options, string, error) {
	var o options
	fs := flag.NewFlagSet(program.Name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), help)
		fs.PrintDefaults()
	}
	o.Register(fs)
	fs.StringVar(&o.in, "in", "", "the indexed checkout: a path in it, or its name (default: the current directory)")
	fs.Var(&o.memory, "memory", "memory the run may take, such as 8G (default: half of what is free)")
	fs.BoolVar(&o.verbose, "verbose", false, "say how the run gets on: how the graph was loaded, each query, and how long each location took")
	fs.IntVar(&o.Width, "cpus", 0, "processors to use (default: all)")
	fs.StringVar(&o.z3.path, "z3", "", "prove: the absolute path of the program Z3 (5.5.0 is what its tests run with)")
	fs.DurationVar(&o.z3.time, "z3-time", 0, "prove: the most time one question to Z3 may take (the runs on whole repositories were made with 10s); its location is Not finished, and says so, where that is not enough; a location of a numbered row is then a Gap")
	fs.Int64Var(&o.z3.memory, "z3-memory", 0, "prove: the most bytes of memory one question to Z3 may take, of -claim (the runs on whole repositories were made with 1073741824)")
	fs.DurationVar(&o.placeTime, "place-time", 0, "prove, of a kind of the map or a document: the most time one place may take, with what is read of the code for it; the location is Not finished, and says so, where that is not enough. model: the most time the model of one row may take; a row that needs more is named, and the others go on (default: no limit)")
	fs.DurationVar(&o.kindTime, "kind-time", 0, "map: the most time each question for a kind of place may take; a kind that needs more is named as not finished, and the others go on (default 2m)")
	fs.StringVar(&o.order, "order", "", "map: what puts the places of a kind in order; for comparing orders: "+orderNames)
	fs.StringVar(&o.tlc.java, "tlc-java", "", "prove, of a row about locks or of models: the absolute path of the program java, which runs TLC (21 is what its tests run with)")
	fs.StringVar(&o.tlc.jar, "tlc-jar", "", "prove, of a row about locks or of models: the absolute path of TLC, tla2tools.jar (2.19 is what its tests run with)")
	fs.DurationVar(&o.tlc.time, "tlc-time", 0, "prove, of a row about locks or of models: the most processor time TLC may take for one circle of locks, and five times as much by the clock; where that is not enough its locks are Not finished, and of a numbered row a Gap, and say so")
	fs.Int64Var(&o.tlc.memory, "tlc-memory", 0, "prove, of a row about locks or of models: the most bytes of memory one process of TLC may take, of -claim")
	fs.IntVar(&o.tlc.states, "tlc-states", 0, "prove, of a row about locks or of models: the most states of one case that TLC looks at; a circle of more steps than that is not asked of it")
	fs.Var(&o.names, "name", "of one rule whose names are of an example: OLD=NEW or OLD=NEW,NEW puts your names in the place of OLD; may be given more than once")
	fs.BoolVar(&o.ready, "ready", false, "rules: list only those that run as they are, without names of the repository or the table of call roles")
	if err := fs.Parse(args); err != nil {
		return o, "", query.Refuse(query.InvalidArguments, err)
	}
	command := strings.Join(fs.Args(), " ")
	o.typed = strings.ContainsRune(command, '{') || len(o.names) > 0
	if err := errors.Join(known(command), o.z3.check(command), o.tlc.check(command), placeTimeFits(command, o.placeTime), kindTimeFits(command, o.kindTime), orderFits(command, o.order), rulesFit(command), namesFit(command, o.names), o.readyFits(command)); err != nil {
		return o, "", query.Refuse(query.InvalidArguments, err)
	}
	if printed(command) {
		return o, command, nil
	}
	if err := o.complete(); err != nil {
		return o, "", err
	}
	return o, command, o.Check()
}

// complete fills in what the flags leave out: the graph of the checkout, the memory and the processors, as scrinia ask takes them.
func (o *options) complete() error {
	refused := func(err error) error {
		var r local.Refused
		if errors.As(err, &r) {
			return query.Refuse(query.InvalidArguments, err)
		}
		return err
	}
	switch named := o.Store != "" || o.Project != "" || o.Repository != ""; {
	case named && o.in != "":
		return query.Refuse(query.InvalidArguments, errors.New("-in finds the graph by its checkout, and -store, -project and -repository name one: give one or the other"))
	case !named:
		h, err := local.OpenHome()
		if err != nil {
			return refused(err)
		}
		x, err := h.Find(o.in)
		if err != nil {
			return refused(err)
		}
		o.Store, o.Project, o.Repository = h.Dir("store"), x.ID, local.Repository
	}
	if o.Claim != 0 && o.memory != 0 {
		return query.Refuse(query.InvalidArguments, errors.New("-memory and -claim say the same: give one"))
	}
	if o.Claim == 0 {
		claim, err := local.Memory(o.memory)
		if err != nil {
			return refused(err)
		}
		o.Claim = claim
	}
	if o.Width < 0 {
		return query.Refuse(query.InvalidArguments, fmt.Errorf("-cpus %d: want 1 or more", o.Width))
	}
	if o.Width == 0 {
		o.Width = runtime.NumCPU()
	}
	return nil
}

// readyFits refuses -ready with anything but the list of the rules.
func (o options) readyFits(command string) error {
	if o.ready && command != allRules {
		return errors.New("-ready goes with rules")
	}
	return nil
}
