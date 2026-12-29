package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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
	m, err := readMap(ctx, lim, mapAsker(pin, readcmd.NewRoom(pin.ClaimLeft), time.Now), kind, candidate)
	if err != nil {
		program.Tell("map:", err)
		return readcmd.ExitFault
	}
	fmt.Fprint(os.Stderr, refusedOfKinds(m))
	if o.JSON {
		err = json.NewEncoder(os.Stdout).Encode(m)
	} else {
		_, err = fmt.Print(m.Text())
	}
	if err != nil {
		program.Tell("map: writing it:", err)
		return readcmd.ExitFault
	}
	return readcmd.ExitAnswered
}

func readMap(ctx context.Context, lim *capacity.Limits, of func(part string) (verification.Ask, error), kind, candidate string) (*verification.KindMap, error) {
	if kind == "" {
		return verification.ReadKinds(ctx, lim, of)
	}
	return verification.ReadKind(ctx, lim, kind, candidate, of)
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
			fmt.Fprintf(os.Stderr, "event %s %q %s %s answered in %d ms\n", work, row, operation, variables, now().Sub(start).Milliseconds())
			if errors.Is(err, gql.ErrInvalid) {
				return nil, fmt.Errorf("%w: %s", err, out) // the validator's messages
			}
			return []byte(out), err
		}, nil
	}
}
