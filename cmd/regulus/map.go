package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/readcmd"
	"github.com/corbulo-ai/scrinia/verification"
)

// mapCommand lists what is to be checked in the application (package verification): "map" every kind with its candidates,
// "map <kind>" one kind alone, "map <kind> <reason>" those of it that are behind the others for the reason, and
// "map <kind> <name or place>" one candidate with what is handed over for it. It reads the generation
// through GraphQL documents alone, by the schema a customer is served.
const mapCommand = "map"

// mapKindTime is what one question for a kind may take where -kind-time says nothing. On repositories of 13,000 functions
// the slowest takes half a minute on a busy machine; one that takes four times that is not worth holding back the others.
const mapKindTime = 2 * time.Minute

// kindTimeFits refuses -kind-time with anything but the map, and a time that is none.
func kindTimeFits(command string, most time.Duration) error {
	if _, _, is := listed(command); most != 0 && !is {
		return errors.New("-kind-time goes with map")
	}
	if most < 0 {
		return fmt.Errorf("-kind-time %s: want more than 0", most)
	}
	return nil
}

// orderNames are the values of -order.
const orderNames = "reach, reach-ways"

func orderFits(command, order string) error {
	if order == "" {
		return nil
	}
	if _, _, is := listed(command); !is {
		return errors.New("-order goes with map")
	}
	if !slices.Contains(strings.Split(orderNames, ", "), order) {
		return fmt.Errorf("-order %q: want %s", order, orderNames)
	}
	return nil
}

// listed is the kind and the candidate that the command names, if it is a map command; "" for none.
func listed(command string) (kind, candidate string, is bool) {
	if command == mapCommand {
		return "", "", true
	}
	rest, is := strings.CutPrefix(command, mapCommand+" ")
	kind, candidate, _ = strings.Cut(strings.TrimSpace(rest), " ")
	return kind, strings.TrimSpace(candidate), is
}

func runMap(ctx context.Context, o options, pin *held.Pin, kind, candidate string) int {
	lim, err := capacity.Effective(o.Claim, o.Width)
	if err != nil {
		program.Tell("-claim and -width:", err)
		return readcmd.ExitRefused
	}
	how := verification.Reading{ListTime: cmp.Or(o.kindTime, mapKindTime), Order: verification.Ordering(o.order)}
	if !o.JSON {
		how.Write = func(text string) error { _, err := fmt.Print(text); return err }
	}
	m, err := readMap(ctx, lim, how, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), time.Now), kind, candidate)
	if err != nil {
		program.Tell("map:", err)
		return readcmd.ExitFault
	}
	fmt.Fprint(os.Stderr, refusedOfKinds(m))
	if o.JSON {
		if err := json.NewEncoder(os.Stdout).Encode(m); err != nil {
			program.Tell("map: writing it:", err)
			return readcmd.ExitFault
		}
	}
	return readcmd.ExitAnswered
}

func readMap(ctx context.Context, lim *capacity.Limits, how verification.Reading, of func(part string) (verification.Ask, error), kind, candidate string) (*verification.KindMap, error) {
	if kind == "" {
		return verification.ReadKinds(ctx, lim, how, of)
	}
	return verification.ReadKind(ctx, lim, how, kind, candidate, of)
}

// refusedOfKinds says, an event for each kind of the map, how many facts the graph refused in its answers that the kind did
// not have to read: the map does not show them.
func refusedOfKinds(m *verification.KindMap) string {
	var b strings.Builder
	for _, g := range m.Groups {
		for _, k := range g.Kinds {
			if k.Refused.Count > 0 {
				fmt.Fprintf(&b, "event map kind %q: %d facts refused and not read, the first: %s\n", k.Name, k.Refused.Count, k.Refused.Example)
			}
		}
	}
	return b.String()
}

// refusedOfRow is the same of a row that is proved.
func refusedOfRow(m *verification.RowMap) string {
	if m.Refused.Count == 0 {
		return ""
	}
	return fmt.Sprintf("event map row %q: %d facts refused and not read, the first: %s\n", m.Number, m.Refused.Count, m.Refused.Example)
}

// mapAsker gives each kind of the map an Ask of its own.
func mapAsker(pin *held.Pin, r *readcmd.Room, now func() time.Time) func(kind string) (verification.Ask, error) {
	return asker("map", pin, r, now)
}

// asker gives each part of a command's work, a row or a place, an Ask of its own: a session, and the list its next page is
// of. The time of each document is an event: which list of which row a slow map waits for.
func asker(work string, pin *held.Pin, r *readcmd.Room, now func() time.Time) func(part string) (verification.Ask, error) {
	return askerWith(work, r, now, func(kept gql.HeldAnswers) (gql.Config, error) { return readcmd.Asked(pin, "", kept) })
}

// asker is the Ask of what the command names. The program's own documents are asked of every repository, so one about a language that this
// one does not have has no rows. A document that was typed is refused it, since it is a slip of whoever wrote it.
func (o options) asker(work string, pin *held.Pin) func(part string) (verification.Ask, error) {
	return askerWith(work, readcmd.NewRoom(pin.ClaimLeft), time.Now, func(kept gql.HeldAnswers) (gql.Config, error) {
		cfg, err := readcmd.Asked(pin, "", kept)
		cfg.RefuseAbsent = o.typed
		return cfg, err
	})
}

// askerWith is the same with what each Ask is answered with.
func askerWith(work string, r *readcmd.Room, now func() time.Time, with func(kept gql.HeldAnswers) (gql.Config, error)) func(part string) (verification.Ask, error) {
	return func(row string) (verification.Ask, error) {
		kept := r.Row()
		cfg, err := with(kept)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
			start := now()
			cfg.Request = &gql.Request{Operation: operation, Variables: variables}
			out, err := gql.Run(ctx, cfg, document, gql.JSON)
			kept.Ended()
			fmt.Fprintf(events, "event %s %q %s %s answered in %d ms\n", work, row, operation, variables, now().Sub(start).Milliseconds())
			if errors.Is(err, gql.ErrInvalid) {
				return nil, fmt.Errorf("%w: %s", err, out) // the validator's messages
			}
			return []byte(out), err
		}, nil
	}
}
