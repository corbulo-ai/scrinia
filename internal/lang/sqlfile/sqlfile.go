// Package sqlfile is the format of SQL files (*.sql): migrations and schema files, whose statements state the
// persisted schema. It reads the file with the one SQL reader (sqlread) into the generic schema steps of the
// file's fragment (model.SchemaSteps): what a statement creates, alters or drops, in file order. Statements that
// change rows (a data migration's INSERT) state no schema; a statement the reader cannot read is a StepNotRead row
// with why, never a step left out. The file holds no key tree: its documents are empty.
//
// The migration tools' conventions are read here, where the file is: a golang-migrate "<n>_<name>.down.sql" file and
// the down part of a goose ("-- +goose Down") or dbmate ("-- migrate:down") file reverse other steps (SchemaDown),
// and the persisted-data run applies the steps of the other files in their order.
package sqlfile

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
)

// ID is the format's identity.
const ID model.LanguageID = 65

// Format is the SQL file format.
type Format struct{ lang.FormatBase }

// New returns the format.
func New() (*Format, error) {
	code, err := codeversion.OfPackages(codePackages...)
	if err != nil {
		return nil, err
	}
	return &Format{lang.NewFormatBase(ID, "sql", code)}, nil
}

// Claims reports a SQL file.
func (*Format) Claims(p string) bool { return strings.EqualFold(path.Ext(p), ".sql") }

// Read reads no key tree: a SQL file's facts are its schema steps (Schema).
func (*Format) Read(lang.File, []byte) (*lang.DataFile, error) { return &lang.DataFile{}, nil }

// Schema adds the file's schema steps to its fragment.
func (*Format) Schema(f lang.File, content []byte, b *model.FileBuilder) error {
	text := string(content)
	down := downFrom(f.Path, text)
	for i, st := range sqlread.Read(text) {
		site := model.Site{Start: uint32(st.Start), End: uint32(st.End)}
		var flags model.SchemaFlags
		if st.Start >= down {
			flags = model.SchemaDown
		}
		for _, s := range Steps(st) {
			s.Statement, s.Site, s.Flags = uint32(i), site, s.Flags|flags
			b.AddSchemaStep(s)
		}
	}
	return nil
}

// StatementSteps are the steps one statement makes (lang.StatementReader): Steps.
func (*Format) StatementSteps(st sqlread.Statement) []model.SchemaStepSpec { return Steps(st) }

// downFrom is the byte offset from which the file's statements reverse a migration: 0 for a down file, the down
// marker's offset in a goose or dbmate file, past the end otherwise.
func downFrom(p, text string) int {
	if strings.HasSuffix(strings.ToLower(path.Base(p)), ".down.sql") {
		return 0
	}
	for _, m := range []string{"-- +goose Down", "-- migrate:down"} {
		for at := 0; ; {
			i := strings.Index(text[at:], m)
			if i < 0 {
				break
			}
			i += at
			if i == 0 || text[i-1] == '\n' {
				return i
			}
			at = i + len(m)
		}
	}
	return len(text) + 1
}

// Steps are the schema steps one statement states (without its statement ordinal, site and the file's flags).
func Steps(st sqlread.Statement) []model.SchemaStepSpec {
	var out []model.SchemaStepSpec
	add := func(s model.SchemaStepSpec) { out = append(out, s) }
	switch st.Kind {
	case sqlread.KindCreateTable, sqlread.KindCreateView:
		t := st.Table
		coll := t.Name.String()
		var flags model.SchemaFlags
		if t.View {
			flags |= model.SchemaView
		}
		if t.Temporary {
			flags |= model.SchemaTemporary
		}
		if st.IfExists {
			flags |= model.SchemaIfExists
		}
		add(model.SchemaStepSpec{Kind: model.StepCreateCollection, Collection: coll, Flags: flags})
		if t.PartitionOf.Name != "" {
			add(model.SchemaStepSpec{Kind: model.StepPartitionOf, Collection: coll, To: t.PartitionOf.String()})
		}
		for _, l := range t.Like {
			add(model.SchemaStepSpec{Kind: model.StepCopyFields, Collection: coll, To: l.String()})
		}
		for _, c := range t.Columns {
			add(fieldStep(model.StepAddField, coll, c))
		}
		for _, c := range t.Constraints {
			out = append(out, constraintSteps(coll, c)...)
		}
		if t.View {
			for _, a := range st.Accesses {
				add(model.SchemaStepSpec{Kind: model.StepViewReads, Collection: coll, To: a.Table.String(), Mode: model.StoreModeRead})
			}
		}
	case sqlread.KindAlterTable:
		coll := st.AlterTable.String()
		for _, a := range st.Alter {
			out = append(out, alterSteps(coll, a)...)
		}
	case sqlread.KindDropTable, sqlread.KindDropView:
		for _, n := range st.Dropped {
			add(model.SchemaStepSpec{Kind: model.StepDropCollection, Collection: n.String(), Flags: dropFlags(st)})
		}
	case sqlread.KindCreateIndex:
		ix := st.Index
		coll := ix.Table.String()
		var cf model.ConstraintFlags
		if ix.Partial {
			cf |= model.ConstraintPartial
		}
		add(model.SchemaStepSpec{Kind: model.StepAddIndex, Collection: coll, Text: ix.Name,
			Constraint: &model.SchemaConstraintSpec{Kind: model.ConstraintKindIndex, Name: ix.Name, Fields: ix.Columns, Flags: cf, Condition: ix.Where}})
		if ix.Unique {
			add(model.SchemaStepSpec{Kind: model.StepAddConstraint, Collection: coll,
				Constraint: &model.SchemaConstraintSpec{Kind: model.ConstraintKindUnique, Name: ix.Name, Fields: ix.Columns, Flags: cf, Condition: ix.Where}})
		}
	case sqlread.KindDropIndex:
		for _, n := range st.Dropped {
			add(model.SchemaStepSpec{Kind: model.StepDropIndex, Text: n.String(), Flags: dropFlags(st)})
		}
	case sqlread.KindCreateType:
		add(model.SchemaStepSpec{Kind: model.StepDefineEnum, Collection: st.Enum.Name.String(),
			Constraint: &model.SchemaConstraintSpec{Kind: model.ConstraintKindAllowed, Values: st.Enum.Values}})
	case sqlread.KindDropType:
		for _, n := range st.Dropped {
			add(model.SchemaStepSpec{Kind: model.StepDropEnum, Collection: n.String(), Flags: dropFlags(st)})
		}
	case sqlread.KindCreateTrigger:
		tr := st.Trigger
		var flags model.SchemaFlags
		if tr.EachRow {
			flags |= model.SchemaEachRow
		}
		routine := tr.Function.String()
		if len(tr.Body) > 0 {
			routine = tr.Name // the trigger's own body is its routine
			out = append(out, routineSteps(routine, tr.Body, "")...)
		}
		var modes []string
		for _, ev := range tr.Events {
			switch ev {
			case "INSERT":
				modes = append(modes, model.StoreModeInsert.String())
			case "UPDATE":
				modes = append(modes, model.StoreModeUpdate.String())
			case "DELETE", "TRUNCATE":
				modes = append(modes, model.StoreModeDelete.String())
			}
		}
		events := strings.Join(modes, " ")
		if len(tr.Columns) > 0 {
			events += "|" + strings.Join(tr.Columns, ",")
		}
		add(model.SchemaStepSpec{Kind: model.StepCreateTrigger, Collection: tr.Table.String(), Field: tr.Name, Text: routine,
			Value: events, Flags: flags})
	case sqlread.KindDropTrigger:
		if len(st.Dropped) == 2 {
			add(model.SchemaStepSpec{Kind: model.StepDropTrigger, Collection: st.Dropped[1].String(), Field: st.Dropped[0].Name,
				Flags: dropFlags(st)})
		}
	case sqlread.KindCreateFunction:
		fn := st.Function
		if fn.Name.Name != "" {
			out = append(out, routineSteps(fn.Name.String(), fn.Body, fn.BodyGap)...)
			break
		}
		// an anonymous block (DO) runs where it is written: its body's definitions are the source's steps, and what
		// it runs that is not read (EXECUTE of built text) may define schema the steps lack
		for _, b := range fn.Body {
			out = append(out, Steps(b)...)
		}
		if fn.BodyGap != "" {
			add(model.SchemaStepSpec{Kind: model.StepNotRead, Text: "an anonymous block's body: " + fn.BodyGap})
		}
	case sqlread.KindGap:
		add(model.SchemaStepSpec{Kind: model.StepNotRead, Text: st.Gap})
	}
	if st.Kind != sqlread.KindGap && st.Gap != "" {
		// a statement read in part: what it states is stepped, and what it does not is said
		add(model.SchemaStepSpec{Kind: model.StepNotRead, Text: st.Gap})
	}
	return out
}

func dropFlags(st sqlread.Statement) model.SchemaFlags {
	var f model.SchemaFlags
	if st.IfExists {
		f |= model.SchemaIfExists
	}
	if st.Cascade {
		f |= model.SchemaCascade
	}
	return f
}

// routineSteps are a routine's definition, the accesses of its body statements, and why its body is not wholly read.
func routineSteps(routine string, body []sqlread.Statement, gap string) []model.SchemaStepSpec {
	out := []model.SchemaStepSpec{{Kind: model.StepDefineRoutine, Collection: routine}}
	var gaps []string
	if gap != "" {
		gaps = append(gaps, gap)
	}
	for _, b := range body {
		if b.Kind == sqlread.KindGap {
			gaps = append(gaps, b.Gap)
			continue
		}
		for _, a := range b.Accesses {
			mode := storeMode(a.Mode)
			out = append(out, model.SchemaStepSpec{Kind: model.StepRoutineAccess, Collection: routine, To: a.Table.String(), Mode: mode})
			seen := map[string]bool{}
			for _, u := range a.Columns {
				if u.Column == "" || seen[u.Column] {
					continue
				}
				seen[u.Column] = true
				m := model.StoreModeRead
				if u.Role == sqlread.RoleWritten {
					m = mode
				}
				out = append(out, model.SchemaStepSpec{Kind: model.StepRoutineAccess, Collection: routine, To: a.Table.String(),
					Field: u.Column, Mode: m})
			}
		}
	}
	if len(gaps) > 0 {
		out = append(out, model.SchemaStepSpec{Kind: model.StepRoutineOpen, Collection: routine, Text: strings.Join(gaps, "; ")})
	}
	return out
}

func storeMode(m sqlread.Mode) model.StoreMode {
	switch m {
	case sqlread.ModeInsert:
		return model.StoreModeInsert
	case sqlread.ModeUpdate:
		return model.StoreModeUpdate
	case sqlread.ModeDelete:
		return model.StoreModeDelete
	}
	return model.StoreModeRead
}

// fieldStep is an added (or redefined) field's step: its type, default and flags.
func fieldStep(kind model.SchemaStepKind, coll string, c sqlread.ColumnDef) model.SchemaStepSpec {
	s := model.SchemaStepSpec{Kind: kind, Collection: coll, Field: c.Name, Text: c.Type}
	if c.NotNull {
		s.Flags |= model.SchemaRequired
	}
	if c.Generated {
		s.Flags |= model.SchemaGenerated
	}
	if c.Default != nil && c.Default.Kind != sqlread.ExprNull {
		s.Value = c.Default.Source()
		if c.Default.Kind == sqlread.ExprLiteral {
			s.Flags |= model.SchemaDefaultLiteral
		}
	}
	return s
}

// checkKinds are the constraint kinds of what a check says.
var checkKinds = map[sqlread.CheckKind]model.SchemaConstraintKind{sqlread.CheckUnread: model.ConstraintKindCheck, sqlread.CheckFilled: model.ConstraintKindFilled,
	sqlread.CheckExactlyOne: model.ConstraintKindExactlyOne, sqlread.CheckAtLeastOne: model.ConstraintKindAtLeastOne,
	sqlread.CheckAtMostOne: model.ConstraintKindAtMostOne, sqlread.CheckAllOrNone: model.ConstraintKindAllOrNone, sqlread.CheckAllowed: model.ConstraintKindAllowed}

// constraintSteps are an added constraint's steps: one, or for a check one for each part that it joins with AND. They have its name, so what drops
// the constraint drops them all.
func constraintSteps(coll string, c sqlread.Constraint) []model.SchemaStepSpec {
	if c.Kind != sqlread.ConstraintCheck || len(c.Checks) == 0 {
		return []model.SchemaStepSpec{constraintStep(coll, c)}
	}
	var out []model.SchemaStepSpec
	for _, k := range c.Checks {
		cs := &model.SchemaConstraintSpec{Kind: checkKinds[k.Kind], Name: c.Name, Fields: k.Columns, Values: k.Allowed, Condition: c.Condition, Line: uint32(c.Line)}
		if len(cs.Fields) == 0 {
			cs.Fields = c.Columns
		}
		if c.NotValid {
			cs.Flags |= model.ConstraintNotValid
		}
		out = append(out, model.SchemaStepSpec{Kind: model.StepAddConstraint, Collection: coll, Constraint: cs})
	}
	return out
}

// constraintStep is an added constraint's step.
func constraintStep(coll string, c sqlread.Constraint) model.SchemaStepSpec {
	cs := &model.SchemaConstraintSpec{Name: c.Name, Fields: c.Columns, Line: uint32(c.Line)}
	switch c.Kind {
	case sqlread.ConstraintPrimaryKey:
		cs.Kind = model.ConstraintKindKey
	case sqlread.ConstraintUnique:
		cs.Kind = model.ConstraintKindUnique
	case sqlread.ConstraintForeignKey:
		cs.Kind = model.ConstraintKindReference
		cs.RefCollection, cs.RefFields = c.RefTable.String(), c.RefCols
		cs.OnDelete, cs.OnUpdate = refAction(c.OnDelete), refAction(c.OnUpdate)
	case sqlread.ConstraintCheck:
		cs.Kind = model.ConstraintKindCheck
		if c.Allowed != nil {
			cs.Kind, cs.Values = model.ConstraintKindAllowed, c.Allowed
		}
	case sqlread.ConstraintNotNull:
		return model.SchemaStepSpec{Kind: model.StepFieldRequired, Collection: coll, Field: first(c.Columns), Flags: model.SchemaRequired}
	}
	if c.Partial {
		cs.Flags |= model.ConstraintPartial
	}
	if c.Deferrable {
		cs.Flags |= model.ConstraintDeferrable
	}
	if c.NotValid {
		cs.Flags |= model.ConstraintNotValid
	}
	return model.SchemaStepSpec{Kind: model.StepAddConstraint, Collection: coll, Constraint: cs}
}

func first(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func refAction(a sqlread.Action) model.RefAction {
	switch a {
	case sqlread.ActionNoAction:
		return model.RefActionNoAction
	case sqlread.ActionRestrict:
		return model.RefActionRestrict
	case sqlread.ActionCascade:
		return model.RefActionCascade
	case sqlread.ActionSetNull:
		return model.RefActionSetNull
	case sqlread.ActionSetDefault:
		return model.RefActionSetDefault
	}
	return model.RefActionInvalid
}

// alterSteps are one ALTER TABLE action's steps.
func alterSteps(coll string, a sqlread.AlterAction) []model.SchemaStepSpec {
	var flags model.SchemaFlags
	if a.IfExists {
		flags |= model.SchemaIfExists
	}
	switch a.Kind {
	case sqlread.AlterAddColumn:
		s := fieldStep(model.StepAddField, coll, a.Column)
		s.Flags |= flags
		out := []model.SchemaStepSpec{s}
		for _, c := range a.Extra {
			out = append(out, constraintSteps(coll, c)...)
		}
		return out
	case sqlread.AlterDropColumn:
		return []model.SchemaStepSpec{{Kind: model.StepDropField, Collection: coll, Field: a.Column.Name, Flags: flags}}
	case sqlread.AlterRenameColumn:
		out := []model.SchemaStepSpec{{Kind: model.StepRenameField, Collection: coll, Field: a.Column.Name, To: a.To}}
		if a.Column.Type != "" {
			out = append(out, model.SchemaStepSpec{Kind: model.StepFieldType, Collection: coll, Field: a.To, Text: a.Column.Type})
		}
		return out
	case sqlread.AlterRenameTable:
		return []model.SchemaStepSpec{{Kind: model.StepRenameCollection, Collection: coll, To: a.To}}
	case sqlread.AlterColumnType:
		out := []model.SchemaStepSpec{{Kind: model.StepFieldType, Collection: coll, Field: a.Column.Name, Text: a.Column.Type}}
		if a.Column.NotNull {
			out = append(out, model.SchemaStepSpec{Kind: model.StepFieldRequired, Collection: coll, Field: a.Column.Name, Flags: model.SchemaRequired})
		}
		if a.Column.Default != nil {
			s := fieldStep(model.StepFieldDefault, coll, a.Column)
			out = append(out, model.SchemaStepSpec{Kind: model.StepFieldDefault, Collection: coll, Field: a.Column.Name, Value: s.Value,
				Flags: s.Flags & model.SchemaDefaultLiteral})
		}
		return out
	case sqlread.AlterSetDefault:
		s := fieldStep(model.StepFieldDefault, coll, a.Column)
		return []model.SchemaStepSpec{{Kind: model.StepFieldDefault, Collection: coll, Field: a.Column.Name, Value: s.Value,
			Flags: s.Flags & model.SchemaDefaultLiteral}}
	case sqlread.AlterDropDefault:
		return []model.SchemaStepSpec{{Kind: model.StepFieldDefault, Collection: coll, Field: a.Column.Name}}
	case sqlread.AlterSetNotNull:
		return []model.SchemaStepSpec{{Kind: model.StepFieldRequired, Collection: coll, Field: a.Column.Name, Flags: model.SchemaRequired}}
	case sqlread.AlterDropNotNull:
		return []model.SchemaStepSpec{{Kind: model.StepFieldRequired, Collection: coll, Field: a.Column.Name}}
	case sqlread.AlterAddConstraint:
		return constraintSteps(coll, a.Constraint)
	case sqlread.AlterDropConstraint:
		return []model.SchemaStepSpec{{Kind: model.StepDropConstraint, Collection: coll, Text: a.Name, Flags: flags}}
	}
	return nil
}
