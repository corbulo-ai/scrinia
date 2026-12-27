package store

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// GenSimilarityName is the record name of the generation's similarity layer (model.SimilarityRecord, section
// SecGenSimilarity of a KindGenSimilarity blob), stored under its manifest address after the call layer it is
// numbered by: named by the version of the code that computes it (code: similar.Code) and of the call-layer code, as
// the reach record is (GenReachName), and of the model's code (model.Sources): its keys are written from the model's
// helpers (model.TypeKeys, model.ValueOperands, the enum names), which change without the stored shape changing.
func GenSimilarityName(code [32]byte) string {
	return codeName("similarity", run.KeyOf([]byte("similarity"), code[:], callLayerCode[:], modelCode[:]))
}

// checkSimilarity reports a record whose columns disagree: one shape entry per node, per class one entry in each
// class column, spans inside their row columns, keys inside the strings, members and breaks naming nodes of the
// record; or an Absent record, no node, empty columns and one string.
func checkSimilarity(r *model.SimilarityRecord, s Stored) error {
	n := int(r.Head.Nodes)
	if r.Head.Absent != model.ReasonInvalid {
		if n != 0 || len(r.SignatureBasis)+len(r.ShapeKey)+len(r.ShapeWhy)+len(r.ClassBasis)+len(r.ClassKey)+len(r.ClassMember)+
			len(r.ClassCompl)+len(r.ClassBreak)+len(r.MemberNode)+len(r.MemberOp)+len(r.BreakKind)+len(r.BreakNode)+
			len(r.BreakUnit)+len(r.BreakReason) != 0 || s("Strings") && r.Strings.Len() != 1 {
			return corrupt("absent similarity record with facts")
		}
		return nil
	}
	if s.rows("SignatureBasis", len(r.SignatureBasis), n) || s.rows("ShapeKey", len(r.ShapeKey), n) || s.rows("ShapeWhy", len(r.ShapeWhy), n) {
		return corrupt("similarity record shape columns differ")
	}
	c := len(r.ClassBasis) // the classes' count is their first column's
	if s("ClassBasis") && (s.rows("ClassKey", len(r.ClassKey), c) || s.rows("ClassMember", len(r.ClassMember), c) ||
		s.rows("ClassCompl", len(r.ClassCompl), c) || s.rows("ClassBreak", len(r.ClassBreak), c)) {
		return corrupt("similarity record class columns differ")
	}
	if s.all("MemberOp", "MemberNode") && len(r.MemberOp) != len(r.MemberNode) {
		return corrupt("similarity record member columns differ")
	}
	b := len(r.BreakKind) // the breaks' count is their first column's
	if s("BreakKind") && (s.rows("BreakNode", len(r.BreakNode), b) || s.rows("BreakUnit", len(r.BreakUnit), b) ||
		s.rows("BreakReason", len(r.BreakReason), b)) {
		return corrupt("similarity record break columns differ")
	}
	str := func(k model.StrIx) bool { return int(k) < r.Strings.Len() }
	if s.all("ShapeKey", "SignatureBasis", "Strings") {
		for i := range r.ShapeKey {
			if keyed := r.SignatureBasis[i] == model.SignatureTyped || r.SignatureBasis[i] == model.SignatureArity; keyed != (r.ShapeKey[i] != model.NoStr) ||
				keyed && !str(r.ShapeKey[i]) || r.SignatureBasis[i] == model.SignatureInvalid {
				return corrupt("similarity record shape %d of basis %v holds key %d", i, r.SignatureBasis[i], r.ShapeKey[i])
			}
		}
	}
	if s.all("ClassBasis", "ClassKey", "ClassMember", "ClassCompl", "ClassBreak", "MemberNode", "BreakKind", "Strings") {
		for i := 0; i < c; i++ {
			m, k := r.ClassMember[i], r.ClassBreak[i]
			if uint64(m.Off)+uint64(m.N) > uint64(len(r.MemberNode)) || uint64(k.Off)+uint64(k.N) > uint64(b) || m.N < 2 || !str(r.ClassKey[i]) ||
				(r.ClassCompl[i] == model.CompletenessExact) != (k.N == 0) || r.ClassBasis[i] == model.ClassInvalid {
				return corrupt("similarity record class %d is malformed", i)
			}
		}
	}
	for i, x := range r.MemberNode {
		if int(x) >= n {
			return corrupt("similarity record member %d names node %d of %d", i, x, n)
		}
	}
	if s.all("BreakNode", "BreakKind") {
		for i, x := range r.BreakNode {
			if x != model.NoIndex && int(x) >= n || r.BreakKind[i] == model.SimilarityBreakInvalid {
				return corrupt("similarity record break %d is malformed", i)
			}
		}
	}
	return nil
}

// AbsentSimilarity is the record of a similarity run that failed alone, with why and what failed.
func AbsentSimilarity(why model.Reason, detail string) *model.SimilarityRecord {
	r := &model.SimilarityRecord{Head: model.SimilarityHead{Absent: why}}
	model.NewInterner(&r.Strings).Intern(detail)
	return r
}

// Similarity reads the generation's stored similarity layer, computed by layer code code; ok is false when the
// generation has none (the run is made at publication, after the call layer it reads). An Absent record
// (Head.Absent) is returned as stored: the run failed.
func (g *Generation) Similarity(ctx context.Context, code [32]byte) (r *model.SimilarityRecord, ok bool, err error) {
	return readRecord[model.SimilarityRecord](ctx, g, GenSimilarityName(code), KindGenSimilarity, SecGenSimilarity, "similarity")
}

// PutSimilarity stores r as the generation's similarity layer computed by layer code code; it returns the record's
// bytes.
func (g *Generation) PutSimilarity(ctx context.Context, code [32]byte, r *model.SimilarityRecord) (int, error) {
	if err := checkSimilarity(r, everyField); err != nil {
		return 0, err
	}
	ma, err := ParseAddr(g.Pointer.Manifest)
	if err != nil {
		return 0, err
	}
	b := NewBuilder(KindGenSimilarity, NewStamps(0))
	if err := b.Add(SecGenSimilarity, 0, 0, r); err != nil {
		return 0, err
	}
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	return len(data), g.src.PutRecord(ctx, g.Pointer.Project, ma, GenSimilarityName(code), data)
}
