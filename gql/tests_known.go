package gql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Whether every test's calls are known is a fact of a generation, not of a question: the stored calls follow from
// every test of the repository, reading test code, is complete or it is not, whatever function a question then asks
// about. Function.testedBy reads it where a function's own callers are not all known (testedBy), and it is decided
// once per generation in the process: the follow reaches what every test reaches (on Sentry's head 5.1M nodes, 93 s),
// so made per question it cost every function's tests the whole repository's.

// testsKnownByGeneration holds the decision per generation, by its manifest address (query.Query.Generation): one
// boolean per generation the process answered testedBy on, the same answer for the same manifest whoever asks.
var testsKnownByGeneration = &testsKnownMemo{gens: map[string]*testsKnownEntry{}}

type testsKnownMemo struct {
	mu   sync.Mutex
	gens map[string]*testsKnownEntry
}

// testsKnownEntry is one generation's decision. Its mutex is held while the decision is made, so documents asking it
// at once on one generation make it once; a failed decision (the document's context ended) is not kept.
type testsKnownEntry struct {
	mu      sync.Mutex
	decided bool
	known   bool
}

func (m *testsKnownMemo) entry(gen string) *testsKnownEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.gens[gen]
	if !ok {
		e = &testsKnownEntry{}
		m.gens[gen] = e
	}
	return e
}

// testsKnownWalk is the decision's two written queries: the find of every test of the repository (testRoles) and the
// stored calls follow from them, reading test code. The follow is read for its completeness alone: it stops at the
// first break it records (stopAtBreak: one break decides "not known", and a follow recording none is the whole
// answer) and answers with its results alone (resultsOnly). Whole, from every test, it was every test's reach with
// each node tagged with the tests reaching it: on EF's 26,747 tests 4.6M nodes walked in 28 s, then tagged for
// minutes.
func testsKnownWalk() (find, walk json.RawMessage, err error) {
	w := production(true)
	w["callableRole"] = testRoles
	if find, err = json.Marshal(findQuery([]string{"callable"}, w)); err != nil {
		return nil, nil, fmt.Errorf("gql: the tests' find: %w", err)
	}
	q := storedQuery("calls")
	q["resultsOnly"], q["stopAtBreak"] = true, true
	if walk, err = json.Marshal(q); err != nil {
		return nil, nil, fmt.Errorf("gql: the tests' calls follow: %w", err)
	}
	return find, walk, nil
}

// testsKnown reports whether every test's calls are known on generation gen (its manifest address): decided by the
// first document asking it on gen in the process, read by every later one. Its two queries are asked of the reader
// directly, neither held by the runner, and the follow for its completeness alone (CompleteOnly): stopped at its first
// break it had queued every callee of every test, and placing them as its frontier cost a PR's first testedBy read
// 85 s on Sentry's head.
func (rn *runner) testsKnown(ctx context.Context, gen string) (bool, error) {
	if gen == "" {
		return false, errors.New("gql: whether every test's calls are known: the answer names no generation")
	}
	e := testsKnownByGeneration.entry(gen)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.decided {
		return e.known, nil
	}
	find, walk, err := testsKnownWalk()
	if err != nil {
		return false, err
	}
	tests, err := fromEngine(rn.rd.Run(ctx, query.Written{Text: find}))
	if err != nil {
		return false, err
	}
	if tests.Query.Generation != gen {
		return false, errors.New("gql: whether every test's calls are known: the tests were found on another generation than the answer's")
	}
	known := tests.Complete // a find left undecided somewhere may miss a test: its calls are not known
	if starts := wrap(tests).results(); known && len(starts) > 0 {
		handles := make([]string, len(starts))
		for i, n := range starts {
			handles[i] = n.Handle
		}
		reached, err := fromEngine(rn.rd.Run(ctx, query.Written{Text: walk, Starts: handles, TestCode: true, CompleteOnly: true}))
		if err != nil {
			return false, err
		}
		known = reached.Complete
	}
	e.decided, e.known = true, known
	return known, nil
}

// knownByTests is answer a decided by the tests' own calls (doTestsKnown): where every test's calls are known on a's
// generation, no test reaches a's rows through code the index does not see, so the breaks a stops at (open caller
// sets, absent units: callers it cannot name) hide no test, and a is complete with no gap. Otherwise, or where a is
// already complete or is cut by a filter (a frontier, which no test's calls decide), a itself.
func (rn *runner) knownByTests(ctx context.Context, a *query.Section) (*query.Section, error) {
	if a.Complete || len(a.Frontier) > 0 || len(a.Breaks) == 0 {
		return a, nil
	}
	known, err := rn.testsKnown(ctx, a.Query.Generation)
	if err != nil || !known {
		return a, err
	}
	d := *a
	d.Query.Name, d.Query.Hash = doTestsKnown, doTestsKnown+"-of-"+a.Query.Hash
	d.Breaks, d.Complete = []query.Break{}, true
	return &d, nil
}
