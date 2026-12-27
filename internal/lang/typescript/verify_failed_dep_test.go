package typescript

import (
	"context"
	"crypto/sha256"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// failSub is a run.Unit that runs every sub-unit (no cache) and keeps its outputs.
type failSub struct {
	mu   sync.Mutex
	id   run.UnitID
	outs map[run.UnitID][]byte
}

func (u *failSub) ID() run.UnitID                                    { return u.id }
func (u *failSub) Profile() *run.Profile                             { return nil }
func (u *failSub) Charge(capacity.LimitID, int64) bool               { return true }
func (u *failSub) LimitHit(capacity.LimitID, run.LimitOutcome)       {}
func (u *failSub) Cached(model.Stage, run.Key) ([]byte, bool, error) { return nil, false, nil }
func (u *failSub) Wrote(run.Counter, int64) error                    { return nil }
func (u *failSub) Grow(context.Context, int64) error                 { return errors.New("failSub: no memory ledger") }
func (u *failSub) Shrink(int64) error                                { return errors.New("failSub: no memory ledger") }
func (u *failSub) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}
func (u *failSub) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
	out, err := work()
	if err != nil {
		return run.Result{}, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.outs[id] = out
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, nil
}

// failedDepRun is what a translation produced when some resolve units failed.
type failedDepRun struct {
	files  map[string]*model.FileFragment
	bodies map[string]*model.Body
	origin map[string]langtest.BodyOrigin
	units  []string
}

// translateFailing runs parse and resolve over files as langtest.Translate does, except that every resolve unit
// whose name contains one of fail settles StateFailed (as the run executor settles a unit whose work failed) and
// is not run; its dependants run with that failed result among their deps, as run.Executor gives it to them.
func translateFailing(t *testing.T, files map[string]string, fail ...string) *failedDepRun {
	t.Helper()
	l, err := New()
	require.NoError(t, err)
	src := langtest.Src{}
	var lf []lang.File
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		b := []byte(files[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, 2)
	require.NoError(t, err)
	st := l.Steps()
	ctx := context.Background()
	ps := st.Parse(lf, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(ctx, nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	rs, err := st.Resolve(ctx, lf, parsed, src, lim)
	require.NoError(t, err)
	out := &failedDepRun{files: map[string]*model.FileFragment{}, bodies: map[string]*model.Body{}, origin: map[string]langtest.BodyOrigin{}}
	res := make([]*run.Result, len(rs.Units))
	var settle func(i int)
	settle = func(i int) {
		if res[i] != nil {
			return
		}
		s := rs.Units[i]
		out.units = append(out.units, s.ID.Name)
		for _, f := range fail {
			if strings.Contains(s.ID.Name, f) {
				res[i] = &run.Result{ID: s.ID, State: run.StateFailed, Err: &run.UnitError{Class: run.ClassInternal, Reason: model.ReasonInternalFailure, Message: "forced by the test"}}
				return
			}
		}
		var deps []run.Result
		for _, d := range s.Deps {
			settle(d)
			deps = append(deps, *res[d])
		}
		u := &failSub{id: s.ID, outs: map[run.UnitID][]byte{}}
		b, err := s.Work(ctx, u, deps)
		require.NoError(t, err, s.ID.Name)
		res[i] = &run.Result{ID: s.ID, State: run.StateDone, Output: b}
		out.collect(t, b, u.outs)
	}
	for i := range rs.Units {
		settle(i)
	}
	return out
}

// collect reads a resolve unit's stored file fragments and bodies, as langtest's harness does.
func (o *failedDepRun) collect(t *testing.T, typesOut []byte, outs map[run.UnitID][]byte) {
	tb, err := store.Parse(typesOut)
	require.NoError(t, err)
	i, ok := tb.First(store.SecPublish)
	if !ok {
		return
	}
	var rec store.UnitRecord
	require.NoError(t, tb.View(i, store.SecPublish, &rec))
	parts := map[store.Addr][]byte{}
	for id, b := range outs {
		if id.Kind == run.UnitPart {
			parts[store.AddrOf(b)] = b
		}
	}
	names := map[[2]uint32]string{}
	for k := range rec.Callables.Name {
		names[[2]uint32{rec.Callables.File[k], rec.Callables.Row[k]}] = rec.Strings.At(rec.Callables.Name[k])
	}
	for _, a := range rec.Parts.Addr {
		data, ok := parts[a]
		require.True(t, ok)
		pb, err := store.Parse(data)
		require.NoError(t, err)
		frags := map[uint32]*model.FileFragment{}
		for j, e := range pb.Entries() {
			if e.Kind == store.SecFile {
				var f model.FileFragment
				require.NoError(t, pb.View(j, store.SecFile, &f))
				frags[e.File] = &f
				o.files[f.Strings.At(f.Header.Path)] = &f
			}
		}
		for j, e := range pb.Entries() {
			if e.Kind != store.SecBody {
				continue
			}
			var b model.Body
			require.NoError(t, pb.View(j, store.SecBody, &b))
			name := names[[2]uint32{e.File, e.Key}]
			f := frags[e.File]
			o.bodies[name] = &b
			o.origin[name] = langtest.BodyOrigin{Path: f.Strings.At(f.Header.Path), Start: f.Decls.Site[f.Callables.Decl[e.Key]].Start}
		}
	}
}

// failedDepFiles: lib.ts is a module of its own (its own resolve unit), barrel.ts re-exports it, main.ts imports
// a function through the barrel, a class directly, and calls a method on a parameter of that class.
var failedDepFiles = map[string]string{
	"tsconfig.json": `{"compilerOptions": {"module": "esnext", "moduleResolution": "bundler"}}`,
	"lib.ts":        "export function f() {}\nexport class C { m() {} }\n",
	"barrel.ts":     "export * from './lib';\n",
	"main.ts":       "import { f } from './barrel';\nimport { C } from './lib';\nexport function h(c: C) { c.m(); f(); }\n",
}

// TestVerifyFailedDependencyUnit (C03-F8): when lib.ts's resolve unit fails, the names main.ts imports from it,
// directly or through barrel.ts's export *, are not established: the imports must be Open with a reason that says
// the dependency unit failed (InternalFailure), never "not exported" (TypeCheckError) or "not in the checkout"
// (MissingDependency). Control: with no unit failing, both imports are Exact.
func TestVerifyFailedDependencyUnit(t *testing.T) {
	ok := translateFailing(t, failedDepFiles)
	var buf strings.Builder
	require.NoError(t, translate.PrintFile(&buf, ok.files["main.ts"]))
	require.Contains(t, buf.String(), "Import.Member f -> lib.ts.f (Resolved, Exact)")
	require.Contains(t, buf.String(), "Import.Member C -> lib.ts.C (Resolved, Exact)")

	bad := translateFailing(t, failedDepFiles, "lib.ts")
	t.Logf("units: %v", bad.units)
	fr, has := bad.files["main.ts"]
	require.True(t, has)
	buf.Reset()
	require.NoError(t, translate.PrintFile(&buf, fr))
	t.Logf("main.ts with lib.ts's unit failed:\n%s", buf.String())
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "Import.Member") {
			require.Contains(t, l, "Open, InternalFailure", "import of a failed unit: %s", l)
		}
	}
}

// TestVerifyFailedDependencyTyping (C04-F10): with lib.ts's unit failed, body typing of h cannot see C; the call
// c.m() is then a call through c's member m read by name (an indirect call), and the read's Open reason
// must name the failure, not MissingType ("a type that could not be established", what an unannotated receiver
// gets); f() through the barrel must not say TypeCheckError. Control: with no unit failing, c.m() is typed by C (a
// method reference, no member read by name).
func TestVerifyFailedDependencyTyping(t *testing.T) {
	check := func(r *failedDepRun, lines ...string) []string {
		b, ok := r.bodies["h"]
		require.True(t, ok)
		o := r.origin["h"]
		facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(failedDepFiles[o.Path])), o.Start, b)
		require.NoError(t, err)
		return fx.Check(lines, nil, facts, anchors)
	}
	require.Empty(t, check(translateFailing(t, failedDepFiles), "no L3 `c.m` prov Syntax Open MissingType",
		"no L3 `c.m` ops: FieldRead"))
	require.Empty(t, check(translateFailing(t, failedDepFiles, "lib.ts"),
		"L3 `c.m` ops: FieldRead", "L3 `c.m` prov Syntax Open InternalFailure", "L3 `c.m()` ops: Call.Plain",
		"no L3 `f()` prov Resolved Open TypeCheckError"))
}
