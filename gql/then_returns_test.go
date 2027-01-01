package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// readAndCheck are a read before a check (late) and after one (early), each with the read behind a call nobody knows.
var readAndCheck = map[string]map[string]string{
	"java": {"p/P.java": `package p;
import com.google.common.base.Preconditions;
import org.springframework.transaction.annotation.Transactional;
class P {
  private final Votes votes; private final Gate gate;
  P(Votes v, Gate g) { votes = v; gate = g; }
  @Transactional
  String late(Request r) {
    Preconditions.checkNotNull(r);
    String id = r.id();
    String all = votes.read(id);
    return gate.answer(all);
  }
  String early(Request r) {
    String id = r.id();
    gate.allowed(id);
    return votes.read(id);
  }
}
record Request(String id) {}
class Votes { private final VoteRepository repo; Votes(VoteRepository r) { repo = r; } String read(String id) { return repo.findById(id).orElseThrow().text(); } }
class Gate { void allowed(String id) { if (id.isEmpty()) throw new IllegalStateException(); } String answer(String all) { allowed(all); return all; } }
interface VoteRepository extends org.springframework.data.repository.CrudRepository<Vote, String> {}
record Vote(String text) {}
`},
	"go": {"go.mod": "module app\n\ngo 1.22\n", "a.go": `package app

import "errors"

type Store interface{ Get(id string) (string, error) }

type P struct{ s Store }

func (p *P) read(id string) (string, error) { return p.s.Get(id) }

func allowed(id string) error {
	if id == "" {
		return errors.New("no")
	}
	return nil
}

func (p *P) late(id string) (string, error) {
	v, err := p.read(id)
	if err != nil {
		return "", err
	}
	return v, allowed(id)
}

func (p *P) early(id string) (string, error) {
	if err := allowed(id); err != nil {
		return "", err
	}
	return p.read(id)
}
`},
	"typescript": {"package.json": "{}", "a.ts": `import { db } from 'db'
async function read(id: string) { return await db.get(id) }
function allowed(id: string) { if (!id) throw new Error('no') }
export async function late(id: string) {
  const v = await read(id)
  allowed(id)
  return v
}
export async function early(id: string) {
  allowed(id)
  return await read(id)
}
`},
}

// TestThen_ifCallsReturn: a claim that is open for a call nobody knows says what it is if that call returns, and names the call. That a path
// leads past it does not depend on what it runs; that no path leads to the check does, and stays open.
func TestThen_ifCallsReturn(t *testing.T) {
	for lang, files := range readAndCheck {
		t.Run(lang, func(t *testing.T) {
			hold := heldfixture.Hold
			if lang == "java" {
				hold = heldfixture.HoldJava
			}
			h := hold(t, files)
			type sure struct {
				Result string
				Calls  []struct{ Place string }
			}
			type verdict struct {
				Result        string
				IfCallsReturn *sure
				Assumed       []struct{ Kind, Place string }
			}
			settled := func(v verdict) string {
				if v.Result == "Unresolved" && v.IfCallsReturn != nil {
					require.NotEmpty(t, v.IfCallsReturn.Calls)
					return v.IfCallsReturn.Result
				}
				return v.Result
			}
			ask := func(in, assume string) (before, after verdict) {
				var got struct {
					Functions struct{ Rows []struct{ Then verdict } }
					Ops       struct{ Rows []struct{ Then verdict } }
				}
				// ifCallsReturn is not asked: the answer has it
				askHeld(t, h, `{ functions(named: "`+in+`") { rows { then(callee: ["read"], claim: SomePath`+assume+`, before: {callee: ["allowed"]}) { result } } }
					ops(callee: ["read"], op: [Call], owner: "`+in+`") { rows { then(callee: ["allowed"], claim: SomePath`+assume+`) { result } } } }`, &got)
				require.Len(t, got.Functions.Rows, 1)
				require.Len(t, got.Ops.Rows, 1)
				return got.Functions.Rows[0].Then, got.Ops.Rows[0].Then
			}
			before, after := ask("late", "")
			require.Equal(t, "Holds", settled(before), "the read can run before any check")
			require.Equal(t, "Unresolved", after.Result)
			require.Equal(t, "Holds", settled(after), "the check comes after the read")
			before, after = ask("early", "")
			require.Equal(t, "Refuted", before.Result)
			require.NotEqual(t, "Holds", settled(after), "no check comes after the read")

			_, after = ask("late", ", assume: [CallsReturn]")
			require.Equal(t, "Holds", after.Result)
			require.Nil(t, after.IfCallsReturn)
		})
	}
	// the text says it in words
	h := heldfixture.Hold(t, readAndCheck["typescript"])
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: sess}, `{ ops(callee: ["read"], op: [Call], owner: "late") { rows { place then(callee: ["allowed"], claim: SomePath) { result } } } }`, gql.Text)
	require.NoError(t, err)
	require.Contains(t, out, "Holds, unless one of these calls never returns: a.ts:2")
}
