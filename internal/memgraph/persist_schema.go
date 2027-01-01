package memgraph

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The persisted-data run's schema: every schema source's steps (model.FileFragment.Schema) applied in the
// sources' order to one schema of collections, fields and constraints, each keeping the steps that made and changed
// it. A down migration's steps (SchemaDown) reverse others and are not applied.

// schemaColl is one collection of the schema being applied.
type schemaColl struct {
	name    string
	flags   model.CollectionFlags
	fields  []*schemaField
	cons    []*schemaCons
	steps   []schemaStepRef
	row     uint32 // its row in the record, once emitted
	partOf  string // the collection whose partition it is ("" none)
	dropped bool
	// keyValue: a key space of the key-value store (keySpace), apart from the schema's collections
	keyValue bool
	// document: an index of the document store (index), the same
	document bool
}

// schemaField is one field of a collection.
type schemaField struct {
	name    string
	typ     string
	def     string
	flags   model.FieldFlags
	steps   []schemaStepRef
	dropped bool
	row     uint32
}

// hasDefault reports whether the field has a default: an expression, or a constant — the empty text (”) too.
func (f *schemaField) hasDefault() bool { return f.def != "" || f.flags&model.FieldDefaultLiteral != 0 }

// schemaCons is one constraint (or index) of a collection.
type schemaCons struct {
	kind     model.SchemaConstraintKind
	name     string
	fields   []string
	refColl  string
	refs     []string
	onDelete model.RefAction
	onUpdate model.RefAction
	values   []string
	flags    model.ConstraintFlags
	// condition is its text, where it is a check or a partial index; path and line are where it stands
	condition, path string
	line            uint32
}

// schemaStepRef is a step that made or changed a collection or a field.
type schemaStepRef struct {
	kind  model.SchemaStepKind
	path  string
	line  uint32
	flags model.SchemaFlags
}

// schema is the schema being applied: collections by name, enum types by name.
type schema struct {
	colls []*schemaColl
	by    map[string]*schemaColl // by lower-cased name as declared
	enums map[string][]string
	open  []schemaOpen
	// triggers by the lower-cased name of the collection they fire on; routines' accesses and why a routine's body is
	// not wholly read, by the routine's lower-cased name; views' sources, by the view's lower-cased name
	triggers map[string][]schemaTrigger
	routines map[string][]routineAccess
	open2    map[string]string
	views    map[string][]string
}

// schemaTrigger is a trigger: the routine the store runs at a collection's writes of the events named.
type schemaTrigger struct {
	name    string
	routine string
	events  []model.StoreMode
	columns []string // UPDATE OF: an update fires it only when it writes one of these
	eachRow bool
}

// routineAccess is one access of a routine's body: the collection, the field ("" the collection) and the mode.
type routineAccess struct {
	coll, field string
	mode        model.StoreMode
}

// schemaOpen is a schema statement not read.
type schemaOpen struct {
	path string
	line uint32
	why  string
}

func newSchema() *schema {
	return &schema{by: map[string]*schemaColl{}, enums: map[string][]string{}, triggers: map[string][]schemaTrigger{},
		routines: map[string][]routineAccess{}, open2: map[string]string{}, views: map[string][]string{}}
}

// coll is the live (or dropped) collection named n: by its name as written, then, where exactly one of the two names
// is qualified, by its unqualified name when one declared collection has it (a statement naming "public.runs" of a
// "runs" table, or "runs" of a "public.runs" one). Two qualifiers that differ name different collections
// ("audit.runs" is never "public.runs"): nil, so the statement's is undeclared. A collection only statements name
// (undeclared, a key space) is found by its name as written alone: which declared one an unqualified name means
// does not depend on the order statements are read in.
func (s *schema) coll(n string) *schemaColl {
	k := strings.ToLower(n)
	if c, ok := s.by[k]; ok {
		return c
	}
	split := func(name string) (qual, base string) {
		if i := strings.LastIndexByte(name, '.'); i >= 0 {
			return name[:i], name[i+1:]
		}
		return "", name
	}
	qual, base := split(k)
	var found *schemaColl
	for _, c := range s.colls {
		if c.flags&model.CollectionUndeclared != 0 {
			continue
		}
		cq, cb := split(strings.ToLower(c.name))
		if cb != base || qual != "" && cq != "" && cq != qual {
			continue
		}
		if found != nil {
			return nil // two collections share the name in different schemas: the statement's is not decided
		}
		found = c
	}
	return found
}

// field is the live field named n of c, or the last dropped one.
func (c *schemaColl) field(n string) *schemaField {
	var dropped *schemaField
	for _, f := range c.fields {
		if strings.EqualFold(f.name, n) {
			if !f.dropped {
				return f
			}
			dropped = f
		}
	}
	return dropped
}

// liveFields are c's live fields in declaration order.
func (c *schemaColl) liveFields() []*schemaField {
	var out []*schemaField
	for _, f := range c.fields {
		if !f.dropped {
			out = append(out, f)
		}
	}
	return out
}

// create returns a collection named n, made (or remade when it was dropped) by a step.
func (s *schema) create(n string) *schemaColl {
	if c := s.by[strings.ToLower(n)]; c != nil {
		if c.dropped {
			c.dropped, c.flags = false, c.flags&^model.CollectionDropped
			for _, f := range c.fields {
				f.dropped = true
				f.flags |= model.FieldDropped
			}
			c.cons = nil
		}
		return c
	}
	c := &schemaColl{name: n}
	s.colls = append(s.colls, c)
	s.by[strings.ToLower(n)] = c
	return c
}

// undeclared is the collection named n, made with CollectionUndeclared when no schema source declares it.
func (s *schema) undeclared(n string) *schemaColl {
	if c := s.coll(n); c != nil {
		return c
	}
	c := s.create(n)
	c.flags |= model.CollectionUndeclared
	return c
}

// keySpace is the key space named n of the key-value store, made when first met: no schema source declares it,
// and it is never the relational collection of the same name.
func (s *schema) keySpace(n string) *schemaColl {
	k := "\x00kv " + strings.ToLower(n)
	if c := s.by[k]; c != nil {
		return c
	}
	c := &schemaColl{name: n, flags: model.CollectionUndeclared, keyValue: true}
	s.colls = append(s.colls, c)
	s.by[k] = c
	return c
}

// index is the index named n of the document store, made when first met: no schema source declares it, and it is never the
// relational collection or the key space of the same name.
func (s *schema) index(n string) *schemaColl {
	k := "\x00doc " + n
	if c := s.by[k]; c != nil {
		return c
	}
	c := &schemaColl{name: n, flags: model.CollectionUndeclared, document: true}
	s.colls = append(s.colls, c)
	s.by[k] = c
	return c
}

// undeclaredField is c's field named n, made with FieldUndeclared when the schema has no such field; nil for no
// name (a use that names no field: the access's own row stands for it).
func (c *schemaColl) undeclaredField(n string) *schemaField {
	if n == "" {
		return nil
	}
	if f := c.field(n); f != nil {
		return f
	}
	f := &schemaField{name: n, flags: model.FieldUndeclared}
	c.fields = append(c.fields, f)
	return f
}

// schemaSource is one file holding schema steps.
type schemaSource struct {
	path string
	frag *model.FileFragment
	line uint32 // the line of every step (a statement the code runs, at its call); 0: each step's own
}

// digits are the bytes a version number is written with.
const digits = "0123456789"

// migrationOrder orders schema sources as the migration tools apply them: by directory, then by the version a file
// name starts with (golang-migrate's "000012_x.up.sql", goose's "20240101120000_x.sql", Flyway's "V3__x.sql"), as a
// number, then by name; a file whose name states no version comes after the versioned files of its directory.
func migrationOrder(srcs []schemaSource) {
	version := func(p string) (uint64, bool) {
		b := path.Base(p)
		b = strings.TrimLeft(b, "Vv")
		i := 0
		for i < len(b) && strings.IndexByte(digits, b[i]) >= 0 {
			i++
		}
		if i == 0 {
			return 0, false
		}
		v, err := strconv.ParseUint(b[:i], 10, 64)
		return v, err == nil
	}
	sort.SliceStable(srcs, func(i, j int) bool {
		a, b := srcs[i].path, srcs[j].path
		if da, db := path.Dir(a), path.Dir(b); da != db {
			return da < db
		}
		va, oka := version(a)
		vb, okb := version(b)
		if oka != okb {
			return oka
		}
		if oka && va != vb {
			return va < vb
		}
		return a < b
	})
}

// schemaSources are the generation's files of formats that state schema (langs), with their fragments.
func (gr *Graph) schemaSources(ctx context.Context, langs map[model.LanguageID]bool) ([]schemaSource, error) {
	t := &gr.g.Manifest.Files
	var out []schemaSource
	for i := range t.Path {
		if !langs[t.Lang[i]] || t.Unit[i] == model.NoIndex || t.Skip[i] != model.SkipIndexed {
			continue
		}
		p := t.Strings.At(t.Path[i])
		frag, err := gr.g.Fragment(ctx, store.FileRow{Path: p, Unit: t.Unit[i], Part: t.Part[i], Key: t.File[i]})
		if err != nil {
			return nil, fmt.Errorf("memgraph: the schema of %s: %w", p, err)
		}
		if len(frag.Schema.Kind) > 0 {
			out = append(out, schemaSource{path: p, frag: frag})
		}
	}
	migrationOrder(out)
	return out, nil
}

// apply applies one source's steps.
func (s *schema) apply(src schemaSource) error {
	f := src.frag
	t := &f.Schema
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return f.Strings.At(x)
	}
	names := func(sp model.Span) []string {
		out := make([]string, sp.N)
		for i := range out {
			out[i] = f.Strings.At(f.SchemaNames[sp.Off+uint32(i)])
		}
		return out
	}
	for i, k := range t.Kind {
		flags := t.Flags[i]
		if flags&model.SchemaDown != 0 {
			continue
		}
		line := src.line
		if line == 0 {
			line = lineOf(f.LineStarts, t.Site[i].Start)
		}
		ref := schemaStepRef{kind: k, path: src.path, line: line, flags: flags}
		cn, fn, to := str(t.Collection[i]), str(t.Field[i]), str(t.To[i])
		var cons *schemaCons
		if ci := t.Constraint[i]; ci != model.NoIndex {
			ct := &f.SchemaConstraints
			if int(ci) >= len(ct.Kind) {
				return fmt.Errorf("memgraph: %s: schema step %d names constraint %d of %d", src.path, i, ci, len(ct.Kind))
			}
			cons = &schemaCons{kind: ct.Kind[ci], name: str(ct.Name[ci]), fields: names(ct.Fields[ci]),
				refColl: str(ct.RefCollection[ci]), refs: names(ct.RefFields[ci]), onDelete: ct.OnDelete[ci],
				onUpdate: ct.OnUpdate[ci], values: names(ct.Values[ci]), flags: ct.Flags[ci],
				condition: str(ct.Condition[ci]), path: src.path, line: line + ct.Line[ci]}
		}
		c := s.coll(cn)
		switch k {
		case model.StepCreateCollection:
			if cn == "" {
				return fmt.Errorf("memgraph: %s: schema step %d creates a collection with no name", src.path, i)
			}
			if c != nil && !c.dropped && flags&model.SchemaIfExists != 0 {
				continue
			}
			c = s.create(cn)
			c.flags &^= model.CollectionUndeclared
			if flags&model.SchemaView != 0 {
				c.flags |= model.CollectionView
			}
			if flags&model.SchemaTemporary != 0 {
				c.flags |= model.CollectionTemporary
			}
			c.steps = append(c.steps, ref)
		case model.StepDropCollection:
			if c == nil || c.dropped {
				continue
			}
			c.dropped = true
			c.flags |= model.CollectionDropped
			c.steps = append(c.steps, ref)
		case model.StepRenameCollection:
			if c == nil {
				continue
			}
			delete(s.by, strings.ToLower(c.name))
			c.name = to
			s.by[strings.ToLower(to)] = c
			c.steps = append(c.steps, ref)
		case model.StepCopyFields, model.StepPartitionOf:
			from := s.coll(to)
			if c == nil || from == nil {
				continue
			}
			for _, ff := range from.liveFields() {
				if c.field(ff.name) == nil || c.field(ff.name).dropped {
					c.fields = append(c.fields, &schemaField{name: ff.name, typ: ff.typ, def: ff.def,
						flags: ff.flags &^ model.FieldDropped, steps: []schemaStepRef{ref}})
				}
			}
			if k == model.StepPartitionOf {
				c.partOf = from.name
			}
			c.steps = append(c.steps, ref)
		case model.StepAddField:
			if fn == "" {
				return fmt.Errorf("memgraph: %s: schema step %d adds a field with no name to %s", src.path, i, cn)
			}
			if c == nil {
				continue
			}
			if old := c.field(fn); old != nil && !old.dropped {
				if flags&model.SchemaIfExists != 0 {
					continue
				}
				old.dropped, old.flags = true, old.flags|model.FieldDropped // redefined: the new definition replaces it
			}
			nf := &schemaField{name: fn, typ: str(t.Text[i]), def: str(t.Value[i]), steps: []schemaStepRef{ref}}
			if flags&model.SchemaRequired != 0 {
				nf.flags |= model.FieldRequired
			}
			if flags&model.SchemaGenerated != 0 {
				nf.flags |= model.FieldGenerated
			}
			if flags&model.SchemaDefaultLiteral != 0 {
				nf.flags |= model.FieldDefaultLiteral
			}
			c.fields = append(c.fields, nf)
		case model.StepDropField:
			if fd := liveField(c, fn, ref); fd != nil {
				fd.dropped, fd.flags = true, fd.flags|model.FieldDropped
			}
		case model.StepRenameField:
			if fd := liveField(c, fn, ref); fd != nil {
				for _, cs := range c.cons {
					renameIn(cs.fields, fd.name, to)
				}
				for _, oc := range s.colls {
					for _, cs := range oc.cons {
						if s.coll(cs.refColl) == c {
							renameIn(cs.refs, fd.name, to)
						}
					}
				}
				fd.name = to
			}
		case model.StepFieldType:
			if fd := liveField(c, fn, ref); fd != nil {
				fd.typ = str(t.Text[i])
			}
		case model.StepFieldDefault:
			if fd := liveField(c, fn, ref); fd != nil {
				fd.def = str(t.Value[i])
				fd.flags &^= model.FieldDefaultLiteral
				if flags&model.SchemaDefaultLiteral != 0 {
					fd.flags |= model.FieldDefaultLiteral
				}
			}
		case model.StepFieldRequired:
			if fd := liveField(c, fn, ref); fd != nil {
				fd.flags &^= model.FieldRequired
				if flags&model.SchemaRequired != 0 {
					fd.flags |= model.FieldRequired
				}
			}
		case model.StepAddConstraint, model.StepAddIndex:
			if c == nil || cons == nil {
				continue
			}
			c.cons = append(c.cons, cons)
			if cons.kind == model.ConstraintKindKey {
				for _, n := range cons.fields {
					if fd := c.field(n); fd != nil && !fd.dropped {
						fd.flags |= model.FieldRequired
					}
				}
			}
			c.steps = append(c.steps, ref)
		case model.StepDropConstraint:
			if c == nil {
				continue
			}
			c.cons = dropNamed(c.cons, str(t.Text[i]), func(cs *schemaCons) bool { return cs.kind != model.ConstraintKindIndex })
			c.steps = append(c.steps, ref)
		case model.StepDropIndex:
			name := str(t.Text[i])
			if j := strings.LastIndexByte(name, '.'); j >= 0 {
				name = name[j+1:]
			}
			for _, oc := range s.colls {
				oc.cons = dropNamed(oc.cons, name, func(*schemaCons) bool { return true })
			}
		case model.StepDefineEnum:
			if cons != nil {
				s.enums[strings.ToLower(cn)] = cons.values
			}
		case model.StepDropEnum:
			delete(s.enums, strings.ToLower(cn))
		case model.StepNotRead:
			s.open = append(s.open, schemaOpen{path: src.path, line: line, why: str(t.Text[i])})
		case model.StepCreateTrigger:
			tr := schemaTrigger{name: fn, routine: strings.ToLower(str(t.Text[i])), eachRow: flags&model.SchemaEachRow != 0}
			evs, cols, _ := strings.Cut(str(t.Value[i]), "|")
			if cols != "" {
				tr.columns = strings.Split(cols, ",")
			}
			for _, ev := range strings.Fields(evs) {
				m, ok := storeModeNamed(ev)
				if !ok {
					return fmt.Errorf("memgraph: %s: schema step %d names write mode %q", src.path, i, ev)
				}
				tr.events = append(tr.events, m)
			}
			k := strings.ToLower(cn)
			s.triggers[k] = append(dropTrigger(s.triggers[k], fn), tr)
		case model.StepDropTrigger:
			k := strings.ToLower(cn)
			s.triggers[k] = dropTrigger(s.triggers[k], fn)
		case model.StepDefineRoutine:
			delete(s.routines, strings.ToLower(cn)) // its accesses are the rows that follow
			delete(s.open2, strings.ToLower(cn))
		case model.StepRoutineAccess:
			s.routines[strings.ToLower(cn)] = append(s.routines[strings.ToLower(cn)], routineAccess{coll: to, field: fn, mode: t.Mode[i]})
		case model.StepRoutineOpen:
			s.open2[strings.ToLower(cn)] = str(t.Text[i])
		case model.StepViewReads:
			s.views[strings.ToLower(cn)] = append(s.views[strings.ToLower(cn)], to)
		default:
			return fmt.Errorf("memgraph: %s: schema step %d of kind %s is not applied", src.path, i, k)
		}
	}
	return nil
}

// liveField is collection c's live field named n with step ref recorded on it; nil when c or the field is not there
// (a step of a collection or field the schema does not have changes nothing).
func liveField(c *schemaColl, n string, ref schemaStepRef) *schemaField {
	if c == nil {
		return nil
	}
	fd := c.field(n)
	if fd == nil || fd.dropped {
		return nil
	}
	fd.steps = append(fd.steps, ref)
	return fd
}

// storeModeNamed is the store mode named n (model.StoreMode's String).
func storeModeNamed(n string) (model.StoreMode, bool) {
	for _, m := range model.StoreModeValues() {
		if m.String() == n {
			return m, true
		}
	}
	return model.StoreModeInvalid, false
}

// dropTrigger removes the trigger named name.
func dropTrigger(ts []schemaTrigger, name string) []schemaTrigger {
	out := ts[:0]
	for _, t := range ts {
		if !strings.EqualFold(t.name, name) {
			out = append(out, t)
		}
	}
	return out
}

func renameIn(names []string, from, to string) {
	for i, n := range names {
		if strings.EqualFold(n, from) {
			names[i] = to
		}
	}
}

// dropNamed removes the constraints named name that keep says may be dropped this way.
func dropNamed(cs []*schemaCons, name string, may func(*schemaCons) bool) []*schemaCons {
	out := cs[:0]
	for _, c := range cs {
		if strings.EqualFold(c.name, name) && name != "" && may(c) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// lineOf is the 1-based line of byte offset off, by a file's line starts.
func lineOf(starts []uint32, off uint32) uint32 {
	return uint32(sort.Search(len(starts), func(i int) bool { return starts[i] > off }))
}
