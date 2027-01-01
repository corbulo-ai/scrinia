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
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/verification/function"
)

// modelMark is what a line of a program says of its division: what it divides by and, after "if", what decides the ways to
// it where they are one after another.
const modelMark = " MODEL "

// The model of a function is what its program computes: in every language each line with a division says what it divides
// by. A read shows each place where the same value is read, which is the first line for none but itself.
func TestVerificationFunction(t *testing.T) {
	for _, path := range heldfixture.Glob(t, "testdata/function", "*.txtar") {
		a := heldfixture.Read(t, path)
		name := heldfixture.Name(path)
		t.Run(name, func(t *testing.T) {
			language, _, _ := strings.Cut(name, "-")
			if language == "c" || language == "c++" {
				headers, err := filepath.Abs(filepath.Join("testdata", "sysinclude"))
				require.NoError(t, err)
				t.Setenv("CPATH", headers)
			}
			rd := languageReader(t, language, a.Files)
			ask := functionAsker(t, rd)
			says, err := function.ReadLanguages(t.Context(), ask)
			require.NoError(t, err)
			fails := "DivideByZero"
			if language == "typescript" {
				fails = "NilDeref" // no division fails there
			}
			var want, got []string
			for file, text := range a.Files {
				for i, line := range strings.Split(text, "\n") {
					_, expected, marked := strings.Cut(line, modelMark)
					if !marked {
						continue
					}
					at := fmt.Sprintf("%s:%d", file, i+1)
					want = append(want, at+" "+strings.TrimSpace(strings.TrimSuffix(expected, "*/")))
					fs, err := says.At(t.Context(), ask, at, []string{fails})
					require.NoError(t, err)
					for _, f := range fs {
						require.True(t, f.Complete, f.Gaps)
						for _, p := range f.Places {
							if p.Place == at {
								got = append(got, at+" "+modelled(f, p))
							}
						}
					}
				}
			}
			slices.Sort(want)
			slices.Sort(got)
			require.NotEmpty(t, want)
			require.Equal(t, want, got)
		})
	}
}

func functionAsker(t *testing.T, rd query.Reader) function.Ask {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	return func(ctx context.Context, document, operation string, variables []byte) ([]byte, error) {
		out, err := gql.Run(ctx, gql.Config{Reader: rd, Session: sess,
			Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, document, gql.JSON)
		return []byte(out), err
	}
}

// modelled is what the place fails on, and what decides the ways to it.
func modelled(f *function.Function, p function.Failure) string {
	out := modelOf(f, p.If)
	var ways []string
	for at := p.Block; len(f.Blocks[at].In) == 1 && f.Blocks[at].In[0].From != function.Nowhere; at = f.Blocks[at].In[0].From {
		if w := f.Blocks[at].In[0]; w.When != function.Always {
			ways = append(ways, map[bool]string{false: "not "}[w.Is]+modelOf(f, w.When))
		}
	}
	slices.Reverse(ways)
	if len(ways) > 0 {
		out += " if " + strings.Join(ways, " and ")
	}
	return out
}

func modelOf(f *function.Function, at int) string {
	v := f.Values[at]
	var args, lines []string
	for _, x := range v.Args {
		args = append(args, modelOf(f, x))
	}
	for _, p := range v.Places {
		lines = append(lines, p[strings.LastIndexByte(p, ':')+1:])
	}
	read := v.Name + "@" + strings.Join(lines, ",")
	of := "(" + strings.Join(args, ", ") + ")"
	switch v.Does {
	case function.Constant:
		return v.Constant
	case function.Parameter:
		return v.Name
	case function.Length:
		return "Length@" + strings.Join(lines, ",")
	case function.Choice:
		return "Which(" + strings.Join(args[1:], ", ") + ")"
	case function.Unknown:
		if v.Cause != function.NotRead {
			return string(v.Cause) + " " + read
		}
		if v.Name == "" {
			return v.Source + read
		}
		return read
	case function.Add, function.Sub, function.Mul, function.Quo, function.Neg, function.Shl, function.Resize:
		return string(v.Does) + string(v.Overflow) + of
	}
	return string(v.Does) + of
}
