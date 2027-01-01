// Package readcmd is what the command line programs share that read one generation of a repository in a local store
// (cmd/regulus): their flags, the held generation, the answers a session keeps, its events and profiles, and its exit statuses.
package readcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/keycalls"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/registry"
)

// Program is one of the programs, by the name that begins each of its messages, with what it has of its process: only its own package main
// reads the clock and the environment, and says where messages go.
type Program struct {
	Name string
	Say  func(text string) // writes messages and events
	Now  func() time.Time  // the clock of the events
}

// Tell writes a message.
func (p Program) Tell(of ...any) {
	p.Say(fmt.Sprintln(append([]any{p.Name + ":"}, of...)...))
}

// Run runs the program with its arguments and gives the status of the process. An interrupt cancels what runs, and so does the end of
// whoever asked, where the answers go to out (WhileAsked).
func (p Program) Run(args []string, out *os.File, parent func() int, run func(ctx context.Context, args []string) int) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, done := p.WhileAsked(ctx, out, parent, parentWatch)
	code := run(ctx, args)
	if errors.Is(context.Cause(ctx), ErrNobodyReads) {
		p.Tell("ended:", ErrNobodyReads)
	}
	done(nil)
	stop()
	return code
}

// Observed runs do with the profiles that the flags ask for. An index defect that a question or a sub-query of it meets
// is told, never silent.
func (p Program) Observed(ctx context.Context, f Flags, do func() int) int {
	memgraph.ObserveDefects(func(q string, _ *memgraph.Graph, b memgraph.ResBreak) {
		p.Tell(fmt.Sprintf("index defect in %s: %s %s at node %d: %s", q, b.Kind, b.Reason, b.At, b.Detail))
	})
	// a node of a callable an answer shows at no source line is an index defect too: its place is hidden
	memgraph.ObserveUnplaced(func(q string, nd query.Node) {
		p.Tell(fmt.Sprintf("index defect in %s: node %s (%s) shown with no place", q, nd.ID, nd.Kind))
	})
	stopProfiles, err := p.startProfiles(ctx, f)
	if err != nil {
		p.Tell(err)
		return ExitRefused
	}
	defer stopProfiles()
	return do()
}

// heartbeat is how often a running query reports its traversal counters: a report, never a limit.
const heartbeat = 30 * time.Second

// Hold holds the generation that the flags name while do runs, with a directory for what do writes that is removed at
// the end. What do gives as after, if anything, asks nothing of the graph: it runs when the generation is given back,
// and its status is the program's. quiet leaves out the events of the queries that are answered without an error.
func (p Program) Hold(ctx context.Context, f Flags, quiet bool, do func(pin *held.Pin, scratch string) (code int, after func() int)) int {
	scratch, err := os.MkdirTemp("", p.Name+"-spill-")
	if err != nil {
		p.Tell(err)
		return ExitFault
	}
	code := p.hold(ctx, f, quiet, scratch, do)
	if err := os.RemoveAll(scratch); err != nil {
		p.Tell("removing the spill directory:", err)
		return ExitFault
	}
	return code
}

func (p Program) hold(ctx context.Context, f Flags, quiet bool, scratch string, do func(pin *held.Pin, scratch string) (int, func() int)) int {
	limit, err := capacity.RuntimeMemoryLimit(f.Claim) // the session runs within its claim
	if err != nil {
		p.Tell("-claim:", err)
		return ExitRefused
	}
	debug.SetMemoryLimit(limit)
	var layers []held.Layer
	if f.Layer != "" {
		text, err := os.ReadFile(f.Layer)
		if err == nil {
			layers, err = held.ReadLayers(text)
		}
		if err != nil {
			p.Tell("-layer:", err)
			return ExitRefused
		}
	}
	h, err := held.NewHolder(held.HolderConfig{Layers: layers, Claim: f.Claim, Width: f.Width, Scratch: scratch, Sink: events{say: p.Say, quiet: quiet},
		ClaimsSince: registry.ClaimsSince(), Now: p.Now, Heartbeat: heartbeat})
	if err != nil {
		p.Tell("-claim and -width:", err)
		return ExitRefused
	}
	st, err := held.OpenStore(f.Store)
	if err != nil {
		p.Tell("-store:", err)
		return ExitRefused
	}
	// the pin holds the generation's reader lease against retention and its bytes charged to the claim until released
	pin, err := h.Pin(ctx, st, f.Project, f.Repository, f.Generation)
	if err != nil {
		p.Tell("opening the generation:", err)
		return ExitCode(err)
	}
	code, after := do(pin, scratch)
	if err := pin.Release(); err != nil {
		p.Tell("releasing the generation:", err)
		return ExitFault
	}
	if after != nil {
		return after()
	}
	return code
}

// Asked is what every document of a program is answered with: the generation, a session of its own in the directory
// sessions ("" for one that ends with the documents) and the table of the calls that take a key, whose value no answer shows.
func Asked(pin *held.Pin, sessions string, kept gql.HeldAnswers) (gql.Config, error) {
	sess, err := gql.OpenSession(sessions)
	if err != nil {
		return gql.Config{}, err
	}
	keys, err := keycalls.Table()
	if err != nil {
		return gql.Config{}, err
	}
	return gql.Config{Pin: pin, Session: sess, CallRoles: keys, Held: kept}, nil
}

// Answered writes the answer of a document, out and err as gql.Run gives them, and says how it ended.
func (p Program) Answered(to io.Writer, out string, err error) int {
	if out != "" {
		if _, no := fmt.Fprintln(to, out); no != nil {
			p.Tell("writing the answer:", no)
			return ExitFault
		}
	}
	switch {
	case errors.Is(err, gql.ErrInvalid):
		return ExitRefused
	case err != nil:
		p.Tell(err)
		return ExitCode(err)
	}
	return ExitAnswered
}
