package translate

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Unit is one build unit's own fragment under construction.
type Unit struct {
	*model.UnitBuilder
	syms map[SymSpec]model.SymIx
}

// NewUnit starts a unit fragment.
func NewUnit(lang model.LanguageID, path, name string) *Unit {
	ub := model.NewUnitBuilder(lang)
	ub.SetPath(path, name)
	return &Unit{UnitBuilder: ub, syms: map[SymSpec]model.SymIx{}}
}

// Step appends an initialisation step naming s.
func (u *Unit) Step(kind model.InitStep, s SymSpec) {
	ix, ok := u.syms[s]
	if !ok {
		opt := func(x string) model.StrIx {
			if x == "" {
				return model.NoStr
			}
			return u.String(x)
		}
		ix = u.AddSym(s.Kind, u.String(s.Pkg), opt(s.Name), opt(s.Recv), s.Ord, opt(s.Match), opt(s.Seal), opt(s.Overload), s.Flags)
		u.syms[s] = ix
	}
	u.AddInit(kind, ix)
}

// PrintUnit writes a unit fragment's initialisation order, one step per line: "variable <sym>", or
// "function <file>.<name>#<ordinal>" for an init function (identified by its file and its place in it); then its
// type layouts: "layout <type>: <held type>, …", or "layout <type>: unknown <Reason>[, <held type>…]" for a
// layout that is not whole.
func PrintUnit(w io.Writer, u *model.UnitFragment) error {
	n := Names{strs: &u.Strings, syms: &u.Syms}
	var out strings.Builder
	for i, s := range u.Init.Sym {
		switch u.Init.Kind[i] {
		case model.InitVariable:
			out.WriteString("variable " + n.sym(s) + "\n")
		case model.InitFunction:
			fmt.Fprintf(&out, "function %s.%s#%s\n", n.s(u.Syms.Recv[s]), n.s(u.Syms.Name[s]), strconv.Itoa(int(u.Syms.Ord[s])))
		case model.InitInvalid:
			out.WriteString("invalid\n")
		}
	}
	l := &u.Layouts
	for i := range l.Type {
		out.WriteString("layout " + n.s(l.Name[i]) + ":")
		if l.Reason[i] != model.ReasonInvalid {
			out.WriteString(" unknown " + l.Reason[i].String())
		}
		sp := l.Inside[i]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			sep := ","
			if k == sp.Off && l.Reason[i] == model.ReasonInvalid {
				sep = ""
			}
			out.WriteString(sep + " " + n.s(l.MemberName[k]))
		}
		out.WriteString("\n")
	}
	_, err := io.WriteString(w, out.String())
	return err
}
