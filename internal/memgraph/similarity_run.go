package memgraph

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/similar"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// similarityCode is the version of the code that computes the similarity record: this package's closure, the layer
// (similar) in it. It names the stored record (store.GenSimilarityName).
var similarityCode = irun.KeyOf([]byte("similarity"), reachCode[:])

// SimilarityCode is the version of the code that computes the similarity record.
func SimilarityCode() [32]byte { return similarityCode }

// SimilarityRun is the generation's similarity layer, made once
// when the generation is published, over the held generation: per build unit, through the capacity fan-out, each
// member callable — a repository callable of a source-class file whose declaration is a function or method with a
// body — is given to the layer with its declaration rows (read through the generation the graph holds, as a node's
// name and line are), its held body, its language and directory; a named type of its declaration rows that is an
// alias is resolved to its target (aliasResolver). The generation's absences are the held graph's own. The record's
// bytes do not depend on the width: the units' facts are merged in unit order.
func (gr *Graph) SimilarityRun(ctx context.Context, lim *capacity.Limits) (*model.SimilarityRecord, error) {
	nunits := gr.g.UnitCount()
	byUnit := make([][]uint32, nunits)
	for c, f := range gr.fns {
		if f == nil || gr.classOf[uint32(c)] != model.CodeClassSource {
			continue
		}
		byUnit[gr.cl.Nodes.Unit[c]] = append(byUnit[gr.cl.Nodes.Unit[c]], uint32(c))
	}
	byPath := map[string][]uint32{}
	for u, p := range gr.unitPaths {
		byPath[p] = append(byPath[p], uint32(u))
	}
	units, err := gr.similarityUnits(ctx, byUnit)
	if err != nil {
		return nil, err
	}
	facts := make([]*similar.Facts, nunits)
	res := &aliasResolver{gr: gr, ctx: ctx, byPath: byPath, seen: map[aliasKey]aliasAnswer{}} // one per run, shared by the units
	ps, err := gr.similarityPortions(byUnit, res)
	if err != nil {
		return nil, err
	}
	endCollect := gr.phase("collect")
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "similarity", units, nil,
		func(ctx context.Context, u int) (*similar.Facts, error) {
			if ps.reused(uint32(u)) {
				return nil, nil // its stored portion holds: decoded below
			}
			cs, err := gr.similarityCallables(ctx, uint32(u), byUnit[u])
			if err != nil {
				return nil, err
			}
			rr := &recordingResolver{base: res, asked: map[aliasKey]bool{}}
			f, err := similar.Collect(ctx, cs, rr)
			if err != nil {
				return nil, err
			}
			return f, ps.made(uint32(u), f, rr)
		},
		func(u int, f *similar.Facts) error {
			facts[u] = f
			return nil
		})
	endCollect()
	if err != nil {
		return nil, fmt.Errorf("memgraph: the similarity run: %w", err)
	}
	collectWork, err := ps.settleAll(facts)
	if err != nil {
		return nil, fmt.Errorf("memgraph: the similarity run: %w", err)
	}
	defer gr.phase("assemble")()
	r, work, err := similar.Assemble(len(gr.cl.Nodes.Unit), facts, gr.similarityAbsences())
	if err != nil {
		return nil, err
	}
	gr.prof.Count("steps", work+collectWork) // the run's work (the growth matrix's similarity row)
	return r, nil
}

// similarityUnits are the run's units, one per build unit, each costing what it reads (capacity.SimilarityCost): the
// stored fragments of its source-class files, for a unit holding a member candidate (byUnit), and nothing for one
// holding none (it reads nothing). The profile counts the fragment bytes, the largest unit's (the measurement behind
// capacity.SimilarityBytesPerFragmentByte) and the bytes the units are charged together.
func (gr *Graph) similarityUnits(ctx context.Context, byUnit [][]uint32) ([]capacity.Unit, error) {
	fragBytes := make([]int64, len(byUnit))
	t := &gr.g.Manifest.Files
	for r := range t.Unit {
		u := t.Unit[r]
		if int(u) >= len(byUnit) || len(byUnit[u]) == 0 || t.Class[r] != model.CodeClassSource {
			continue
		}
		// a file with no fragment (its unit did not translate it) holds no member: nothing reads it
		n, _, err := gr.g.FragmentBytes(ctx, store.FileRow{Path: t.Strings.At(t.Path[r]), Unit: u, Part: t.Part[r], Key: t.File[r]})
		if err != nil {
			return nil, fmt.Errorf("memgraph: the similarity run's cost of unit %d: %w", u, err)
		}
		fragBytes[u] += n
	}
	units := make([]capacity.Unit, len(byUnit))
	var total, largest, charged int64
	for u := range units {
		units[u] = capacity.Unit{Name: fmt.Sprintf("similarity unit %d", u), Cost: capacity.SimilarityCost(fragBytes[u])}
		total += fragBytes[u]
		largest = max(largest, fragBytes[u])
		charged += units[u].Cost
	}
	gr.prof.Count("similarity fragment bytes", total)
	gr.prof.Count("similarity largest unit fragment bytes", largest)
	gr.prof.Count("similarity units charged bytes", charged)
	return units, nil
}

// similarityCallables are unit u's member callables among nodes (its source-class callables with a held body, in node
// order), each with the fragment declaring it, read once per file.
func (gr *Graph) similarityCallables(ctx context.Context, u uint32, nodes []uint32) ([]similar.Callable, error) {
	frags := map[[2]uint32]*model.FileFragment{}
	var out []similar.Callable
	for _, c := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row, err := gr.g.Callable(ctx, u, gr.cl.Nodes.Row[c])
		if err != nil {
			return nil, fmt.Errorf("callable %d of unit %d: %w", c, u, err)
		}
		p, ok := gr.pathOf(c)
		if !ok {
			return nil, fmt.Errorf("memgraph: callable %d has no file path", c)
		}
		lang, _ := gr.languageOf(c)
		fk := [2]uint32{row.Part, row.File}
		frag, ok := frags[fk]
		if !ok {
			if frag, err = gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: u, Part: row.Part, Key: row.File}); err != nil {
				return nil, fmt.Errorf("the declarations of callable %d: %w", c, err)
			}
			frags[fk] = frag
		}
		if int(row.Row) >= len(frag.Callables.Decl) {
			return nil, fmt.Errorf("%w: callable %d names row %d of %d callables of its file", store.ErrCorrupt, c, row.Row, len(frag.Callables.Decl))
		}
		d := frag.Callables.Decl[row.Row]
		if frag.MadeByIndex(row.Row) || !similar.Member(frag, d) {
			continue
		}
		out = append(out, similar.Callable{Node: c, Unit: u, Lang: lang, Dir: path.Dir(p), Frag: frag, Decl: d, Body: gr.fns[c].b})
	}
	return out, nil
}

// similarityAbsences are the held graph's absences (absentUnits) as the layer scopes them: a unit's at its directory,
// a file's at its directory and its unit, the generation's everywhere.
func (gr *Graph) similarityAbsences() []similar.Absence {
	m := &gr.g.Manifest
	var out []similar.Absence
	for _, a := range gr.absentUnits {
		switch gr.Kinds[a.node] {
		case KindUnit:
			u := a.node - gr.unitBase
			out = append(out, similar.Absence{Unit: u, Dir: m.Strings.At(m.Units.Dir[u]), Reason: a.reason})
		case KindFile:
			r := a.node - gr.fileBase
			out = append(out, similar.Absence{Unit: m.Files.Unit[r], Dir: path.Dir(m.Files.Strings.At(m.Files.Path[r])), Reason: a.reason})
		default:
			out = append(out, similar.Absence{Unit: model.NoIndex, All: true, Reason: a.reason})
		}
	}
	return out
}

// aliasResolver resolves a named type of a declaration's tables (similar.Resolver): the declaration its symbol names
// (the stable key of its package, owner, name and ordinal, in a unit of its package), and when that declaration is an
// alias, its target. A name the generation does not declare (a type outside the repository) is no alias the graph can
// see; an alias whose target is not stated, or whose unit's declarations are absent, is a typed unknown. Its answers
// are kept per symbol identity, once per run: the fan-out's units share them under mu, and an answer two
// units look up at once is looked up twice to the same answer (a lookup reads stored declarations only).
type aliasResolver struct {
	gr     *Graph
	ctx    context.Context
	byPath map[string][]uint32
	mu     sync.Mutex
	seen   map[aliasKey]aliasAnswer
}

type aliasKey struct {
	pkg, recv, name string
	ord             uint32
}

type aliasAnswer struct {
	unit uint32 // the unit declaring the name (NoIndex: none, or its declarations are absent)
	f    *model.FileFragment
	row  model.TypeIx
	ok   bool
	why  model.Reason
}

func (r *aliasResolver) Alias(f *model.FileFragment, sym model.SymIx) (*model.FileFragment, model.TypeIx, bool, model.Reason, error) {
	k, ok := aliasKeyOf(f, sym)
	if !ok {
		return nil, 0, false, model.ReasonInvalid, nil
	}
	a, err := r.answer(k)
	if err != nil {
		return nil, 0, false, model.ReasonInvalid, err
	}
	return a.f, a.row, a.ok, a.why, nil
}

// aliasKeyOf is the identity of type symbol sym of fragment f; false for a symbol that names no type.
func aliasKeyOf(f *model.FileFragment, sym model.SymIx) (aliasKey, bool) {
	sy := &f.Syms
	if sym == model.NoSym || int(sym) >= len(sy.Kind) || sy.Kind[sym] != model.SymType {
		return aliasKey{}, false
	}
	str := func(i model.StrIx) string {
		if i == model.NoStr || int(i) >= f.Strings.Len() {
			return ""
		}
		return f.Strings.At(i)
	}
	return aliasKey{pkg: str(sy.Pkg[sym]), recv: str(sy.Recv[sym]), name: str(sy.Name[sym]), ord: sy.Ord[sym]}, true
}

// answer is the answer for identity k, looked up once per run.
func (r *aliasResolver) answer(k aliasKey) (aliasAnswer, error) {
	r.mu.Lock()
	a, ok := r.seen[k]
	r.mu.Unlock()
	if ok {
		return a, nil
	}
	a, err := r.lookup(k)
	if err != nil {
		return aliasAnswer{}, err
	}
	r.mu.Lock()
	r.seen[k] = a
	r.mu.Unlock()
	return a, nil
}

func (r *aliasResolver) lookup(k aliasKey) (aliasAnswer, error) {
	key := model.StableKey{Package: k.pkg, Name: k.name, Receiver: k.recv, Ordinal: k.ord}.Hash()
	for _, u := range r.byPath[model.PackageImportPath(k.pkg)] {
		f, d, found, err := r.gr.g.Declaration(r.ctx, u, key)
		if errors.Is(err, store.ErrAbsent) {
			return aliasAnswer{unit: u, why: absentOr(r.gr.g.LinkAbsent(u))}, nil // the unit's declarations are absent: what the name is is not known
		}
		if err != nil {
			return aliasAnswer{}, err
		}
		if !found {
			continue
		}
		ds := &f.Decls
		if ds.Kind[d] != model.DeclTypeDecl || model.TypeDeclKind(ds.Sub[d]) != model.TypeDeclAlias {
			return aliasAnswer{unit: u}, nil
		}
		if t := ds.Type[d]; t != model.NoType && int(t) < len(f.Types.Kind) {
			return aliasAnswer{unit: u, f: f, row: t, ok: true}, nil
		}
		return aliasAnswer{unit: u, why: model.ReasonMissingType}, nil // an alias whose target the rows do not state
	}
	return aliasAnswer{unit: model.NoIndex}, nil
}
