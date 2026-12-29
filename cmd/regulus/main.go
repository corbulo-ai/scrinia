// Command regulus says of code what is formally verified of it: it reads one generation of a repository in a local index
// store through the graph's own documents, makes models of the code (package verification/bindings) and has them
// checked by the programs Z3 and TLC.
//
//	regulus rules | rule <number>
//	regulus -store DIR -project P -repository R [-generation N] -claim BYTES -width N [-json] [-cpuprofile F] [-memprofile F] map|model|prove …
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
	"os"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification/component"
)

// program is regulus, with what it has of the process.
var program = readcmd.Program{Name: "regulus", Say: say, Now: time.Now}

// say writes messages and events to stderr.
func say(text string) { fmt.Fprint(os.Stderr, text) }

// options are the program's flags.
type options struct {
	readcmd.Flags
	z3        z3            // prove: the engine and what one question to it may take
	tlc       circles       // prove, of a row about locks or of models: the engine and what one question to it may take
	placeTime time.Duration // prove, of models: what one place may take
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
	return program.Observed(ctx, o.Flags, func() int {
		return program.Hold(ctx, o.Flags, true, func(pin *held.Pin, scratch string) (int, func() int) {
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

// parseOptions reads the flags; the arguments after them are the command.
func parseOptions(args []string) (options, string, error) {
	var o options
	fs := flag.NewFlagSet(program.Name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	o.Register(fs)
	fs.StringVar(&o.z3.path, "z3", "", "prove: the absolute path of the program Z3 (5.5.0 is what its tests run with)")
	fs.DurationVar(&o.z3.time, "z3-time", 0, "prove: the most time one question to Z3 may take (the runs on whole repositories were made with 10s); its location is Not finished, and says so, where that is not enough; a location of a numbered row is then a Gap")
	fs.Int64Var(&o.z3.memory, "z3-memory", 0, "prove: the most bytes of memory one question to Z3 may take, of -claim (the runs on whole repositories were made with 1073741824)")
	fs.DurationVar(&o.placeTime, "place-time", 0, "prove, of a kind of the map or a document: the most time one place may take, with what is read of the code for it; the location is Not finished, and says so, where that is not enough")
	fs.StringVar(&o.tlc.java, "tlc-java", "", "prove, of a row about locks or of models: the absolute path of the program java, which runs TLC (21 is what its tests run with)")
	fs.StringVar(&o.tlc.jar, "tlc-jar", "", "prove, of a row about locks or of models: the absolute path of TLC, tla2tools.jar (2.19 is what its tests run with)")
	fs.DurationVar(&o.tlc.time, "tlc-time", 0, "prove, of a row about locks or of models: the most time TLC may take for one circle of locks; where that is not enough its locks are Not finished, and of a numbered row a Gap, and say so")
	fs.Int64Var(&o.tlc.memory, "tlc-memory", 0, "prove, of a row about locks or of models: the most bytes of memory one process of TLC may take, of -claim")
	fs.IntVar(&o.tlc.states, "tlc-states", 0, "prove, of a row about locks or of models: the most states of one case that TLC looks at; a circle of more steps than that is not asked of it")
	if err := fs.Parse(args); err != nil {
		return o, "", query.Refuse(query.InvalidArguments, err)
	}
	command := strings.Join(fs.Args(), " ")
	if err := errors.Join(known(command), o.z3.check(command), o.tlc.check(command), placeTimeFits(command, o.placeTime), rulesFit(command)); err != nil {
		return o, "", query.Refuse(query.InvalidArguments, err)
	}
	if printed(command) {
		return o, command, nil
	}
	err := o.Check()
	return o, command, err
}
