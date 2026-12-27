package langtest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// collect reads what a resolve unit stored, as a reader of the store does: each of its publication records (one
// per build unit it publishes) names its parts and callables; every file fragment, body and unit fragment is a view
// of a part's section.
func (o *Translated[R]) collect(t testing.TB, typesOut []byte, outs map[run.UnitID][]byte) {
	t.Helper()
	tb, err := store.Parse(typesOut)
	require.NoError(t, err)
	parts := map[store.Addr][]byte{}
	for id, b := range outs {
		if id.Kind == run.UnitPart {
			parts[store.AddrOf(b)] = b
		}
	}
	for i, e := range tb.Entries() {
		if e.Kind != store.SecPublish {
			continue
		}
		var rec store.UnitRecord
		require.NoError(t, tb.View(i, store.SecPublish, &rec))
		o.collectRecord(t, &rec, parts)
	}
}

// collectRecord reads the parts one publication record names.
func (o *Translated[R]) collectRecord(t testing.TB, rec *store.UnitRecord, parts map[store.Addr][]byte) {
	t.Helper()
	names := map[[2]uint32]string{}
	for k := range rec.Callables.Name {
		names[[2]uint32{rec.Callables.File[k], rec.Callables.Row[k]}] = rec.Strings.At(rec.Callables.Name[k])
	}
	for _, a := range rec.Parts.Addr {
		data, ok := parts[a]
		require.True(t, ok, "part %s was not settled", a)
		o.Parts = append(o.Parts, data)
		pb, err := store.Parse(data)
		require.NoError(t, err)
		frags := map[uint32]*model.FileFragment{}
		for j, e := range pb.Entries() {
			if e.Kind == store.SecFile {
				var f model.FileFragment
				require.NoError(t, pb.View(j, store.SecFile, &f))
				frags[e.File] = &f
			}
		}
		for j, e := range pb.Entries() {
			switch e.Kind {
			case store.SecFile:
				var f model.FileFragment
				require.NoError(t, pb.View(j, store.SecFile, &f))
				require.NoError(t, model.ValidateFile(&f))
				o.Files[f.Strings.At(f.Header.Path)] = &f
			case store.SecBody:
				var b model.Body
				require.NoError(t, pb.View(j, store.SecBody, &b))
				require.NoError(t, model.Validate(&b))
				name, ok := names[[2]uint32{e.File, e.Key}]
				require.True(t, ok, "body section %d/%d has no callable", e.File, e.Key)
				o.Bodies[name] = &b
				f, ok := frags[e.File]
				require.True(t, ok, "body %s: its file's fragment is not in the part", name)
				o.Origin[name] = BodyOrigin{Path: f.Strings.At(f.Header.Path), Start: f.Callables.BodyStart[e.Key]}
			case store.SecUnit:
				var u model.UnitFragment
				require.NoError(t, pb.View(j, store.SecUnit, &u))
				o.Units = append(o.Units, &u)
			}
		}
	}
}
