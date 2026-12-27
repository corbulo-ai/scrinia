package lang

import (
	"bytes"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// PartCeiling is the size ceiling of one part of a unit (capacity.PartBytes).
func PartCeiling() uint64 { return uint64(capacity.Constant(capacity.PartBytes)) }

// UnitHead names a resolve unit in its publication record and in the identities of its parts.
type UnitHead struct {
	ID      string // the unit's identity: the package of every symbol it defines (model.PackageID); keys its parts
	Label   string // the unit's name in its parts' sub-unit identities and in errors
	Config  string // its build configuration
	Variant string
	Name    string // its package or module name
	Dir     string
	Lang    model.LanguageID
	// Library names the dependency version a library unit's code was imported from; nil for the
	// repository's own code.
	Library *Library
}

// Library is the dependency version a library slice's unit comes from: the ecosystem as the language names it, the
// module, the locked version and the lock's content hash the fetched source was checked against.
type Library struct {
	Ecosystem, Module, Version, Hash string
}

// UnitFile is one owned file of a unit as translate settled it.
type UnitFile struct {
	File     File              // the file as discovered: path, class, content hash
	Ord      uint32            // its ordinal in the unit: the File of its sections in the unit's parts
	Size     uint32            // bytes
	Lines    uint32            // lines
	NonBlank uint32            // lines holding anything but white space
	Dialect  string            // the dialect of its language the file's content says it is written in (Dialects), "" where the content says none
	Names    map[uint32]string // callable row of the file's Callables table → the callable's name in the unit
	LineOf   map[uint32]uint32 // callable row → its line
	Subs     []run.Result      // the file's settled (not failed) translate sub-units, in the order they settled
	Failed   []run.Result      // the file's translate sub-units that failed alone (store.FailedRows)
}

// UnitParts is the language-neutral half of publishing a resolve unit: the sections of its owned files' settled
// translate sub-units are packed into parts (sub-units of the Publish step) and its publication record is filled.
// A language starts it with NewUnitParts, adds its own rows to Record (in the order they are to be interned), and
// calls Publish once.
type UnitParts struct {
	head    UnitHead
	stamps  store.Stamps
	ceiling uint64
	rec     *store.UnitRecord
	in      *model.Interner
}

// NewUnitParts starts the publication record of the unit head names: its head is the record's first strings.
// stamps are the language's blob stamps; ceiling is the part size ceiling (PartCeiling; tests lower it).
func NewUnitParts(head UnitHead, stamps store.Stamps, ceiling uint64) *UnitParts {
	rec := &store.UnitRecord{}
	in := model.NewInterner(&rec.Strings)
	rec.Head = store.UnitHead{ImportPath: in.Intern(head.ID), Config: in.Intern(head.Config),
		Variant: in.Intern(head.Variant), Name: in.Intern(head.Name), Dir: in.Intern(head.Dir), Lang: uint16(head.Lang), Module: model.NoStr,
		Origin: model.CodeOriginRepository, Library: store.LibraryRef{Ecosystem: model.NoStr, Module: model.NoStr, Version: model.NoStr, Hash: model.NoStr}}
	if l := head.Library; l != nil {
		rec.Head.Origin = model.CodeOriginLibrary
		rec.Head.Library = store.LibraryRef{Ecosystem: in.Intern(l.Ecosystem), Module: in.Intern(l.Module), Version: in.Intern(l.Version), Hash: in.Intern(l.Hash)}
	}
	return &UnitParts{head: head, stamps: stamps, ceiling: ceiling, rec: rec, in: in}
}

// Record is the record in the making and its string interner, for the language's own rows (imports, stubs,
// generated-from); the strings they intern follow the head's and precede the rows Publish adds.
func (u *UnitParts) Record() (*store.UnitRecord, *model.Interner) { return u.rec, u.in }

// rawSection is a section of a settled sub-unit, re-keyed by its file ordinal for a part.
type rawSection struct {
	e    store.Entry
	data []byte
}

// sections returns the file and body sections of the file's settled sub-units, in order, keyed for the unit's
// parts, each in this code's layout (store.Blob.OwnSection): a sub-unit reused from an earlier run keeps the layout
// that wrote it, and the part they are copied into is stamped with this one.
func sections(f *UnitFile) ([]rawSection, error) {
	var out []rawSection
	for _, res := range f.Subs {
		b, err := store.Parse(res.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.File.Path, err)
		}
		for i, de := range b.Entries() {
			if de.Kind != store.SecFile && de.Kind != store.SecBody {
				continue
			}
			e, data, err := b.OwnSection(i)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f.File.Path, err)
			}
			e.File = f.Ord
			out = append(out, rawSection{e, data})
		}
	}
	return out, nil
}

// part is one part of a unit in the making.
type part struct {
	secs  []rawSection
	size  uint64
	files int
}

// Publish packs the unit's sections into parts — whole files in the order given, a part closing before a file
// that would take it past the ceiling, the unit fragment (unitRes's SecUnit section, unless unitRes failed) in
// part 0 — settles each part as a Publish sub-unit of ru, and returns the publication record with its files,
// callables, declarations and the non-zero coverage rows (label → count). A unit with nothing in part 0 has no
// parts.
func (u *UnitParts) Publish(ru run.Unit, files []*UnitFile, unitRes run.Result, coverage map[string]int64) (*store.UnitRecord, error) {
	parts := []*part{{}}
	if unitRes.State != run.StateFailed {
		b, err := store.Parse(unitRes.Output)
		if err != nil {
			return nil, err
		}
		if i, ok := b.First(store.SecUnit); ok {
			e, data, err := b.OwnSection(i)
			if err != nil {
				return nil, err
			}
			parts[0].secs = append(parts[0].secs, rawSection{e, data})
			parts[0].size += uint64(len(data))
		}
	}
	filePart := make([]uint32, len(files))
	for k, fw := range files {
		secs, err := sections(fw)
		if err != nil {
			return nil, err
		}
		var size uint64
		for _, s := range secs {
			size += uint64(len(s.data)) + 40
		}
		cur := parts[len(parts)-1]
		if cur.files > 0 && cur.size+size > u.ceiling {
			cur = &part{}
			parts = append(parts, cur)
		}
		cur.secs, cur.size, cur.files = append(cur.secs, secs...), cur.size+size, cur.files+1
		filePart[k] = uint32(len(parts) - 1)
	}
	if len(parts[0].secs) == 0 {
		parts = nil
	}
	for n, pt := range parts {
		if err := u.settlePart(ru, n, pt); err != nil {
			return nil, err
		}
	}
	if err := u.recordRows(files, filePart, coverage); err != nil {
		return nil, err
	}
	u.recordFailed(files)
	return u.rec, nil
}

// recordFailed fills the record's failed translate sub-units (store.FailedRows), sorted by name.
func (u *UnitParts) recordFailed(files []*UnitFile) {
	type failed struct {
		path string
		res  run.Result
	}
	var fs []failed
	for _, fw := range files {
		for _, res := range fw.Failed {
			if res.State != run.StateFailed {
				continue
			}
			fs = append(fs, failed{fw.File.Path, res})
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].res.ID.Name < fs[j].res.ID.Name })
	r, in := &u.rec.Failed, u.in
	for _, f := range fs {
		r.Name, r.Path = append(r.Name, in.Intern(f.res.ID.Name)), append(r.Path, in.Intern(f.path))
		r.Class, r.Reason = append(r.Class, f.res.Err.Class), append(r.Reason, f.res.Err.Reason)
		r.Message = append(r.Message, in.Intern(f.res.Err.Message))
	}
}

// settlePart settles part n as a Publish sub-unit (store.SettleBlob) and adds its address and key to the record.
func (u *UnitParts) settlePart(ru run.Unit, n int, pt *part) error {
	b := store.NewBuilder(store.KindBody, u.stamps)
	for _, s := range pt.secs {
		b.AddRaw(s.e, s.data)
	}
	data, err := b.Bytes()
	if err != nil {
		return err
	}
	id := run.UnitID{Step: model.StagePublish, Kind: run.UnitPart, Name: fmt.Sprintf("%s#%d [%s]", u.head.Label, n, u.head.Config)}
	ref, err := store.SettleBlob(ru, id, data)
	if err != nil {
		return fmt.Errorf("part %d of %s: %w", n, u.head.Label, err)
	}
	r := &u.rec.Parts
	r.Addr, r.Key, r.Size = append(r.Addr, ref.Addr), append(r.Key, ref.Key), append(r.Size, uint64(len(data)))
	return nil
}

// Export settles the unit's export data as a Publish sub-unit (a KindExport blob, content-addressed: an unchanged
// unit's bytes are one blob in every generation; store.SettleBlob) and names it in the record. A language calls it
// before Publish, for the units whose declarations another repository's code may name.
func (u *UnitParts) Export(ru run.Unit, data []byte) error {
	b := store.NewBuilder(store.KindExport, store.NewStamps(0))
	if err := b.Add(store.SecExport, 0, 0, &store.ExportRecord{Data: data}); err != nil {
		return err
	}
	blob, err := b.Bytes()
	if err != nil {
		return err
	}
	id := run.UnitID{Step: model.StagePublish, Kind: run.UnitPart, Name: fmt.Sprintf("%s export [%s]", u.head.Label, u.head.Config)}
	ref, err := store.SettleBlob(ru, id, blob)
	if err != nil {
		return fmt.Errorf("export data of %s: %w", u.head.Label, err)
	}
	u.rec.Export = store.ExportRef(ref)
	return nil
}

// recordRows fills the record's files, callables, declarations and coverage, each sorted as its table is.
func (u *UnitParts) recordRows(files []*UnitFile, filePart []uint32, coverage map[string]int64) error {
	type callable struct {
		name            string
		file, row, line uint32
	}
	var cs []callable
	type decl struct {
		key        model.KeyHash
		file, decl uint32
	}
	var ds []decl
	rec, in := u.rec, u.in
	for k, fw := range files {
		r := &rec.Files
		r.Path, r.Part, r.Class = append(r.Path, in.Intern(fw.File.Path)), append(r.Part, filePart[k]), append(r.Class, fw.File.Class)
		r.Size, r.Content = append(r.Size, fw.Size), append(r.Content, fw.File.Content)
		r.Lines, r.NonBlank = append(r.Lines, fw.Lines), append(r.NonBlank, fw.NonBlank)
		r.Dialect = append(r.Dialect, in.Intern(fw.Dialect))
		secs, err := sections(fw)
		if err != nil {
			return err
		}
		for _, s := range secs {
			switch s.e.Kind {
			case store.SecBody:
				cs = append(cs, callable{fw.Names[s.e.Key], fw.Ord, s.e.Key, fw.LineOf[s.e.Key]})
			case store.SecFile:
				var frag model.FileFragment
				if err := store.ViewSection(s.data, &frag); err != nil {
					return err
				}
				for d, key := range frag.Decls.Key {
					ds = append(ds, decl{key, fw.Ord, uint32(d)})
				}
			}
		}
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].name < cs[j].name })
	for _, c := range cs {
		r := &rec.Callables
		r.Name, r.File, r.Row = append(r.Name, in.Intern(c.name)), append(r.File, c.file), append(r.Row, c.row)
		r.Part, r.Line = append(r.Part, filePart[c.file]), append(r.Line, c.line)
	}
	sort.SliceStable(ds, func(i, j int) bool { return bytes.Compare(ds[i].key[:], ds[j].key[:]) < 0 })
	for _, d := range ds {
		r := &rec.Decls
		r.Key, r.File, r.Decl = append(r.Key, d.key), append(r.File, d.file), append(r.Decl, d.decl)
	}
	labels := make([]string, 0, len(coverage))
	for k := range coverage {
		labels = append(labels, k)
	}
	slices.Sort(labels)
	for _, k := range labels {
		if coverage[k] != 0 {
			rec.Coverage.Label, rec.Coverage.N = append(rec.Coverage.Label, in.Intern(k)), append(rec.Coverage.N, coverage[k])
		}
	}
	return nil
}
