// Package gql is the agent interface to the code graph: a GraphQL document, validated
// against the schema, each field compiled to one engine construct over the one way in (query.Reader), answered as
// text or as a GraphQL JSON response. A resolver chooses the construct and fills its predicates; it never filters or
// classifies rows itself: a filter is a predicate or an answer operation, a classification a group
// or a cohort.
package gql

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/withheld"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
)

//go:embed schema.graphql
var schemaText string

//go:embed written.graphql
var writtenText string

// SchemaText is the schema agents read (GET …/graph/schema).
func SchemaText() string { return schemaText }

// WrittenSchemaText is what Config.Written adds to it: Query.written and its types.
func WrittenSchemaText() string { return writtenText }

var loadSchema = sync.OnceValues(func() (*ast.Schema, error) {
	return gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: schemaText})
})

var loadWrittenSchema = sync.OnceValues(func() (*ast.Schema, error) {
	return gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: schemaText},
		&ast.Source{Name: "written.graphql", Input: writtenText})
})

// Format is how an answer is written.
type Format int

// The formats.
const (
	Text Format = iota // the default: ids, totals and gaps first, a source line on every row
	JSON               // the GraphQL response {data, errors}
)

// ErrInvalid means the document did not parse or validate, or that one of its variables has no value; the answer holds the validator's messages.
var ErrInvalid = errors.New("the query document is invalid")

// ErrUnparsed is the ErrInvalid of a document that is no GraphQL: it did not parse.
var ErrUnparsed = fmt.Errorf("%w: it does not parse", ErrInvalid)

// Config is one document's generation and session. The generation is a pinned one (Pin); inside the module, a
// reader over a held fixture may stand for it (Reader). Exactly one of them is set.
type Config struct {
	Pin      *held.Pin    // the pinned generation the document reads
	Reader   query.Reader // module-internal: the one way in over a generation held without a pin (tests)
	Session  *Session
	Module   string // a module path prefix left out of the names shown ("github.com/x/y/")
	Checkout string // the repository checkout source lines are read from; "" shows none
	// Bound is the document's time bound, from the moment Run starts. A list whose rows are being answered when it is
	// reached holds the rows that are whole, is not complete, and has an error (code "stopped") that names the row the rest
	// follow after; any other field still unanswered is null with such an error. The fields answered before it are returned,
	// and of several fields of the document none takes the time of all (stopped.go). 0: no bound of the document's own (the caller's context still ends it, as a fault).
	Bound time.Duration
	// AnswerBytes is the most bytes the document's answer may hold as it is built (estimated per object and field,
	// exec.go heldBytes): a list page reached past it ends at the rows answered (at least one), with an error naming
	// its path and the row the rest follow after (code "page_ended"), so an answer stops near the bound instead of
	// growing with what it lists (a page of calls listing every dispatch candidate answered 1.2 GB), and no field is
	// nulled for it: the next document reads the rest with rows(after:), the list's answer held for it. The schema's own
	// description has no pages: a document whose __schema and __type together pass the bound is refused them. 0: no bound.
	AnswerBytes int64
	// CallRoles is the readers' role table Op.callRoles and ops(callRole:) read (NewCallRoleTable over
	// detect.CallRoles); nil: those fields are refused, saying so.
	CallRoles *CallRoleTable
	// Stats, when set, is filled as the document runs: its operation's name and root fields once it validated, the
	// rows its answer lists and the fields it answered with an error. It is what a caller records of the document
	// beside its answer.
	Stats *Stats
	// Held are the answers earlier documents on the same generation left (HeldAnswers): a page of a list takes the
	// list's answer from it instead of making it again, and leaves it when rows follow the page. nil: every document
	// makes its own answers.
	Held HeldAnswers
	// Written adds Query.written, a query in the reader's own notation. It is for our own tools and is left unset
	// where a customer's or an agent's document is answered: there the field does not exist, since what such a query
	// costs is not bounded by the schema's shape.
	Written bool
	// Hints adds to the answer what the asker can change in the document to be told more (hints.go): in Text as lines after it, in JSON
	// under extensions.hints.
	Hints bool
	// RefuseAbsent refuses a question about a language or a directory that this graph does not have, with what it has (not_here.go). Its
	// answer is else an empty list that is complete, and reads as code that has nothing of what was asked. It is for documents that
	// somebody wrote for this repository. One that is asked of every repository, whatever it has, is answered with the empty list.
	RefuseAbsent bool
	// Request is what a client sent beside the document: the operation it asks and its variables' values. nil: the document holds one operation and
	// is sent without values.
	Request *Request
}

// Stats is what one document asked and answered (Config.Stats).
type Stats struct {
	Operation   string   // the operation's name; "" for an anonymous one or a document that did not validate
	Fields      []string // the root fields the operation selects, in document order (an alias stands for its field)
	Rows        int      // rows of every list the answer holds, nested lists included
	FieldErrors int      // fields answered null with an error (refused, stopped at the time bound, too large)
}

// reader is the one way in the configuration names.
func (c Config) reader() (query.Reader, error) {
	switch {
	case c.Pin != nil && c.Reader != nil:
		return nil, errors.New("gql: a configuration names a pin or a reader, not both")
	case c.Pin != nil:
		return c.Pin.Internal().Reader, nil
	case c.Reader != nil:
		return c.Reader, nil
	}
	return nil, errors.New("gql: a configuration names the pinned generation it reads")
}

// Engine answers one document.
type Engine struct {
	// unreadRouteFiles are the files whose routes no rule reads (unreadRoutes), found at the first ask; nil before it
	unreadRouteFiles []string
	// checksUnread is what unreadChecks found; nil before the first list of routes
	checksUnread map[string][]string
	cfg          Config
	schema       *ast.Schema
	rn           *runner
	sess         *Session
	format       Format
	src          map[string][]string
	views        map[string]view
	starters     *functionStarters          // startersByFunction
	typeMembers  map[string]map[string]bool // membersOf, by the type
	callsByName  map[string][]*query.Node   // openCallsOf, by the name called and whether test code is read
	comingTo     map[string][]string        // calledBack, by what is asked: the functions that come to it
	parent       int                        // rows shown by the top list being executed: nested lists share a budget across them
}

// view is what a text answer shows of a list: its first row shown and how many, and the key it was grouped by with how many groups there are,
// 0 where it was grouped more than once: the text then can't tell which of them it shows.
type view struct {
	start, shown int
	groupBy      string
	groups       int
	gonePast     bool // then was asked with intoPassed: false
}

// Run answers the document. A document that does not validate answers the validator's messages and ErrInvalid; a
// refusal of one field, a field stopped at the document's time bound (Config.Bound) and a field the generation's
// stored facts leave unanswerable are answered beside the data (errors.go); any other error is returned (a fault).
func Run(ctx context.Context, cfg Config, document string, f Format) (string, error) {
	rd, err := cfg.reader()
	if err != nil {
		return "", err
	}
	if cfg.Session == nil {
		return "", errors.New("gql: a configuration names its session (OpenSession)")
	}
	if cfg.Bound < 0 {
		return "", fmt.Errorf("gql: a time bound of %s: a bound is positive, or 0 for none", cfg.Bound)
	}
	if cfg.AnswerBytes < 0 {
		return "", fmt.Errorf("gql: an answer bound of %d bytes: a bound is positive, or 0 for none", cfg.AnswerBytes)
	}
	load := loadSchema
	if cfg.Written {
		load = loadWrittenSchema
	}
	schema, err := load()
	if err != nil {
		return "", fmt.Errorf("gql: the schema: %w", err)
	}
	doc, errs := LoadRequest(schema, document, cfg.Request)
	if len(errs) > 0 {
		return invalid(schema, document, errs, f)
	}
	e := &Engine{cfg: cfg, schema: schema, rn: newRunner(rd, cfg.Held), sess: cfg.Session, format: f,
		src: map[string][]string{}, views: map[string]view{}}
	out, err := e.run(ctx, doc.Operations[0], f)
	// the answers are left once the document is written: it reads none of them after. A document that panicked
	// leaves none, since what it was building on them may be half built.
	e.rn.leave()
	return out, err
}

// invalid is the answer of a document that did not load: the validator's messages, and ErrInvalid or ErrUnparsed.
func invalid(schema *ast.Schema, document string, errs gqlerror.List, f Format) (string, error) {
	msgs := make([]gqlError, len(errs))
	for i, e := range errs {
		msgs[i] = gqlError{Message: e.Message + hint(schema, e.Message)}
		if len(e.Locations) > 0 {
			msgs[i].Message += fmt.Sprintf(" (at line %d, column %d)", e.Locations[0].Line, e.Locations[0].Column)
		}
	}
	s, err := writeErrors(msgs, f)
	if err != nil {
		return "", err
	}
	if _, err := parser.ParseQuery(&ast.Source{Input: document}); err != nil {
		return s, ErrUnparsed
	}
	return s, ErrInvalid
}

// run answers the document's one operation.
func (e *Engine) run(ctx context.Context, op *ast.OperationDefinition, f Format) (string, error) {
	cfg := e.cfg
	x := &executor{e: e, caller: ctx, bound: cfg.Bound, limit: cfg.AnswerBytes}
	if cfg.Bound > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Bound)
		defer cancel()
	}
	if cfg.Stats != nil {
		cfg.Stats.Operation = op.Name
		for _, f := range e.selection(op.SelectionSet, nil) {
			cfg.Stats.Fields = append(cfg.Stats.Fields, f.Name)
		}
		defer func() { cfg.Stats.Rows, cfg.Stats.FieldErrors = x.rows, len(x.errs) }()
	}
	res, err := x.object(ctx, op.SelectionSet, e.schema.Query, e.root(), nil, false)
	if err != nil {
		return "", err
	}
	if err := e.sess.Save(); err != nil {
		return "", err
	}
	var told []string
	if cfg.Hints {
		if told, err = e.hints(ctx, op, res); err != nil {
			return "", err
		}
	}
	if f == JSON {
		return writeJSON(res, x.errs, told)
	}
	text := e.writeText(op, res, x.errs)
	for _, h := range told {
		text += "\nhint: " + h
	}
	return text, nil
}

// selection is the fields of ss and, in text, those every answer of def's type shows (a list's id, total,
// completeness and gaps; a row's place and source line), whether the document names them, leaves them out or neither:
// without them a text would say of a complete list that it is not.
func (e *Engine) selection(ss ast.SelectionSet, def *ast.Definition) []*ast.Field {
	fs := Fields(ss)
	if e.format != Text || def == nil {
		return fs
	}
	spec, ok := textDefaults[def.Name]
	if !ok && strings.HasSuffix(def.Name, "List") {
		spec, ok = pageDefaults, true
	}
	if !ok {
		return fs
	}
	have := map[string]*ast.Field{}
	for _, f := range fs {
		have[f.Alias] = f
	}
	for _, d := range e.defaultFields(spec, def) {
		if _, ok := have[d.Name]; !ok {
			fs = append(fs, d)
		}
	}
	return fs
}

const pageDefaults = "answer total places complete gaps { kind reason at place read }"

var textDefaults = map[string]string{
	"Op":         "place way { number of } op open source",
	"Function":   "name place source",
	"Condition":  "place kind when source",
	"Origin":     "kind inputs at { place op source }",
	"InputReach": "returned written op { place op source } from { place source } passedIn { read { place source } callers { name } }",
	"Route":      "method path place handler { name place }",
	"Field":      "name place",
	"File":       "path class",
	"Group":      "key count answer",
	"Cohort":     "key count answer",
	"Verdict":    "answer result witness gaps { kind reason at place read }",
	// an ambiguous name answers its candidates, whether or not the agent selected them
	"FunctionResult": "candidates { name place source } nearest",
}

// defaultFields builds the fields of spec ("a b { c d }") as selections on def. A field def does not declare is not
// one of its defaults: pageDefaults is the spec of every type named …List, and a list that is no page (PathStepList:
// total and rows only) declares part of it. Each spec of textDefaults names only fields its type declares
// (TestTextDefaults_nameDeclaredFields).
func (e *Engine) defaultFields(spec string, def *ast.Definition) []*ast.Field {
	toks := strings.Fields(strings.NewReplacer("{", " { ", "}", " } ").Replace(spec))
	var parse func(def *ast.Definition) ast.SelectionSet
	i := 0
	skipBlock := func() {
		for depth := 0; i < len(toks); i++ {
			switch toks[i] {
			case "{":
				depth++
			case "}":
				depth--
			}
			if depth == 0 {
				i++
				return
			}
		}
	}
	parse = func(def *ast.Definition) ast.SelectionSet {
		var ss ast.SelectionSet
		for i < len(toks) && toks[i] != "}" {
			name := toks[i]
			i++
			fd := def.Fields.ForName(name)
			if fd == nil {
				if i < len(toks) && toks[i] == "{" {
					skipBlock()
				}
				continue
			}
			f := &ast.Field{Name: name, Alias: name, Definition: fd}
			if i < len(toks) && toks[i] == "{" {
				i++
				f.SelectionSet = parse(e.schema.Types[fd.Type.Name()])
				i++ // the closing brace
			}
			ss = append(ss, f)
		}
		return ss
	}
	ss := parse(def)
	out := make([]*ast.Field, len(ss))
	for k, s := range ss {
		out[k] = s.(*ast.Field)
	}
	return out
}

// source is the trimmed source line at file:line of the checkout, or "" when none is read. A line of an environment file is not shown: its
// values are not stored.
func (e *Engine) source(file string, line uint32) string {
	if e.cfg.Checkout == "" || file == "" || line == 0 || withheld.EnvironmentFile(file) {
		return ""
	}
	lines, ok := e.src[file]
	if !ok {
		b, err := os.ReadFile(filepath.Join(e.cfg.Checkout, filepath.FromSlash(file)))
		if err == nil {
			lines = strings.Split(string(b), "\n")
		}
		e.src[file] = lines // a file the checkout lacks shows no source line: display only (source)
	}
	if int(line) > len(lines) {
		return ""
	}
	return strings.TrimSpace(lines[line-1])
}

// short is a name without the module prefix.
func (e *Engine) short(name string) string {
	if m := e.cfg.Module; m != "" {
		return strings.TrimPrefix(name, m)
	}
	return name
}

// OverviewDocument is the document GET …/graph/overview answers.
const OverviewDocument = `{ overview { repository functions complete gaps { kind reason place at read } languages { key count } entries { kind count functions }
  routes { total rows(first: 10) { method path place } } effects { effect count functions { answer total rows(first: 3) { name } } } panics { panic count functions { answer total rows(first: 3) { name } } }
  lists { list count complete kinds { key count } gaps { kind reason place at read } } } }`

var unknownField = regexp.MustCompile(`^Cannot query field "([^"]+)" on type "([^"]+)"`)

// hint completes a validator message an agent fixes by renaming: an unknown field names the type's fields, and the
// fields of it whose own type has the field asked (Origin has no place; its at { place } does).
func hint(schema *ast.Schema, msg string) string {
	m := unknownField.FindStringSubmatch(msg)
	if m == nil {
		return ""
	}
	def := schema.Types[m[2]]
	if def == nil {
		return ""
	}
	var names, nested []string
	for _, f := range def.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		names = append(names, f.Name)
		if t := schema.Types[f.Type.Name()]; t != nil && t.Fields.ForName(m[1]) != nil {
			nested = append(nested, fmt.Sprintf("%s { %s }", f.Name, m[1]))
		}
	}
	out := fmt.Sprintf("; %s's fields: %s", m[2], strings.Join(names, ", "))
	if len(nested) > 0 {
		out += "; " + m[1] + " is under " + strings.Join(nested, ", ")
	}
	return out
}
