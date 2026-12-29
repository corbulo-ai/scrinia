package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/component"
	"github.com/corbulo-ai/scrinia/verification/tlc"
)

// circles is the program TLC and what one question to it, a circle of locks, may take. The caller gives all of it.
type circles struct {
	java, jar string
	time      time.Duration
	memory    int64
	states    int
}

// check refuses what prove cannot work with, before a generation is held for it.
func (c circles) check(command string) error {
	row, is := proves(command)
	switch {
	case is && ofModels(row) && c == circles{}: // whether waits end is then not asked
		return nil
	case (!is || !component.Proves(row) && !ofModels(row)) && c != circles{}:
		return errors.New("-tlc-java, -tlc-jar, -tlc-time, -tlc-memory and -tlc-states go with prove and a row about locks, or models")
	case !is || !component.Proves(row) && !ofModels(row):
		return nil
	case !filepath.IsAbs(c.java) || !filepath.IsAbs(c.jar):
		return fmt.Errorf("prove %s needs -tlc-java and -tlc-jar, the absolute paths of java and of TLC: %q, %q", row, c.java, c.jar)
	case c.time < time.Millisecond || c.memory <= 0 || c.states <= 0:
		return fmt.Errorf("prove %s needs -tlc-time, -tlc-memory and -tlc-states, what one question may take: %v, %d bytes, %d states", row, c.time, c.memory, c.states)
	}
	if _, err := exec.LookPath(c.java); err != nil {
		return fmt.Errorf("-tlc-java: %w", err)
	}
	if of, err := os.Stat(c.jar); err != nil {
		return fmt.Errorf("-tlc-jar: %w", err)
	} else if !of.Mode().IsRegular() {
		return fmt.Errorf("-tlc-jar: %s is no file", c.jar)
	}
	return nil
}

func (c circles) engine(scratch string) tlc.Engine {
	return tlc.Engine{Machine: c.java, Jar: c.jar, Dir: scratch, Time: c.time, Memory: c.memory}
}

// readLocks asks the graph all that the row needs. What is left, prove, asks nothing of the graph: the generation is given back
// before it runs, and its memory is TLC's.
func readLocks(ctx context.Context, o options, pin *held.Pin, row, scratch string) (code int, prove func() int) {
	fault := func(err error) int {
		program.Tell("prove:", err)
		return readcmd.ExitFault
	}
	lim, err := capacity.Effective(o.Claim, o.Width)
	if err != nil {
		program.Tell("-claim and -width:", err)
		return readcmd.ExitRefused, nil
	}
	// The room beside the generation, which has gone when TLC starts: so it is there whatever the process keeps of it.
	narrow, engines, err := engineRoom(lim, pin.ClaimLeft(), o.tlc.memory)
	if err != nil {
		program.Tell("-tlc-memory:", err)
		return readcmd.ExitRefused, nil
	}
	start := time.Now()
	of := asker(proveCommand, pin, readcmd.NewRoom(pin.ClaimLeft), time.Now)
	m, err := verification.ReadRow(ctx, lim, row, of)
	if err != nil {
		return fault(err), nil
	}
	fmt.Fprint(os.Stderr, refusedOfRow(m))
	order, err := component.Read(ctx, lim, func() (component.Ask, error) {
		ask, err := of("")
		return component.Ask(ask), err
	})
	if err != nil {
		return fault(err), nil
	}
	fmt.Fprintf(os.Stderr, "event prove read %d locks, %d circles, from the graph in %d ms\n", len(order.Locks), len(order.Components), time.Since(start).Milliseconds())
	return readcmd.ExitAnswered, func() int {
		debug.SetMemoryLimit(o.Claim - engines)
		fmt.Fprintln(os.Stderr, "event prove runs", narrow.Value(capacity.UnitWidth), "circles at once:", narrow.Get(capacity.UnitWidth).Derivation)
		told := &circlesTold{now: time.Now}
		proof, err := component.Prover{Engine: o.tlc.engine(scratch),
			Cost: o.tlc.memory, States: o.tlc.states, Watch: told.watch}.Prove(ctx, narrow, m, order)
		if err != nil {
			return fault(err)
		}
		if o.JSON {
			err = json.NewEncoder(os.Stdout).Encode(proof)
		} else {
			_, err = fmt.Print(proof.Text())
		}
		if err != nil {
			return fault(fmt.Errorf("writing it: %w", err))
		}
		return readcmd.ExitAnswered
	}
}

// circlesTold writes an event of each question to TLC when it is answered.
type circlesTold struct {
	now func() time.Time
	mu  sync.Mutex
}

func (c *circlesTold) watch(locks string) func(functions, steps, states int) {
	start := c.now()
	return func(functions, steps, states int) {
		took := c.now().Sub(start)
		c.mu.Lock()
		defer c.mu.Unlock()
		looked := fmt.Sprintf("%d states", states)
		if states == 0 {
			looked = "stopped by its time"
		}
		fmt.Fprintf(os.Stderr, "event prove asked TLC of %s: %d functions, %d steps, %s, in %d ms\n", locks, functions, steps, looked, took.Milliseconds())
	}
}
