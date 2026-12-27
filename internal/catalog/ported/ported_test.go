package ported

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/catalog/record"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The vocabulary decodes completely and states something for every callee it lists.
func TestLoad(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	require.NotEmpty(t, p.Entries)
	for _, e := range p.Entries {
		require.True(t, e.Summary != nil || len(e.Labels)+len(e.Events)+len(e.ResultTypes) > 0, e.Callee.String())
		require.NotEmpty(t, e.Source, e.Callee.String())
	}
}

// True answers from the library source for the conditional facts and the structural halves of the borderline roles:
// chainhash.NewHash returns a nil hash and a fresh error when its argument is not 32 bytes long, a fresh hash and a
// nil error when it is; json.Unmarshal
// leaves a write to its target on the panic way out and its input reaches the target; sort.Strings writes its
// argument; sync.Pool.Get returns what the pool holds; time.Now reads the clock.
func TestConditionalAndBorderlineFacts(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	by := map[c.Callee]*c.Entry{}
	for i := range p.Entries {
		by[p.Entries[i].Callee] = &p.Entries[i]
	}
	get := func(k c.Callee) *c.Entry {
		e := by[k]
		require.NotNil(t, e, k.String())
		return e
	}
	nh := get(c.Fn("github.com/btcsuite/btcd/chaincfg/chainhash", "NewHash")).Summary
	require.Len(t, nh.Conditional, 4) // the hash (slot 0) and the error (slot 1), under each length condition
	for _, k := range nh.Conditional {
		require.NotNil(t, k.Result)
		require.Equal(t, "len", k.Cond.Measure)
		require.Equal(t, "32", k.Cond.Literal)
		short := k.Cond.Operator == "!="
		require.Equal(t, short == (k.Result.Slot == 0), k.Result.Nil == c.NilAlways, "slot %d %s", k.Result.Slot, k.Cond.Operator)
		require.Equal(t, short == (k.Result.Slot == 1), k.Result.Fresh, "slot %d %s", k.Result.Slot, k.Cond.Operator)
	}
	um := get(c.Fn("encoding/json", "Unmarshal")).Summary
	var panicWrite bool
	for _, k := range um.Conditional {
		panicWrite = panicWrite || k.Cond.Path == "panic" && k.Write != nil && *k.Write == c.Arg(1)
	}
	require.True(t, panicWrite)
	require.Contains(t, um.Flows, c.Flow{From: c.Arg(0), To: c.Arg(1), How: c.HowDerived})
	var sorted bool // a re-read states the write of x's elements as their flow into x (the hunters' card)
	for _, f := range get(c.Fn("sort", "Strings")).Summary.Flows {
		sorted = sorted || f.To == c.Arg(0)
	}
	require.True(t, sorted || slices.Contains(get(c.Fn("sort", "Strings")).Summary.Writes, c.Arg(0)))
	pg := get(c.M("sync", "Pool", "Get")).Summary
	var held bool
	for _, f := range pg.Flows {
		held = held || f.From.Kind == model.PositionReceiver && f.To.Kind == model.PositionResult
	}
	require.True(t, held)
	require.Contains(t, get(c.Fn("time", "Now")).Labels, model.LabelTimeRead)
}

// The ported repairs are the ported package's own and reach a record read again from the library source only where
// its format cannot state them: btcd MsgTx.AddTxIn's old record (complete, a sourceless write of recv.TxIn) converts
// as it states and Load gives the write its inputs as Derived sources; encoding/json.Unmarshal, read again, gains the
// UnmarshalJSON callback only in Load (formCorrections); os.Exit's record states its exit and Load keeps
// it; logrus.Fatal's old record states none and Load's exitKind gives it (a hook). Every other part of a re-read record
// loads exactly as it converts.
func TestLoad_repairsOnlyPorted(t *testing.T) {
	recs, err := Records()
	require.NoError(t, err)
	p, err := Load()
	require.NoError(t, err)
	require.Len(t, p.Entries, len(recs))
	addTxIn := c.M("github.com/btcsuite/btcd/wire", "MsgTx", "AddTxIn")
	logrusFatal := c.Fn("github.com/sirupsen/logrus", "Fatal")
	field := c.Recv()
	field.Field = "TxIn"
	seen := map[c.Callee]bool{}
	for i, r := range recs {
		plain, err := record.Convert(r)
		require.NoError(t, err)
		loaded := p.Entries[i]
		seen[plain.Callee] = true
		switch plain.Callee {
		case addTxIn:
			require.False(t, reread(r))
			require.Empty(t, plain.Summary.Flows)
			require.Contains(t, loaded.Summary.Flows, c.Flow{From: c.Arg(0), To: field, How: c.HowDerived})
		case c.Fn("encoding/json", "Unmarshal"):
			require.True(t, reread(r))
			require.Empty(t, plain.Summary.Callbacks)
			require.Len(t, loaded.Summary.Callbacks, 1)
		case c.Fn("os", "Exit"):
			require.True(t, reread(r))
			require.Equal(t, model.LeaveProcessExit, plain.Exit)
			require.Equal(t, model.LeaveProcessExit, loaded.Exit)
		case logrusFatal:
			require.False(t, reread(r))
			require.Equal(t, model.LeaveInvalid, plain.Exit)
			require.Equal(t, model.LeaveHook, loaded.Exit)
		}
		if !reread(r) || plain.Summary == nil {
			continue
		}
		if _, ok := formCorrections[plain.Callee]; ok {
			continue
		}
		want := *plain.Summary
		want.Callbacks = append([]c.Callback(nil), plain.Summary.Callbacks...)
		if w, ok := callbackWhen[plain.Callee]; ok {
			for j := range want.Callbacks {
				want.Callbacks[j].When = w
			}
		}
		want.Deterministic = deterministic[plain.Callee] // the mark the record format cannot state
		if _, ok := readToEnd[plain.Callee]; ok {
			want.Complete = true // read to the end of the body: what the record states is the whole boundary
		}
		require.Equal(t, want, *loaded.Summary, "%s: a re-read record loads as it states", plain.Callee)
	}
	require.True(t, seen[addTxIn] && seen[c.Fn("encoding/json", "Unmarshal")] && seen[c.Fn("os", "Exit")] && seen[logrusFatal])
}

// When each ported callback runs is decided per rule (callbackWhen): every old record that states a callback has a
// decision, and every decision names a callee with a callback; a re-read record's callback without one converts to
// Each ("any number of times, possibly none", the hunters' card). sync.Once.Do runs f at most once before it returns.
func TestCallbackWhen_decidedPerRule(t *testing.T) {
	recs, err := Records()
	require.NoError(t, err)
	withCallbacks := map[c.Callee]bool{}
	for _, r := range recs {
		k := c.Callee{Pkg: r.Pkg, Recv: r.Recv, Name: r.Name}
		if r.Summary == nil || len(r.Summary.Callbacks) == 0 {
			continue
		}
		withCallbacks[k] = true
		if !reread(r) {
			_, ok := callbackWhen[k]
			require.True(t, ok, "%s: an old record's callback has a decision", k)
		}
	}
	for k := range callbackWhen {
		require.True(t, withCallbacks[k], "%s: a decision of a callee with no callback", k)
	}
	p, err := Load()
	require.NoError(t, err)
	for _, e := range p.Entries {
		w, ok := callbackWhen[e.Callee]
		if !ok {
			continue
		}
		for _, cb := range e.Summary.Callbacks {
			require.Equal(t, w, cb.When, e.Callee.String())
		}
	}
	require.Equal(t, c.WhenMaybe, callbackWhen[c.M("sync", "Once", "Do")])
	require.Equal(t, c.WhenEach, callbackWhen[c.Fn("sort", "Slice")])
}

// container/list's PushBackList and PushFrontList copy the values of the other list's elements into new elements
// of the receiver (src/container/list/list.go:219-235): what flows is what other points at, never the other list
// itself, and no field of the receiver is named. Control: PushBack puts its argument itself into the new element's
// Value.
func TestContainerList_pushListCopiesElementValues(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	by := map[c.Callee]*c.Summary{}
	for _, e := range p.Entries {
		by[e.Callee] = e.Summary
	}
	below := c.Arg(0)
	below.Below = true
	for _, name := range []string{"PushBackList", "PushFrontList"} {
		s := by[c.M("container/list", "List", name)]
		require.NotNil(t, s, name)
		require.Equal(t, []c.Flow{{From: below, To: c.Recv(), How: c.HowCopy}}, s.Flows, name)
	}
	pb := by[c.M("container/list", "List", "PushBack")]
	require.NotNil(t, pb)
	value := c.Res(0)
	value.Field = "Value"
	require.Contains(t, pb.Flows, c.Flow{From: c.Arg(0), To: value, How: c.HowCopy})
	require.NotContains(t, pb.Flows, c.Flow{From: below, To: value, How: c.HowCopy})
}

// A call through cosmossdk.io/core/store.KVStore (an alias of an interface literal) writes the key-value store whatever
// implements it (store/store.go:5-17 at v0.11.3): its Set and Delete rules are Contract, with the Store label, and no
// other ported rule is.
func TestInterfaceContracts(t *testing.T) {
	p, err := Load()
	require.NoError(t, err)
	var got []string
	for _, e := range p.Entries {
		if !e.Contract {
			continue
		}
		got = append(got, e.Callee.String())
		require.Equal(t, []model.LabelKind{model.LabelStore}, e.Labels, e.Callee.String())
		require.Contains(t, e.Source, "cosmossdk.io/core@v0.11.3 store/store.go:5-6", e.Callee.String())
	}
	require.ElementsMatch(t, []string{"cosmossdk.io/core/store.KVStore#Set", "cosmossdk.io/core/store.KVStore#Delete"}, got)
}
