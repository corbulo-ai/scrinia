package lang

import (
	"errors"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// MaxOpsPerCallable is the work budget of one callable body (capacity.MaxOpsPerCallable).
func MaxOpsPerCallable() int { return int(capacity.Constant(capacity.MaxOpsPerCallable)) }

// Fuse is the MaxOpsPerCallable fuse of one callable body. A trip is a defect of the index: past it
// nothing more is translated, the body is never stored partial, the callable's sub-unit fails (FuseFailure), and
// the unit stores Absent bodies for the callable and its closures in its place (Counters.SettleFused).
type Fuse struct {
	limit   int
	tripped bool
}

// NewFuse returns a fuse that trips at limit ops (MaxOpsPerCallable; tests lower it).
func NewFuse(limit int) Fuse { return Fuse{limit: limit} }

// Over reports whether a body of ops ops has reached the fuse. The first trip counts one truncated callable in c
// and reports the limit to ru as a fuse defect; once tripped it stays tripped.
func (f *Fuse) Over(ops int, ru run.Unit, c *Counters) bool {
	if f.tripped {
		return true
	}
	if ops < f.limit {
		return false
	}
	f.tripped = true
	c.Truncated++
	ru.LimitHit(capacity.MaxOpsPerCallable, run.OutcomeFuseDefect)
	return true
}

// Tripped reports whether the fuse has tripped.
func (f *Fuse) Tripped() bool { return f.tripped }

// FuseFailure is the failure of the sub-unit translating callable name when its translation tripped the fuse at
// limit ops: internal, reason Budget.
func FuseFailure(name string, limit int) error {
	return run.Fail(run.ClassInternal, model.ReasonBudget, "%s: the translation passed the MaxOpsPerCallable fuse (%d ops)", name, limit)
}

// FuseTrip is err's fuse trip of a callable's body: the *capacity.FuseError of MaxOpsPerCallable that
// translate.Body.Finish returns for every language; nil when err is none.
func FuseTrip(err error) *capacity.FuseError {
	var fe *capacity.FuseError
	if !errors.As(err, &fe) || fe.Limit != capacity.MaxOpsPerCallable {
		return nil
	}
	return fe
}

// FuseTripped reports whether err is a fuse trip of a callable's body (FuseTrip), and reports the trip to ru as a
// fuse defect.
func FuseTripped(ru run.Unit, err error) bool {
	if FuseTrip(err) == nil {
		return false
	}
	ru.LimitHit(capacity.MaxOpsPerCallable, run.OutcomeFuseDefect)
	return true
}

// Fused reads the error of a callable's translation in its own sub-unit: a fuse trip (FuseTripped) is the
// sub-unit's failure (FuseFailure; the unit then stores Absent bodies, SettleFused); any other error is returned
// unchanged.
func Fused(ru run.Unit, name string, err error) error {
	if !FuseTripped(ru, err) {
		return err
	}
	return FuseFailure(name, int(FuseTrip(err).Max))
}

// SettleFused returns res, unless it failed at the fuse (reason Budget): then it counts one translate failure and
// returns res settled with absent's output, the fragment holding Absent bodies in the rows the translation would
// have filled.
func (c *Counters) SettleFused(res run.Result, absent func() ([]byte, error)) (run.Result, error) {
	if res.State != run.StateFailed || res.Err.Reason != model.ReasonBudget {
		return res, nil
	}
	c.Calls[TranslateFailures]++
	out, err := absent()
	if err != nil {
		return run.Result{}, err
	}
	return run.Result{ID: res.ID, Key: res.Key, State: run.StateDone, Output: out}, nil
}
