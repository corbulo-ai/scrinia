// Package prismaschema reads a schema.prisma file: the models of a Prisma client, with the tables and columns they are kept in
// (Prisma 6, prisma-schema reference), and writes the declarations that `prisma generate` would (client.go).
package prismaschema

import (
	"regexp"
	"slices"
	"strings"
)

// Schema is what one or several schema files declare together.
type Schema struct {
	Models []*Model
	Enums  []*Enum
	// Output is where the client's generator writes it, relative to the schema's file ("": into node_modules).
	Output string
	// Provider is the database's kind (postgresql, mysql, …).
	Provider string

	byName map[string]*Model
}

// Model is a model or a view.
type Model struct {
	Name, Table string // Table: @@map, else the model's name
	View        bool
	Fields      []*Field
	Keys        []Key // of several fields
	Line        int
	Start, End  int // its bytes in its file
}

// Key is a statement that several fields together name one row (@@id, @@unique).
type Key struct {
	ID     bool
	Fields []string
}

// Field is a field of a model: a column, or the records of another model that a relation gives.
type Field struct {
	Name, Column string // Column: @map, else the field's name; "" for a relation
	Type         string // as written, without ? and []
	List, Option bool
	ID, Unique   bool
	// Relation: of a relation, the model it gives. Keys are this model's fields that hold its References; empty where the other side has them.
	Relation         string
	RelationName     string
	Keys, References []string
	Line             int
}

// Enum is an enumeration's values.
type Enum struct {
	Name   string
	Values []string
}

// Model is the model called name (nil: none).
func (s *Schema) Model(name string) *Model { return s.byName[name] }

// Field is the field called name (nil: none).
func (m *Model) Field(name string) *Field {
	if i := slices.IndexFunc(m.Fields, func(f *Field) bool { return f.Name == name }); i >= 0 {
		return m.Fields[i]
	}
	return nil
}

// Other is the field of the other model that relation f of m is the back side of (nil: none, or several).
func (s *Schema) Other(m *Model, f *Field) *Field {
	o := s.byName[f.Relation]
	if o == nil {
		return nil
	}
	var out *Field
	for _, g := range o.Fields {
		if g.Relation == m.Name && g != f && g.RelationName == f.RelationName && (len(g.Keys) > 0) != (len(f.Keys) > 0) {
			if out != nil {
				return nil
			}
			out = g
		}
	}
	return out
}

var (
	blockStart = regexp.MustCompile(`^\s*(model|view|enum|type|generator|datasource)\s+(\w+)\s*\{`)
	fieldLine  = regexp.MustCompile(`^\s*(\w+)\s+([\w.]+(?:\("[^"]*"\))?)(\[\])?(\?)?(.*)$`)
	setting    = regexp.MustCompile(`^\s*(\w+)\s*=\s*"([^"]*)"`)
	mapped     = regexp.MustCompile(`@map\(\s*(?:name:\s*)?"([^"]*)"`)
	tableName  = regexp.MustCompile(`^\s*@@map\(\s*(?:name:\s*)?"([^"]*)"`)
	relation   = regexp.MustCompile(`@relation\(([^)]*(?:\([^)]*\)[^)]*)*)\)`)
	firstText  = regexp.MustCompile(`^\s*(?:name:\s*)?"([^"]*)"`)
	nameArg    = regexp.MustCompile(`\bname:\s*"([^"]*)"`)
	fieldsKey  = regexp.MustCompile(`^\s*@@(id|unique)\(\s*(?:fields:\s*)?\[([^\]]*)\]`)
	keyOptions = regexp.MustCompile(`\([^)]*\)`) // [name(sort: Desc)]
	wordList   = regexp.MustCompile(`\w+`)
)

// Read reads the schema's files as one (a folder of .prisma files is one schema).
func Read(files ...string) *Schema {
	s := &Schema{byName: map[string]*Model{}}
	for _, text := range files {
		s.read(text)
	}
	for _, m := range s.Models {
		s.byName[m.Name] = m
	}
	for _, m := range s.Models {
		for _, f := range m.Fields {
			if s.byName[f.Type] != nil {
				f.Relation, f.Column = f.Type, ""
			}
		}
	}
	return s
}

func (s *Schema) read(text string) {
	var kind string
	var m *Model
	var e *Enum
	at := 0
	for i, line := range strings.Split(text, "\n") {
		start := at
		at += len(line) + 1
		line = uncommented(line)
		if kind == "" {
			b := blockStart.FindStringSubmatch(line)
			if b == nil {
				continue
			}
			switch kind = b[1]; kind {
			case "model", "view":
				m = &Model{Name: b[2], Table: b[2], View: kind == "view", Line: i + 1, Start: start}
				s.Models = append(s.Models, m)
			case "enum":
				e = &Enum{Name: b[2]}
				s.Enums = append(s.Enums, e)
			}
			continue
		}
		if strings.TrimSpace(line) == "}" {
			if kind == "model" || kind == "view" {
				m.End = at - 1
			}
			kind = ""
			continue
		}
		switch kind {
		case "model", "view":
			m.line(line, i+1)
		case "enum":
			if w := strings.Fields(line); len(w) > 0 && !strings.HasPrefix(w[0], "@@") {
				e.Values = append(e.Values, w[0])
			}
		case "generator":
			if p := setting.FindStringSubmatch(line); p != nil && p[1] == "output" {
				s.Output = p[2]
			}
		case "datasource":
			if p := setting.FindStringSubmatch(line); p != nil && p[1] == "provider" {
				s.Provider = p[2]
			}
		}
	}
}

// line reads a line of model m: a field, or a statement about the whole of it.
func (m *Model) line(line string, at int) {
	if t := tableName.FindStringSubmatch(line); t != nil {
		m.Table = t[1]
	}
	if k := fieldsKey.FindStringSubmatch(line); k != nil {
		m.Keys = append(m.Keys, Key{ID: k[1] == "id", Fields: wordList.FindAllString(keyOptions.ReplaceAllString(k[2], ""), -1)})
	}
	p := fieldLine.FindStringSubmatch(line)
	if p == nil {
		return
	}
	f := &Field{Name: p[1], Column: p[1], Type: p[2], List: p[3] != "", Option: p[4] != "", Line: at}
	rest := p[5]
	if c := mapped.FindStringSubmatch(rest); c != nil {
		f.Column = c[1]
	}
	f.ID, f.Unique = hasMark(rest, "@id"), hasMark(rest, "@unique")
	if r := relation.FindStringSubmatch(rest); r != nil {
		f.Keys, f.References = fieldList(r[1], "fields"), fieldList(r[1], "references")
		if n := firstText.FindStringSubmatch(r[1]); n != nil {
			f.RelationName = n[1]
		} else if n := nameArg.FindStringSubmatch(r[1]); n != nil {
			f.RelationName = n[1]
		}
	}
	m.Fields = append(m.Fields, f)
}

// uncommented is line without the comment at its end; // inside a text is none.
func uncommented(line string) string {
	in := false
	for i := 0; i+1 < len(line); i++ {
		switch {
		case line[i] == '\\' && in:
			i++
		case line[i] == '"':
			in = !in
		case !in && line[i] == '/' && line[i+1] == '/':
			return line[:i]
		}
	}
	return line
}

func hasMark(rest, mark string) bool {
	return slices.ContainsFunc(strings.Fields(rest), func(w string) bool { return w == mark || strings.HasPrefix(w, mark+"(") })
}

// fieldList are the names in list name of a relation's arguments: fields: [projectId, orgId].
func fieldList(args, name string) []string {
	i := strings.Index(args, name+":")
	if i < 0 {
		return nil
	}
	rest := args[i+len(name)+1:]
	open, end := strings.IndexByte(rest, '['), strings.IndexByte(rest, ']')
	if open < 0 || end < open {
		return nil
	}
	return wordList.FindAllString(rest[open+1:end], -1)
}
