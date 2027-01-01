package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/verification/component"
)

// lockMark stands at the declaration of a lock, before what its order is. Several locks declared by one line are joined
// by " | ". After "freed?" are the places where it is not known whether the lock that is held is given back.
const lockMark = "LOCK "

// TestVerification_theOrderOfLocks holds, for a program of each language whose locks the graph knows, what the order of
// the locks says of each: every lock of the program is marked, and every mark is one of a lock.
func TestVerification_theOrderOfLocks(t *testing.T) {
	paths, err := filepath.Glob("testdata/component/*.txtar")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		language := strings.TrimSuffix(filepath.Base(path), ".txtar")
		t.Run(language, func(t *testing.T) {
			if language == "c" || language == "c++" {
				headers, err := filepath.Abs(filepath.Join("testdata", "sysinclude"))
				require.NoError(t, err)
				t.Setenv("CPATH", headers)
			}
			a := heldfixture.Read(t, path)
			rd := languageReader(t, language, a.Files)
			var want []string
			for file, text := range a.Files {
				for i, line := range strings.Split(text, "\n") {
					if _, expected, marked := strings.Cut(line, lockMark); marked {
						want = append(want, fmt.Sprintf("%s:%d %s", file, i+1, strings.TrimSpace(strings.TrimSuffix(expected, "*/"))))
					}
				}
			}
			slices.Sort(want)
			for _, width := range []int{1, 4} {
				lim, err := capacity.Effective(1<<30, width)
				require.NoError(t, err)
				o, err := component.Read(t.Context(), lim, func() (component.Ask, error) { return componentAsker(t, rd), nil })
				require.NoError(t, err)
				require.Equal(t, want, standings(o), "at width %d", width)
			}
		})
	}
}

func componentAsker(t *testing.T, rd query.Reader) component.Ask {
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
		out, err := gql.Run(ctx, gql.Config{Reader: rd, Session: sess,
			Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
		return []byte(out), err
	}
}

// standings are what is said of the locks declared by each line.
func standings(o *component.Order) []string {
	short := func(name string) string { return name[strings.LastIndexAny(name, "./")+1:] }
	at := map[string][]string{}
	for i, l := range o.Locks {
		var says string
		switch standing, by := o.Of(i); standing {
		case component.InOrder:
			says = "in order"
		case component.InCircle:
			var names []string
			for _, b := range by {
				names = append(names, short(o.Locks[b].Objects[0].Name))
			}
			slices.Sort(names)
			says = "circle " + strings.Join(names, " ")
		case component.Open:
			says = "unknown call" // the nearest, of its own if there are any
			calls := o.Locks[by[0]].Unknown
			if len(l.Unknown) > 0 {
				calls = l.Unknown
			}
			for i, u := range calls {
				if len(u.Way.Hops()) == len(calls[0].Way.Hops()) && (i == 0 || u.Place != calls[i-1].Place) {
					says += " " + filepath.Base(u.Place)
				}
			}
		}
		for i, place := range l.MaybeFreed {
			if i == 0 {
				says += ", freed?"
			}
			says += " " + filepath.Base(place)
		}
		of := map[string]bool{}
		for _, ob := range l.Objects {
			if !of[ob.Place] {
				of[ob.Place] = true
				at[ob.Place] = append(at[ob.Place], says)
			}
		}
	}
	var out []string
	for place, says := range at {
		slices.Sort(says)
		out = append(out, place+" "+strings.Join(says, " | "))
	}
	slices.Sort(out)
	return out
}
