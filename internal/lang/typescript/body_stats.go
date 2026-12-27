package typescript

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// secBodyStats is a bodyStatsRecord: the counters of one body translate sub-unit, kept with its output so a reused
// sub-unit still reports them.
const secBodyStats = secSurface + 1

// bodyStats are the counters of body translation: the counters every language keeps, and the call sites by how
// their callee was established.
type bodyStats struct {
	lang.Counters
	Basis   map[string]int64 // ops by provenance basis
	Open    map[string]int64 // Open ops and block exits by Provenance.Why
	Members map[string]int64 // named member accesses (reads, writes, method callees) by whether the receiver is typed
}

func newBodyStats() *bodyStats {
	return &bodyStats{Counters: lang.NewCounters(), Basis: map[string]int64{}, Open: map[string]int64{}, Members: map[string]int64{}}
}

// member counts one named member access, by whether its receiver's type is established.
func (s *bodyStats) member(typed bool) {
	if typed {
		s.Members["receiver typed"]++
		return
	}
	s.Members["receiver untyped"]++
}

// countBody adds a finished body: the counters every language keeps, its ops by basis, and its Open ops and block
// exits by reason.
func (s *bodyStats) countBody(b *model.Body) {
	s.CountBody(b)
	for _, p := range b.Ops.Prov {
		s.Basis[p.Basis.String()]++
		if p.Compl == model.CompletenessOpen {
			s.Open[p.Why.String()]++
		}
	}
	for _, p := range b.Blocks.Prov {
		if p.Compl == model.CompletenessOpen {
			s.Open[p.Why.String()]++
		}
	}
}

// call counts one call site of class c.
func (s *bodyStats) call(c string) { s.Calls[c]++ }

// bodyStatsRecord is bodyStats in the store layout: one key and count per counter.
type bodyStatsRecord struct {
	Key     []model.StrIx
	N       []int64
	Strings model.Strings
}

const (
	statBodies    = "bodies"
	statOps       = "ops"
	statMaxOps    = "max ops"
	statTruncated = "truncated"
	statCall      = "call "
	statOpaque    = "opaque "
	statNot       = "not-modeled "
	statRow       = "row "
	statBasis     = "basis "
	statOpen      = "open "
	statMember    = "member "
)

func (s *bodyStats) record() *bodyStatsRecord {
	r := &bodyStatsRecord{}
	in := model.NewInterner(&r.Strings)
	add := func(k string, n int64) {
		if n != 0 {
			r.Key, r.N = append(r.Key, in.Intern(k)), append(r.N, n)
		}
	}
	add(statBodies, s.Bodies)
	add(statOps, s.Ops)
	add(statMaxOps, s.MaxOps)
	add(statTruncated, s.Truncated)
	for _, group := range []struct {
		prefix string
		m      map[string]int64
	}{{statCall, s.Calls}, {statOpaque, s.Opaque}, {statNot, s.NotModeled}, {statBasis, s.Basis}, {statOpen, s.Open}, {statMember, s.Members}} {
		for _, k := range sortedKeys(group.m) {
			add(group.prefix+k, group.m[k])
		}
	}
	for _, no := range sortedRows(s.Rows) {
		add(rowKey(no), s.Rows[no])
	}
	return r
}

// bodyStatsOf reads the counters of a body sub-unit's output.
func bodyStatsOf(out []byte) (*bodyStats, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(secBodyStats)
	if !ok {
		return nil, fmt.Errorf("%w: a body output without its counters", store.ErrCorrupt)
	}
	var r bodyStatsRecord
	if err := b.View(i, secBodyStats, &r); err != nil {
		return nil, err
	}
	if len(r.Key) != len(r.N) {
		return nil, fmt.Errorf("%w: body counter columns differ", store.ErrCorrupt)
	}
	s := newBodyStats()
	for k := range r.Key {
		if int(r.Key[k]) >= r.Strings.Len() {
			return nil, fmt.Errorf("%w: body counter key %d", store.ErrCorrupt, r.Key[k])
		}
		key, n := r.Strings.At(r.Key[k]), r.N[k]
		switch {
		case key == statBodies:
			s.Bodies = n
		case key == statOps:
			s.Ops = n
		case key == statMaxOps:
			s.MaxOps = n
		case key == statTruncated:
			s.Truncated = n
		case strings.HasPrefix(key, statCall):
			s.Calls[strings.TrimPrefix(key, statCall)] = n
		case strings.HasPrefix(key, statOpaque):
			s.Opaque[strings.TrimPrefix(key, statOpaque)] = n
		case strings.HasPrefix(key, statNot):
			s.NotModeled[strings.TrimPrefix(key, statNot)] = n
		case strings.HasPrefix(key, statBasis):
			s.Basis[strings.TrimPrefix(key, statBasis)] = n
		case strings.HasPrefix(key, statOpen):
			s.Open[strings.TrimPrefix(key, statOpen)] = n
		case strings.HasPrefix(key, statMember):
			s.Members[strings.TrimPrefix(key, statMember)] = n
		case strings.HasPrefix(key, statRow):
			no, err := strconv.Atoi(strings.TrimPrefix(key, statRow))
			if err != nil {
				return nil, fmt.Errorf("%w: body counter %q", store.ErrCorrupt, key)
			}
			s.Rows[uint16(no)] = n
		default:
			return nil, fmt.Errorf("%w: unknown body counter %q", store.ErrCorrupt, key)
		}
	}
	return s, nil
}

// bodyMaxOps is the counter key of the largest callable's ops (the coverage takes the largest, not the sum).
const bodyMaxOps = "ops of the largest callable"

// counts adds the counters to a resolve record's counter map (the coverage report's Translate section reads them
// by these keys).
func (s *bodyStats) counts(into map[string]int64) {
	into[countBody+"callable bodies"] += s.Bodies
	into[countBody+"ops"] += s.Ops
	into[countBody+fmt.Sprintf("bodies truncated at MaxOpsPerCallable (%d)", maxOps)] += s.Truncated
	into[countBody+bodyMaxOps] = max(into[countBody+bodyMaxOps], s.MaxOps)
	for k, n := range s.Calls {
		into[countBody+"call sites: "+k] += n
	}
	for k, n := range s.Opaque {
		into[countBody+"not-modeled records: "+k] += n
	}
	for k, n := range s.NotModeled {
		into[countBody+"not modeled: "+k] += n
	}
	for k, n := range s.Basis {
		into[countBody+"ops with basis "+k] += n
	}
	for k, n := range s.Open {
		into[countBody+"Open ops and block exits: "+k] += n
	}
	for k, n := range s.Members {
		into[countBody+"member accesses: "+k] += n
	}
}
