package python

import (
	"context"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The code of library callables, for the summaries of one run. A library callable the repository's
// code names is read from its library's source: its module's file is emitted whole, the one def is translated as a
// repository def is — its names resolved in its own module and, through the module's imports, in the other library
// modules read as they are reached — and lowered to the ops the neutral summariser reads. Nothing of it is
// published: no unit, no stored body. Inside library code a library function or class is named as the
// repository's code names it: under its module's unit (libraryUnitID).
//
// A callee that cannot be read is open with the reason, never guessed: a stub has no body; an extension module is
// foreign code; a decorated or twice-bound name is not its def; a distribution the run does not hold is a missing
// dependency; a standard-library callee no rule states is StdUnruled.

// LibraryCode starts the reading of library callables' code for the summaries of run r (front.LibrarySummaries).
// emitted are the library modules the unit's reading emitted in this run (front.LibraryRead.Emitted): the summaries
// read the same trees, so a library file is emitted once per run; a module only a summary reaches is emitted then.
func (l *Language) LibraryCode(r *front.LibraryRun, emitted any) (front.LibraryCode, error) {
	m, _ := l.manifests.read(r.Manifests)
	reg, err := newRegistry(r, m)
	if err != nil {
		return nil, err
	}
	docs, _ := emitted.(map[string]*libDoc)
	if docs == nil {
		docs = map[string]*libDoc{}
	}
	w := &libWorld{ctx: context.Background(), l: l, run: r, reg: reg, docs: docs, aliases: map[string]map[string]bool{},
		open: map[string]model.Reason{}}
	return &libraryCode{l: l, w: w, u: newLibraryUnit(l, w), read: map[lang.CalleeName]codeRead{}}, nil
}

// libraryCode reads library callables' code: the unit of the library modules read so far (no repository module:
// each library module's defs and classes declared as it is first reached), and each callable's code once.
type libraryCode struct {
	l    *Language
	w    *libWorld
	u    *unit
	read map[lang.CalleeName]codeRead
}

// codeRead is one callee's code, or why it has none.
type codeRead struct {
	code   *lang.SummaryCode
	reason model.Reason
}

// Source is the code of the library callables for one summary, read under ctx.
func (c *libraryCode) Source(ctx context.Context) lang.SummarySource {
	c.w.ctx = ctx
	return c
}

// Done releases the library modules read.
func (c *libraryCode) Done() { c.w, c.u, c.read = nil, nil, nil }

// Version is the version of the distribution library package pkg is of ("": none): a library unit's package, or a
// package named by its dotted path whose top-level module a library of the run holds.
func (c *libraryCode) Version(pkg string) string {
	mod, ok := c.module(pkg)
	if !ok {
		return ""
	}
	top, _, _ := strings.Cut(mod, ".")
	if lm, _ := c.w.reg.locate(top); lm != nil && lm.lib != nil && lm.lib.lib.Ecosystem == ecosystem {
		return lm.lib.lib.Version
	}
	return ""
}

// module is the dotted module library package pkg names: a library unit's package is its file's run path, a
// library reference the run did not resolve the package of its dotted path (py:<module>); ok false for any other
// package (the repository's own).
func (c *libraryCode) module(pkg string) (string, bool) {
	if mod, ok := strings.CutPrefix(pkg, "py:"); ok {
		return mod, true
	}
	return c.w.reg.moduleOfPath(pkg)
}

// SummaryCode is callee's code (lang.SummarySource), read once.
func (c *libraryCode) SummaryCode(callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	if r, ok := c.read[callee]; ok {
		return r.code, r.reason, nil
	}
	code, reason, err := c.code(callee)
	if err != nil {
		return nil, model.ReasonInvalid, err
	}
	c.read[callee] = codeRead{code, reason}
	return code, reason, nil
}

// code reads callee's code: its module, and the library modules its names reach, are emitted as they are reached.
func (c *libraryCode) code(callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	mod, ok := c.module(callee.Pkg)
	if !ok || callee.Name == "" {
		return nil, model.ReasonOpenDispatch, nil // the repository's own code: never read as library code
	}
	m := c.u.libModule(mod)
	if err := c.w.failure(); err != nil {
		return nil, model.ReasonInvalid, err
	}
	if m == nil {
		return nil, c.absent(mod), nil
	}
	code, reason, err := c.translate(c.u, m, callee)
	if err == nil {
		err = c.w.failure()
	}
	if err != nil {
		return nil, model.ReasonInvalid, err
	}
	return code, reason, nil
}

// absent is why library module mod has no code to read: foreign code, a file the parser rejected, two candidates,
// a locked distribution the run does not hold, or — a module of no distribution — the standard library, whose
// callees only the catalogue's rules state.
func (c *libraryCode) absent(mod string) model.Reason {
	lm, why := c.w.reg.locate(mod)
	switch {
	case lm != nil && lm.kind == modForeign:
		return model.ReasonForeignCode
	case lm != nil && lm.kind == modNamespace:
		return model.ReasonDynamicName // a namespace package binds no name but its submodules
	case lm != nil:
		if d := c.w.docs[mod]; d != nil && d.reason != model.ReasonInvalid {
			return d.reason
		}
		return model.ReasonOpenDispatch // a module of the repository's name comes before the library's: never read
	case why != model.ReasonInvalid:
		return why
	}
	top, _, _ := strings.Cut(mod, ".")
	if d, ok := c.w.reg.dependency(pyPkg(top)); ok {
		if d.Version == "" {
			return model.ReasonConfiguration // locked at several versions: none is read
		}
		return model.ReasonMissingDependency // not held, or its held tree has no such module (a generated file)
	}
	return model.ReasonStdUnruled
}

// translate is the code of callee in library module m of world u: the def the module binds its name to (followed
// through a re-export), translated and lowered. The reason says why there is none.
func (c *libraryCode) translate(u *unit, m *module, callee lang.CalleeName) (*lang.SummaryCode, model.Reason, error) {
	var cls *class
	var def *Node
	if callee.Recv == "" {
		switch b := u.libName(m, callee.Name); b.kind {
		case kFunction:
			m, def = u.libDef(b.qn)
		case kNone:
			return nil, model.ReasonDynamicName, nil
		default:
			return nil, model.ReasonDynamicCode, nil // decorated, bound twice, a variable: not one def
		}
	} else {
		b := u.libName(m, callee.Recv)
		if b.kind != kClass {
			return nil, model.ReasonDynamicCode, nil
		}
		owner, exact := u.method(b.qn, callee.Name)
		switch acc := u.accessorByName(u.class(b.qn), callee.Name); {
		case acc != nil:
			// a property's accessor, named with its ordinal (accessorName): the def a read, write or del runs
			cls = u.class(b.qn)
			m, def = cls.mod, acc
		case !exact || owner == "":
			return nil, model.ReasonOpenDispatch, nil // the class's lookup of the name is not one method
		default:
			cls = u.class(owner)
			m, def = cls.mod, cls.methods[callee.Name]
		}
	}
	if def == nil {
		return nil, model.ReasonDynamicCode, nil
	}
	if m.lib.kind == modStub {
		return nil, model.ReasonDeclarationWithoutBody, nil
	}
	f := u.function(m, cls, def)
	if d := c.w.docs[m.name]; d != nil && d.unread() {
		return nil, model.ReasonUnsupportedConstruct, nil // the module's tree holds a node the translation does not read
	}
	if f.Body == nil {
		return nil, model.ReasonDeclarationWithoutBody, nil // a typing.overload signature: never the bound function
	}
	pkg := libraryUnitID(m.lib)
	(&relabeler{u: u, own: pkg}).fn(f)
	body, closures, err := front.CallableCode(ID, pkg, c.l.rows, f)
	if lang.FuseTrip(err) != nil {
		// its translation passed the MaxOpsPerCallable fuse (translate.Body.Finish): no summary, reason Budget
		return nil, model.ReasonBudget, nil //nolint:nilerr // the trip is the answer (the reason), not a failure
	}
	if err != nil {
		return nil, model.ReasonInvalid, err
	}
	code := &lang.SummaryCode{Name: lang.CalleeName{Pkg: pkg, Name: callee.Name}, Body: body, Params: len(f.Params), Closures: closures}
	if cls != nil {
		code.Name.Recv = cls.node.Str("name")
	}
	if f.Result != nil && !f.Result.IsVoid() {
		code.Results = 1
	}
	return code, model.ReasonInvalid, nil
}
