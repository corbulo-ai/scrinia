package gql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/vektah/gqlparser/v2/ast"
)

// A document may have a time bound (Config.Bound). This is what becomes of its lists when it is reached: a list keeps the
// rows that are whole, and one that is slow leaves the others their time.

// Of the time bound, each field of the document after the first is sure of a fifth, and where they are more than two of an
// equal part of half of it: before one other, a slow field has four fifths.
const (
	sureOf    = 5
	sureOfAll = 2
)

// batchParts are how many rows of a page are read together where the document has a time bound: few at first and twice as many each
// time. Read all at once, the rows of a long page would all be lost with the time; read a few at a time, each part costs what a
// question costs beside its rows, which on a large graph is much. A page of 34,000 rows is read in 12 parts.
type batchParts struct {
	size map[string]int // by what is read
}

// firstPart is the rows of the first part, and largestPart those of the most: what the end of the time can cost.
const (
	firstPart   = 256
	largestPart = 4096
)

// inParts is how a page of the document reads its rows: in parts where there is a time bound, nil (at once) where not.
func (e *Engine) inParts() *batchParts {
	if e.cfg.Bound == 0 {
		return nil
	}
	return &batchParts{size: map[string]int{}}
}

// next are the rows of the next part of what: row, and those of rows, which are in the order of the page, that follow it.
func (b *batchParts) next(what string, rows []string, row string) []string {
	if b == nil {
		return rows
	}
	size := min(max(firstPart, 2*b.size[what]), largestPart)
	b.size[what] = size
	if len(rows) <= size {
		return rows
	}
	at := max(0, slices.Index(rows, row))
	return rows[min(at, len(rows)-size):][:size]
}

// pageStopped is a list page that the time bound ended: its answer is the rows that were whole by then.
type pageStopped struct {
	rows  []*out
	objs  []*obj // all rows of the page, the answered ones first
	first string // of the first row, where none was whole: what was being read of it
	err   error  // the context's

	// where it stands in the document
	f   *ast.Field
	at  []any
	res *out
	of  *obj
}

func (e *pageStopped) Error() string { return "the time bound ended the page" }
func (e *pageStopped) Unwrap() error { return e.err }

// stoppedAt is the context's end with what the field was doing.
type stoppedAt struct {
	what string
	err  error
}

func (e *stoppedAt) Error() string { return e.what }
func (e *stoppedAt) Unwrap() error { return e.err }

func keyOf(f *ast.Field) string {
	if f.Alias != "" {
		return f.Alias
	}
	return f.Name
}

// inOrder are the fields in the order they are answered in. Where the document has a time bound, a list's rows come last:
// what is said of the whole list (its gaps, its groups) does not go with them. The answer has the fields in the order of the document.
func (x *executor) inOrder(o *obj, res *out, fs []*ast.Field) []*ast.Field {
	if o.typ == x.e.schema.Query.Name {
		x.left = len(fs)
		x.sure = min(x.bound/sureOf, x.bound/sureOfAll/time.Duration(max(1, len(fs)-1)))
	}
	if x.bound == 0 || o.page == nil {
		return fs
	}
	for _, f := range fs {
		res.set(keyOf(f), f.Name, nil)
	}
	fs = slices.Clone(fs)
	slices.SortStableFunc(fs, func(a, b *ast.Field) int { return isRows(a) - isRows(b) })
	return fs
}

func isRows(f *ast.Field) int {
	if f.Name == "rows" {
		return 1
	}
	return 0
}

// share is the context that a field of o is answered under. A field of the document has the time that is left but for what is
// kept for those after it and for the lists that wait to go on, and at least what it is sure of itself.
func (x *executor) share(ctx context.Context, o *obj) (context.Context, context.CancelFunc) {
	end, ok := ctx.Deadline()
	if x.bound == 0 || !ok || o.typ != x.e.schema.Query.Name {
		return ctx, func() {}
	}
	x.left--
	at := end.Add(-time.Duration(x.left+len(x.paused)) * x.sure)
	if own := time.Now().Add(x.sure); at.Before(own) {
		at = own
	}
	return context.WithDeadline(ctx, at)
}

// goOn gives the time that is left to the lists that ended for the others, an equal part to each. A list goes on after its
// last row.
func (x *executor) goOn(ctx context.Context) error {
	paused := x.paused
	x.paused = nil
	for i, p := range paused {
		if ctx.Err() == nil {
			end, _ := ctx.Deadline()
			pctx, cancel := context.WithTimeout(ctx, time.Until(end)/time.Duration(len(paused)-i))
			whole, err := x.goOnWith(pctx, p)
			cancel()
			if err != nil {
				return err
			}
			if whole {
				continue
			}
		}
		if err := x.sayStopped(p); err != nil {
			return err
		}
	}
	return nil
}

// goOnWith answers more rows of p. whole is that it came to the end of the page.
func (x *executor) goOnWith(ctx context.Context, p *pageStopped) (whole bool, err error) {
	def := x.e.schema.Types[p.f.Definition.Type.Name()]
	rows, err := x.pageRows(ctx, p.f, def, p.objs, p.rows, p.at)
	key := keyOf(p.f)
	switch more := err.(type) {
	case nil:
		p.res.vals[key] = rows
		for _, k := range p.res.keys {
			if p.res.name[k] == "complete" {
				p.res.vals[k] = p.of.vals["complete"]
			}
		}
		return true, nil
	case *pageStopped:
		p.rows = more.rows
		p.res.vals[key] = p.rows
		return false, nil
	case *pageEnded:
		p.res.vals[key] = rows
		return true, x.pageEnd(p.of.page, more, p.at)
	}
	return false, err
}

// notComplete says of a list that was stopped that it is not complete, under whatever name the document asks it.
func (o *out) notComplete() {
	for _, k := range o.keys {
		if o.name[k] == "complete" {
			o.vals[k] = false
		}
	}
}

// pageRows are the rows of a page of a document with a time bound, after those of rows that are answered already. A row that
// the bound ended is left out with its errors: every row of the answer is whole. The one exception is a page of one row, which is
// answered with what there is of it: each field that is missing has its own error.
func (x *executor) pageRows(ctx context.Context, f *ast.Field, def *ast.Definition, objs []*obj, rows []*out, path []any) (any, error) {
	before := len(rows)
	for i := before; i < len(objs); i++ {
		if err := ctx.Err(); err != nil {
			x.rows += len(rows) - before
			return rows, &pageStopped{rows: rows, objs: objs, err: err}
		}
		if x.over && len(rows) > 0 {
			x.rows += len(rows) - before
			return rows, &pageEnded{limit: x.limit, shown: len(rows)}
		}
		errs, counted, held := len(x.errs), x.rows, x.held
		at := append(append([]any{}, path...), i)
		r, err := x.object(ctx, f.SelectionSet, def, objs[i], at, true)
		if err != nil {
			return nil, err
		}
		if k := slices.IndexFunc(x.errs[errs:], func(e gqlError) bool { return e.Extensions != nil && e.Extensions.Code == codeStopped }); k >= 0 && len(objs) > 1 {
			was := pathText(x.errs[errs+k].Path[len(at):])
			x.errs, x.rows, x.held = x.errs[:errs], counted+len(rows)-before, held
			return rows, &pageStopped{rows: rows, objs: objs, first: was, err: ctx.Err()}
		}
		rows = append(rows, r)
	}
	x.rows += len(rows) - before
	return rows, nil
}

// pageStop keeps what the page of p has. One of the document's own lists goes on when the others are answered; any other has
// had its time.
func (x *executor) pageStop(p *pageStopped) error {
	if x.left+len(x.paused) > 0 && len(p.at) == 2 {
		x.paused = append(x.paused, p)
		return nil
	}
	return x.sayStopped(p)
}

// sayStopped is the error of a page that has rows, which are not all.
func (x *executor) sayStopped(p *pageStopped) error {
	page := p.of.page
	v := x.e.views[page.id]
	v.shown = len(p.rows)
	x.e.views[page.id] = v
	if err := x.e.rn.page(page.recipe); err != nil {
		return err
	}
	read := v.start + len(p.rows)
	x.errs = append(x.errs, gqlError{Message: fmt.Sprintf("%s stopped after %s of %s rows, at the time bound of %s; the rest follow with rows(after: \"%d\")",
		pathText(p.at), thousands(read), thousands(len(page.rows)), x.bound, read), Path: p.at, Extensions: &gqlExtensions{Code: codeStopped}})
	return nil
}

// whatWasAsked is err, the end of the time of field f of o, with what f was doing, and how to ask for less.
func (x *executor) whatWasAsked(f *ast.Field, o *obj, err error) error {
	switch p, isPage := err.(*pageStopped); {
	case o.page != nil && f.Name == "rows":
		of := "none of its " + thousands(len(o.page.rows)) + " rows was ready"
		if isPage && p.first != "" {
			of += "; it was reading " + p.first + " of the first"
		}
		return &stoppedAt{what: of + ". Ask for less: a directory (in:), or fewer rows (rows(first: …))", err: err}
	case o.typ == x.e.schema.Query.Name && f.Definition != nil && isList(f.Definition):
		less := "ask what narrows it"
		if f.Definition.Arguments.ForName("in") != nil {
			less = "ask for less: a directory (in: \"…\")"
		}
		return &stoppedAt{what: "it was still looking for its rows; " + less, err: err}
	}
	return err
}

// isList is whether the answer of a field is a list with rows.
func isList(f *ast.FieldDefinition) bool {
	name := f.Type.Name()
	return len(name) > len("List") && name[len(name)-len("List"):] == "List"
}

// thousands is n with a comma between its thousands.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
