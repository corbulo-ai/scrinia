package prismaschema

import (
	"embed"
	"strings"
)

// Ext is the ending of a schema file's name.
const Ext = ".prisma"

// source is this package's own Go (codeversion.Of).
//
//go:embed *.go
var source embed.FS

// CodeSource is the package's own Go, for the version of the code that reads with it.
func CodeSource() embed.FS { return source }

var columnTypes = map[string]string{"String": "text", "Boolean": "boolean", "Int": "integer", "BigInt": "bigint", "Float": "double precision", "Decimal": "numeric",
	"DateTime": "timestamp", "Json": "jsonb", "Bytes": "bytea"}

// Statements make the table of model m, where there is none of the name: its columns with what they must meet, its references, and its keys and
// unique fields. A view states no table of its own.
func (s *Schema) Statements(m *Model) []string {
	if m.View {
		return nil
	}
	q := func(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }
	columns := func(fields []string) string {
		var out []string
		for _, n := range fields {
			f := m.Field(n)
			if f == nil || f.Column == "" {
				return ""
			}
			out = append(out, q(f.Column))
		}
		return strings.Join(out, ", ")
	}
	var parts []string
	for _, f := range m.Fields {
		if f.Relation != "" {
			continue
		}
		t := columnTypes[f.Type]
		var allowed string
		for _, e := range s.Enums {
			if e.Name == f.Type && !f.List && len(e.Values) > 0 {
				t, allowed = "text", " CHECK ("+q(f.Column)+" IN ('"+strings.Join(e.Values, "', '")+"'))"
			}
		}
		if t == "" {
			t = "text" // a composite type, one of the database's own
		}
		if f.List {
			t += "[]"
		}
		c := q(f.Column) + " " + t
		if !f.Option && !f.List {
			c += " NOT NULL"
		}
		if f.ID {
			c += " PRIMARY KEY"
		} else if f.Unique {
			c += " UNIQUE"
		}
		parts = append(parts, c+allowed)
	}
	for _, k := range m.Keys {
		if cols := columns(k.Fields); cols != "" {
			word := "UNIQUE ("
			if k.ID {
				word = "PRIMARY KEY ("
			}
			parts = append(parts, word+cols+")")
		}
	}
	for _, f := range m.Fields {
		if f.Relation == "" || len(f.Keys) == 0 {
			continue
		}
		o := s.byName[f.Relation]
		table, refs := f.Relation, f.References
		if o != nil {
			table, refs = o.Table, nil
			for _, r := range f.References {
				if of := o.Field(r); of != nil {
					refs = append(refs, of.Column)
				}
			}
		}
		cols := columns(f.Keys)
		if cols == "" || len(refs) != len(f.Keys) {
			continue
		}
		for i := range refs {
			refs[i] = q(refs[i])
		}
		parts = append(parts, "FOREIGN KEY ("+cols+") REFERENCES "+q(table)+" ("+strings.Join(refs, ", ")+")")
	}
	return []string{"CREATE TABLE IF NOT EXISTS " + q(m.Table) + " (" + strings.Join(parts, ", ") + ")"}
}
