package link

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// contractAt is a contract: its declaration in a file's facts.
type contractAt struct {
	unit uint32
	f    *model.FileFragment
	decl model.DeclIx
}

func (c contractAt) is(o contractAt) bool {
	return c.unit == o.unit && c.f.Decls.Key[c.decl] == o.f.Decls.Key[o.decl]
}

func (c contractAt) name() string { return c.f.Strings.At(c.f.Decls.Name[c.decl]) }

// contractFunction is a function of a contract a call from outside names: by its name, its signature or its selector.
type contractFunction struct {
	name, signature, selector string
	at                        startFound
}

// contractStarts are the functions call runs of the contract it names in file p of the checkout, in order: the
// constructors, the bases' first, the function that prepares it, and the one named. at is the line that says it.
func (x *starter) contractStarts(ctx context.Context, p string, call *catalog.ContractCall, at startPlace) ([]startFound, []startGap, error) {
	var all []contractAt
	library := false
	if err := x.fragments(ctx, p, func(unit uint32, f *model.FileFragment) {
		for i, k := range f.Decls.Kind {
			library = library || k == model.DeclNamespace
			if k == model.DeclTypeDecl && model.TypeDeclKind(f.Decls.Sub[i]) == model.TypeDeclClass && f.Decls.Flags[i]&model.DeclAbstract == 0 {
				all = append(all, contractAt{unit, f, model.DeclIx(i)})
			}
		}
	}); err != nil {
		return nil, nil, err
	}
	unread := func(read string) ([]startFound, []startGap, error) {
		return nil, []startGap{{model.ReasonConfiguration, at, read}}, nil
	}
	if call.Name != "" {
		all = slices.DeleteFunc(all, func(c contractAt) bool { return c.name() != call.Name })
	}
	switch {
	case len(all) == 0:
		return unread("the contract " + call.Name + " it runs: the index holds none in " + p)
	case len(all) > 1:
		return unread("which contract of " + p + " it runs: the command names none")
	}
	var gaps []startGap
	if call.Name == "" && library {
		gaps = append(gaps, startGap{model.ReasonConfiguration, at, "whether it runs " + all[0].name() + ": the command names no contract, and " + p + " holds a library too"})
	}
	order, ok, err := x.linear(ctx, all[0], map[model.KeyHash]bool{})
	if err != nil {
		return nil, nil, err
	}
	if !ok {
		return unread("the contracts " + all[0].name() + " is derived from: the index holds not all of them")
	}
	var out []startFound
	var functions []contractFunction // the nearest contract's of each signature
	for _, c := range order {
		d := &c.f.Decls
		own := map[model.DeclIx]bool{}
		for i, k := range d.Kind {
			if k != model.DeclCallable || d.Parent[i] != c.decl || d.Flags[i]&model.DeclHasBody == 0 {
				continue
			}
			own[model.DeclIx(i)] = true
			if model.CallableKind(d.Sub[i]) == model.CallableConstructor {
				out = append([]startFound{{unit: c.unit, callable: d.Key[i]}}, out...)
			}
		}
		for i, k := range c.f.Attributes.Kind {
			t := c.f.Attributes.Target[i]
			if k != model.AttributeSelector || !own[t] {
				continue
			}
			fn := contractFunction{name: c.f.Strings.At(d.Name[t]), signature: c.f.Strings.At(c.f.Attributes.Key[i]), selector: c.f.Strings.At(c.f.Attributes.Value[i]),
				at: startFound{unit: c.unit, callable: d.Key[t]}}
			if !slices.ContainsFunc(functions, func(o contractFunction) bool { return o.signature == fn.signature }) {
				functions = append(functions, fn)
			}
		}
	}
	named := func(is func(contractFunction) bool) []contractFunction {
		return slices.DeleteFunc(slices.Clone(functions), func(f contractFunction) bool { return !is(f) })
	}
	if first := named(func(f contractFunction) bool { return f.name == call.First }); len(first) == 1 {
		out = append(out, first[0].at)
	} else if len(first) > 1 {
		gaps = append(gaps, startGap{model.ReasonConfiguration, at, "whether it runs " + call.First + " first: " + all[0].name() + " has several of the name"})
	}
	if call.Function == "" {
		return out, append(gaps, startGap{model.ReasonUnexpandedMacro, at, "the function it runs: a variable decides it"}), nil
	}
	want := strings.ReplaceAll(call.Function, " ", "")
	data, encoded := strings.CutPrefix(want, "0x")
	run := named(func(f contractFunction) bool {
		return encoded && len(data) >= selectorDigits && strings.TrimPrefix(f.selector, "0x") == strings.ToLower(data[:selectorDigits]) || f.signature == want || f.name == want
	})
	if len(run) != 1 {
		return out, append(gaps, startGap{model.ReasonConfiguration, at, "the function " + call.Function + " it runs: " + all[0].name() + " has none of the name, or several"}), nil
	}
	return append(out, run[0].at), gaps, nil
}

// selectorDigits are the hexadecimal digits a call's data starts with to name its function: a selector is four bytes.
const selectorDigits = 8

// linear are contract c and those it is derived from, each before its bases, in the order in which a function is looked for
// (the C3 linearisation of the declared bases, whose rows hold them most derived first). ok is false where one is not in
// the index or no such order exists.
func (x *starter) linear(ctx context.Context, c contractAt, in map[model.KeyHash]bool) (out []contractAt, ok bool, err error) {
	k := c.f.Decls.Key[c.decl]
	if in[k] {
		return nil, false, nil
	}
	in[k] = true
	defer delete(in, k)
	d := &c.f.Decls
	var rows []int
	for i, kind := range d.Kind {
		if kind == model.DeclBase && d.Parent[i] == c.decl && model.BaseKind(d.Sub[i]) == model.BaseExtends {
			rows = append(rows, i)
		}
	}
	slices.SortFunc(rows, func(a, b int) int { return cmp.Compare(d.Order[a], d.Order[b]) })
	var lists [][]contractAt
	var bases []contractAt
	for _, i := range rows {
		b, found, err := x.contractOf(ctx, c.f, baseSym(c.f, d.Type[i]))
		if err != nil || !found {
			return nil, false, err
		}
		l, ok, err := x.linear(ctx, b, in)
		if err != nil || !ok {
			return nil, false, err
		}
		bases, lists = append(bases, b), append(lists, l)
	}
	out = []contractAt{c}
	for lists = append(lists, bases); ; {
		lists = slices.DeleteFunc(lists, func(l []contractAt) bool { return len(l) == 0 })
		if len(lists) == 0 {
			return out, true, nil
		}
		i := slices.IndexFunc(lists, func(l []contractAt) bool { // the first that is no other's base
			return !slices.ContainsFunc(lists, func(o []contractAt) bool {
				return slices.ContainsFunc(o[1:], func(b contractAt) bool { return b.is(l[0]) })
			})
		})
		if i < 0 {
			return nil, false, nil
		}
		next := lists[i][0]
		out = append(out, next)
		for j, l := range lists {
			if l[0].is(next) {
				lists[j] = l[1:]
			}
		}
	}
}

// contractOf is the declaration symbol s of the facts f names; ok is false where no unit of the generation holds it.
func (x *starter) contractOf(ctx context.Context, f *model.FileFragment, s model.SymIx) (c contractAt, ok bool, err error) {
	if s == model.NoSym {
		return c, false, nil
	}
	str := func(ix model.StrIx) string {
		if ix == model.NoStr {
			return ""
		}
		return f.Strings.At(ix)
	}
	y := &f.Syms
	pkg := str(y.Pkg[s])
	key := model.StableKey{Package: pkg, Name: str(y.Name[s]), Receiver: str(y.Recv[s]), Ordinal: y.Ord[s]}.Hash()
	if x.units == nil {
		x.units = map[string][]uint32{}
		m := x.g.Manifest
		for u, ix := range m.Units.ImportPath {
			p := model.PackageImportPath(m.Strings.At(ix))
			x.units[p] = append(x.units[p], uint32(u))
		}
	}
	for _, u := range x.units[model.PackageImportPath(pkg)] {
		at, row, found, err := x.g.Declaration(ctx, u, key)
		if err != nil {
			return c, false, err
		}
		if found {
			return contractAt{u, at, row}, true, nil
		}
	}
	return c, false, nil
}
