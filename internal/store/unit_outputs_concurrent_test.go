package store

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// The base table's outputs read by many units at once (a run's width) are the outputs read one after another: each
// blob is opened once for all its readers, outside the table's lock, and a blob gone from the store is no
// output for every reader of it, counted once per read.
func TestBaseOutputs_concurrentReadsEqualSequential(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	outs := map[run.StageKey][]byte{}
	for i := range 64 {
		outs[run.StageKey{Stage: model.StageLink, Key: run.KeyOf([]byte(fmt.Sprint(i)))}] = bytes.Repeat([]byte{byte(i)}, 1+i<<14)
	}
	tab := NewOutputTable(d, "p", nil)
	for k, out := range outs {
		require.NoError(t, tab.Add(ctx, k.Stage, k.Key, out, nil))
	}
	manifest := AddrOf([]byte("a manifest"))
	_, err := tab.Finish(ctx, manifest)
	require.NoError(t, err)
	require.Greater(t, tab.Packs, 1, "the outputs span several packs, each shared by many readers")
	data, ok, err := d.Record(ctx, "p", manifest, UnitOutputsName)
	require.NoError(t, err)
	require.True(t, ok)
	rows, err := decodeUnitOutputs(data)
	require.NoError(t, err)
	read := func(width int) map[run.StageKey][]byte {
		base := &BaseOutputs{src: d, project: "p", rows: map[run.StageKey]unitOutput{}, open: map[Addr]*openBlob{}}
		for _, r := range rows {
			base.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
		}
		got := map[run.StageKey][]byte{}
		var mu sync.Mutex
		keys := make(chan run.StageKey)
		var wg sync.WaitGroup
		for range width {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for k := range keys {
					out, ok, err := base.Output(k.Stage, k.Key)
					require.NoError(t, err)
					require.True(t, ok)
					mu.Lock()
					got[k] = out
					mu.Unlock()
				}
			}()
		}
		for range 3 { // every key read three times: readers share each opened blob
			for k := range outs {
				keys <- k
			}
		}
		close(keys)
		wg.Wait()
		require.NoError(t, base.Close())
		return got
	}
	require.Equal(t, outs, read(1))
	require.Equal(t, read(1), read(16))
}

// openCounter is a Source that counts its opens.
type openCounter struct {
	Source
	opens atomic.Int64
}

func (o *openCounter) Open(ctx context.Context, project string, a Addr) (*Mapped, error) {
	o.opens.Add(1)
	return o.Source.Open(ctx, project, a)
}

// The base table's outputs are read one pass per pack, not one read per output: n outputs packed into k packs
// are k opens and k one-pass reads, whatever n, at width 1 and width 16, so the reads grow with the packs' bytes, never
// with the number of outputs a step asks for.
func TestBaseOutputs_onePassPerPack(t *testing.T) {
	ctx := context.Background()
	for _, n := range []int{64, 512} {
		d := leased(t, Dir{Root: t.TempDir()}, "p")
		tab := NewOutputTable(d, "p", nil)
		keys := make([]run.StageKey, n)
		for i := range n {
			keys[i] = run.StageKey{Stage: model.StagePublish, Key: run.KeyOf([]byte(fmt.Sprint(i)))}
			require.NoError(t, tab.Add(ctx, keys[i].Stage, keys[i].Key, bytes.Repeat([]byte{byte(i)}, 4<<10), nil))
		}
		manifest := AddrOf([]byte("a manifest"))
		_, err := tab.Finish(ctx, manifest)
		require.NoError(t, err)
		packs := int64(tab.Packs)
		data, ok, err := d.Record(ctx, "p", manifest, UnitOutputsName)
		require.NoError(t, err)
		require.True(t, ok)
		rows, err := decodeUnitOutputs(data)
		require.NoError(t, err)
		for _, width := range []int{1, 16} {
			src := &openCounter{Source: d}
			base := &BaseOutputs{src: src, project: "p", rows: map[run.StageKey]unitOutput{}, open: map[Addr]*openBlob{}}
			for _, r := range rows {
				base.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
			}
			next := make(chan run.StageKey)
			var wg sync.WaitGroup
			for range width {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for k := range next {
						_, ok, err := base.Output(k.Stage, k.Key)
						require.NoError(t, err)
						require.True(t, ok)
					}
				}()
			}
			for i := range keys { // out of order: the last output first
				next <- keys[len(keys)-1-i]
			}
			close(next)
			wg.Wait()
			reads, read := base.PackReads()
			require.Equal(t, packs, src.opens.Load(), "n %d width %d: one open per pack", n, width)
			require.Equal(t, packs, reads, "n %d width %d: one read per pack", n, width)
			require.Positive(t, read)
			require.NoError(t, base.Close())
		}
	}
}

// A generation's sub-unit outputs are written in packs of their own and listed apart (UnitSubOutputsName): retention
// marks them only for a repository's newest generation (Dir.mark's newest), so once a newer generation publishes, an
// older one's table keeps its units' rows alone and the sweep collects its sub-unit packs; the base read of the newest
// serves its units' and its sub-units' outputs.
func TestUnitSubOutputs_keptWhileNewest(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	unitKey, subKey := run.KeyOf([]byte("unit")), run.KeyOf([]byte("portion"))
	unitOut, subOut := bytes.Repeat([]byte("u"), 1<<10), bytes.Repeat([]byte("s"), 1<<10)
	tab := NewOutputTable(d, "p", nil)
	require.NoError(t, tab.Add(ctx, model.StagePublish, unitKey, unitOut, nil))
	require.NoError(t, tab.AddSub(ctx, model.StagePublish, subKey, subOut))
	manifest := AddrOf([]byte("a manifest"))
	rows, err := tab.Finish(ctx, manifest)
	require.NoError(t, err)
	require.Equal(t, 2, rows)
	require.Equal(t, 2, tab.Packs, "units' and sub-units' outputs never share a pack")
	require.Equal(t, 1, tab.SubPacks)

	newest, err := unitOutputBlobs(ctx, d, "p", manifest, true)
	require.NoError(t, err)
	older, err := unitOutputBlobs(ctx, d, "p", manifest, false)
	require.NoError(t, err)
	require.Len(t, newest, 2, "the newest keeps its units' pack and its sub-units' pack")
	require.Len(t, older, 1, "an older generation keeps its units' pack alone")
	subPack := newest[0]
	if subPack == older[0] {
		subPack = newest[1]
	}
	require.NotContains(t, older, subPack)

	data, ok, err := d.Record(ctx, "p", manifest, UnitSubOutputsName)
	require.NoError(t, err)
	require.True(t, ok)
	subs, err := decodeUnitOutputs(data)
	require.NoError(t, err)
	units, ok, err := d.Record(ctx, "p", manifest, UnitOutputsName)
	require.NoError(t, err)
	require.True(t, ok)
	unitRows, err := decodeUnitOutputs(units)
	require.NoError(t, err)
	base := &BaseOutputs{src: d, project: "p", rows: map[run.StageKey]unitOutput{}, open: map[Addr]*openBlob{}}
	for _, r := range append(unitRows, subs...) {
		base.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
	}
	for k, want := range map[run.Key][]byte{unitKey: unitOut, subKey: subOut} {
		got, ok, err := base.Output(model.StagePublish, k)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, want, got)
	}
	require.NoError(t, base.Close())
}
