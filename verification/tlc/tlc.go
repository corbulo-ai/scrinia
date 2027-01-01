// Package tlc puts the questions of package component to TLC, the model checker of TLA+. What is checked is the module
// locks.tla, the same for every program; the package prints the table that it reads.
package tlc

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/verification/component"
)

//go:embed locks.tla
var module string

// config says which names of the module TLC checks.
const config = "SPECIFICATION Spec\nVIEW All\nCONSTRAINT Within\nINVARIANT NoCircle\n"

// options are the same for every question. One worker: the module counts and tells in what a worker keeps for itself. The seed and
// the function that tells states apart are fixed, so that the same question has the same answer.
const options = "-tool -deadlock -continue -workers 1 -seed 0 -fp 0"

// Engine is TLC, a program of the Java virtual machine, started once for each question.
type Engine struct {
	Machine string        // the program that runs it
	Jar     string        // the file it is in
	Dir     string        // where each question has a directory of its own while it is asked
	Time    time.Duration // the most processor time one question may take; by the clock it may take a multiple of it (clocks)
	Memory  int64         // the most memory the process may take, in bytes
}

const mega = 1 << 20

// beside is the memory of the process beside its heap: the 64 MiB of TLC's table of states, and as much again for each of the
// machine's code, its classes and its threads.
const beside = 4 * 64 * mega

// Ask puts the question, all its cases in one process. A circle is told with the way to it. That there is no other is said only
// when TLC says that it has looked at everything: a bound that is reached stands in the answer, and anything else that TLC says
// is an error.
func (e Engine) Ask(ctx context.Context, q *component.Question) (answers *component.Answers, err error) {
	if e.Machine == "" || e.Jar == "" || e.Time <= 0 || e.Memory <= 2*beside {
		return nil, fmt.Errorf("the engine has no program, time or memory: %q, %q, %v, %d bytes", e.Machine, e.Jar, e.Time, e.Memory)
	}
	if err := q.Check(); err != nil {
		return nil, fmt.Errorf("the question: %w", err)
	}
	dir, err := os.MkdirTemp(e.Dir, "locks-")
	if err != nil {
		return nil, fmt.Errorf("a directory for the question: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	for name, text := range map[string]string{"locks.tla": module, "program.tla": program(q), "locks.cfg": config} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return nil, fmt.Errorf("writing the question: %w", err)
		}
	}
	var said, complaint bytes.Buffer
	runs := 0
	tooLate, ended := e.run(ctx, func(run context.Context) *exec.Cmd {
		runs++ // each keeps its states in a directory of its own
		cmd := exec.CommandContext(run, e.Machine, "-Xmx"+strconv.FormatInt((e.Memory-beside)/mega, 10)+"m", "-XX:+UseSerialGC", "-Djava.io.tmpdir="+dir,
			"-cp", e.Jar, "tlc2.TLC", "-metadir", filepath.Join(dir, "states"+strconv.Itoa(runs)), "-config", "locks.cfg")
		cmd.Args = append(append(cmd.Args, strings.Fields(options)...), "locks.tla")
		cmd.Dir = dir
		said.Reset()
		complaint.Reset()
		cmd.Stdout, cmd.Stderr = &said, &complaint
		return cmd
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	late := tooLate != ""
	answers, err = readAnswers(said.String(), q, late, tooLate)
	if err != nil {
		return nil, fmt.Errorf("TLC: %w", errors.Join(err, ended, errorOf(complaint.String())))
	}
	if ended != nil && !late {
		return nil, fmt.Errorf("TLC: %w", errors.Join(ended, errorOf(complaint.String())))
	}
	return answers, nil
}

func errorOf(text string) error {
	if text == "" {
		return nil
	}
	return errors.New(text)
}
