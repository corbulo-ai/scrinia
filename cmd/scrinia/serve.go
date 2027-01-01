package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/fanout"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// reader answers questions of the graphs of one store, each held in memory while something has it pinned.
type reader struct {
	holder  *held.Holder
	store   *held.Store
	scratch string
}

func newReader(h local.Home, given local.ByteSize, cpus int, layers []held.Layer) (_ *reader, err error) {
	claim, err := local.Memory(given)
	if err != nil {
		return nil, err
	}
	limit, err := capacity.RuntimeMemoryLimit(claim)
	if err != nil {
		return nil, usage("-memory: %w", err)
	}
	debug.SetMemoryLimit(limit)
	r := &reader{}
	if r.scratch, err = os.MkdirTemp(h.Dir("scratch"), "ask-"); err != nil {
		return nil, fmt.Errorf("making a scratch directory: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, r.close())
		}
	}()
	if r.holder, err = held.NewHolder(held.HolderConfig{Claim: claim, Width: cpus, Scratch: r.scratch, Sink: silent{}, Layers: layers,
		ClaimsSince: registry.ClaimsSince(), Now: time.Now, Heartbeat: time.Minute}); err != nil {
		return nil, fmt.Errorf("preparing to read the graph: %w", err)
	}
	if r.store, err = held.OpenStore(h.Dir("store")); err != nil {
		return nil, fmt.Errorf("opening the store: %w", err)
	}
	return r, nil
}

func (r *reader) close() error { return os.RemoveAll(r.scratch) }

// asked is a question sent to a running `scrinia serve`, and told its answer.
type asked struct {
	Index      string
	Drop       bool // let go of the graph of Index, which is about to be deleted; nothing is asked
	Generation int
	JSON       bool
	Limit      time.Duration
	Session    string
	Verbose    bool
	Hints      bool
	Code       bool
	Budget     int
	Documents  []string
}

type told struct {
	Out, Err string
	Status   int
	Fault    string
}

// socket is where `scrinia serve` listens: a file only its user can open.
func socket(h local.Home) string { return h.Dir("serve.sock") }

func runServe(ctx context.Context, std streams, args []string) (err error) {
	fs := flags("serve", std)
	var given local.ByteSize
	fs.Var(&given, "memory", "memory to use, such as 8G (default: half of what is free)")
	cpus := fs.Int("cpus", runtime.NumCPU(), "processors to use")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *cpus < 1 {
		return usage("-cpus %d: want 1 or more", *cpus)
	}
	h, err := local.OpenHome()
	if err != nil {
		return err
	}
	var first []local.Index
	for _, name := range fs.Args() {
		x, err := h.Find(name)
		if err != nil {
			return err
		}
		first = append(first, x)
	}
	if c, err := net.Dial("unix", socket(h)); err == nil {
		return errors.Join(usage("scrinia serve is running already"), c.Close())
	}
	if err := os.Remove(socket(h)); err != nil && !errors.Is(err, os.ErrNotExist) { // left by one that was killed
		return fmt.Errorf("removing an old socket: %w", err)
	}
	r, err := newReader(h, given, *cpus, nil)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.close()) }()
	s := &server{h: h, r: r, kept: map[string]*held.Pin{}}
	defer func() { err = errors.Join(err, s.release()) }()
	for _, x := range first {
		start := time.Now()
		if err := s.keep(ctx, x); err != nil {
			return reading(x, err)
		}
		fmt.Fprintf(std.err, "%s is loaded (%s)\n", x.Name, time.Since(start).Round(time.Millisecond))
	}
	l, err := net.Listen("unix", socket(h))
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}
	if err := os.Chmod(socket(h), 0o600); err != nil {
		return errors.Join(fmt.Errorf("listening: %w", err), l.Close())
	}
	fmt.Fprintln(std.err, "Serving. scrinia ask, code and overview answer from here until this is stopped.")
	return s.serve(ctx, l, *cpus)
}

// server keeps the newest graph of each index it was asked about in memory.
type server struct {
	h  local.Home
	r  *reader
	mu sync.Mutex
	// kept is the pin that keeps an index's graph loaded, by its id
	kept map[string]*held.Pin
}

// keep has the newest graph of x stay in memory, in place of the one before it. Questions under way on that one keep their own pin.
func (s *server) keep(ctx context.Context, x local.Index) error {
	pin, err := s.r.holder.Pin(ctx, s.r.store, x.ID, local.Repository, 0)
	if err != nil {
		return err
	}
	s.mu.Lock()
	old := s.kept[x.ID]
	if old != nil && old.Generation().Generation == pin.Generation().Generation {
		old = pin
	} else {
		s.kept[x.ID] = pin
	}
	s.mu.Unlock()
	if old != nil {
		return old.Release()
	}
	return nil
}

// drop lets go of the graph kept of x.
func (s *server) drop(x local.Index) error {
	s.mu.Lock()
	pin := s.kept[x.ID]
	delete(s.kept, x.ID)
	s.mu.Unlock()
	if pin == nil {
		return nil
	}
	return pin.Release()
}

func (s *server) release() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for _, p := range s.kept {
		errs = append(errs, p.Release())
	}
	clear(s.kept)
	return errors.Join(errs...)
}

// serve answers the questions that arrive at l until ctx ends, as many at once as there are processors.
func (s *server) serve(ctx context.Context, l net.Listener, cpus int) error {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() }) // Accept returns: the reason is ctx
	defer stop()
	g, err := fanout.NewGroup(ctx, fanout.Config{Width: fanout.Width{Lane: "questions served", N: cpus, Derivation: "one for each processor given"},
		Irreducible: func(error) bool { return true }}) // a question that fails is its asker's: the others go on
	if err != nil {
		return errors.Join(err, l.Close())
	}
	for n := 0; ; n++ {
		c, err := l.Accept()
		if err != nil {
			werr := g.Wait()
			if ctx.Err() != nil {
				return nil // stopped, as it is meant to end
			}
			return errors.Join(fmt.Errorf("listening: %w", err), werr)
		}
		if err := g.Go(fanout.Unit{Index: n, Name: "question"}, func(ctx context.Context) error { return s.one(ctx, c) }); err != nil {
			return errors.Join(err, c.Close())
		}
	}
}

// one answers the question c brings. An asker that goes away ends it.
func (s *server) one(ctx context.Context, c net.Conn) (err error) {
	defer func() { err = errors.Join(err, c.Close()) }()
	var a asked
	if err := json.NewDecoder(c).Decode(&a); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	gone := fanout.Start(ctx, "asker", func(context.Context) error {
		_, err := io.Copy(io.Discard, c) // an asker sends nothing more: this returns when it closes, or when reading c is ended here
		cancel()
		return err
	})
	var t told
	var out, errs bytes.Buffer
	x, err := s.h.ByID(a.Index)
	if err == nil && a.Drop {
		err = s.drop(x)
	} else if err == nil {
		if err = s.keep(ctx, x); err != nil {
			err = reading(x, err)
		} else {
			err = s.r.answer(ctx, streams{&out, &errs}, x, question{generation: a.Generation, json: a.JSON, limit: a.Limit, session: a.Session,
				verbose: a.Verbose, hints: a.Hints, code: a.Code, budget: a.Budget}, a.Documents)
		}
	}
	f, known := failed(err)
	switch {
	case known:
		t.Status = f.code
		if f.err != nil {
			t.Fault = f.err.Error()
		}
	case err != nil:
		t.Status, t.Fault = exitFault, err.Error()
	}
	t.Out, t.Err = out.String(), errs.String()
	werr := json.NewEncoder(c).Encode(t)
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseRead() // ends the watch on the asker
	}
	_ = gone.Wait()
	return werr
}

// askServer has a running `scrinia serve` answer q; ok false when none runs.
func askServer(ctx context.Context, std streams, h local.Home, x local.Index, q question, docs []string) (ok bool, err error) {
	a := asked{Index: x.ID, Generation: q.generation, JSON: q.json, Limit: q.limit, Verbose: q.verbose, Hints: q.hints, Code: q.code, Budget: q.budget, Documents: docs}
	if q.session != "" {
		if a.Session, err = filepath.Abs(q.session); err != nil {
			return true, fmt.Errorf("the session directory: %w", err)
		}
	}
	return send(ctx, std, h, a)
}

// send gives a running `scrinia serve` a and passes on what it is told; ok false when none runs.
func send(ctx context.Context, std streams, h local.Home, a asked) (ok bool, err error) {
	c, err := net.Dial("unix", socket(h))
	if err != nil {
		return false, nil // none runs, or one was killed: the question is answered here
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	defer func() { _ = c.Close() }()
	if err := json.NewEncoder(c).Encode(a); err != nil {
		return true, fmt.Errorf("asking scrinia serve: %w", err)
	}
	var t told
	if err := json.NewDecoder(c).Decode(&t); err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("it ended before it answered")
		}
		return true, fmt.Errorf("asking scrinia serve: %w", err)
	}
	if _, err := io.WriteString(std.out, t.Out); err != nil {
		return true, err
	}
	if _, err := io.WriteString(std.err, t.Err); err != nil {
		return true, err
	}
	switch {
	case t.Status == exitOK:
		return true, nil
	case t.Fault == "":
		return true, failure{t.Status, nil}
	}
	return true, failure{t.Status, errors.New(t.Fault)}
}
