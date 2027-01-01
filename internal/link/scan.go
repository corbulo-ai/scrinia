package link

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// allBodies maps every part of unit u and returns all its callables' bodies and fragments, and the release function. The
// parts are read side by side: a program that is one unit (Ruby's) has all its code in them, and nothing else runs beside
// it. Their width is the run's; they hold what the unit is charged already (unitCost: its parts' bytes), so each costs
// nothing more.
func allBodies(ctx context.Context, ru run.Unit, in Input, u *store.Unit) ([]*fn, []*partView, func() error, error) {
	names := callableNames(&u.Rec)
	var fns []*fn
	var parts []*partView
	releases := make([]func() error, len(u.Rec.Parts.Addr)) // each part's, once it is read
	release := func() error {
		var errs []error
		for _, r := range releases {
			if r != nil {
				errs = append(errs, r())
			}
		}
		return errors.Join(errs...)
	}
	read := func(ctx context.Context, k int) (*partView, error) {
		b, rel, err := in.Reader.Read(ctx, ru, fmt.Sprintf("%s#%d", u.Name, k), u.Rec.Parts.Key[k], u.Rec.Parts.Addr[k])
		if err != nil {
			return nil, err
		}
		releases[k] = rel
		return viewPart(b, uint32(k), names)
	}
	add := func(_ int, pv *partView) error {
		parts = append(parts, pv)
		fns = append(fns, pv.bodies...)
		return nil
	}
	units := make([]capacity.Unit, len(releases))
	for k := range units {
		units[k].Name = fmt.Sprintf("%s#%d", u.Name, k)
	}
	if err := capacity.Ordered(ctx, in.Limits, capacity.ResolveMemory, "body parts", units, nil, read, add); err != nil {
		return nil, nil, nil, errors.Join(err, release())
	}
	return fns, parts, release, nil
}

// testRunnerRoles are the callable roles the language's test runner calls.
var testRunnerRoles = map[model.CallableRole]bool{model.RoleTestEntry: true, model.RoleBenchmark: true, model.RoleFuzz: true,
	model.RoleExample: true}

// scanUnit builds unit u's link scan: its exports, callables, values taken, and what its hops name. own are the
// module paths it declares under (modules).
func scanUnit(ctx context.Context, ru run.Unit, inp Input, u *store.Unit, own map[string]bool) ([]byte, error) {
	fns, parts, release, err := allBodies(ctx, ru, inp, u)
	if err != nil {
		return nil, err
	}
	keys, rows, asideRows := repeatedKeys(u, fns)
	if err := failRepeated(ru, u, keys, rows); err != nil {
		return nil, errors.Join(err, release())
	}
	unlinked := unlinkedKeys(fns) // their declarations are ExportUnlinked
	fns = linkable(fns, parts)
	byName, err := unsurfaced(u)
	if err != nil {
		return nil, errors.Join(err, release())
	}
	sc := &model.LinkScan{}
	in := model.NewInterner(&sc.Strings)
	path, config, variant, dir := u.Identity()
	pkgName := u.Rec.Strings.At(u.Rec.Head.Name)
	sc.Head = model.ScanHead{Path: in.Intern(path), Config: in.Intern(config), Variant: in.Intern(variant), Dir: in.Intern(dir), Package: in.Intern(pkgName)}
	declName := map[[2]uint32]string{} // (file, decl) → callable name
	for _, f := range fns {
		declName[[2]uint32{f.file, uint32(f.decl)}] = f.name
	}
	stores := map[[2]uint32]bool{} // (file, decl) → its body may store a whole value of a type parameter
	for _, f := range fns {
		if storesTypeParam(f.body) {
			stores[[2]uint32{f.file, uint32(f.decl)}] = true
		}
	}
	ex := &sc.Exports
	var exText []byte
	files := map[uint32]*model.FileFragment{}
	for _, pv := range parts {
		for fo, f := range pv.files {
			files[fo] = f
		}
	}
	fileOrds := make([]uint32, 0, len(files))
	for fo := range files {
		fileOrds = append(fileOrds, fo)
	}
	sort.Slice(fileOrds, func(i, j int) bool { return fileOrds[i] < fileOrds[j] })
	for _, fo := range fileOrds {
		f := files[fo]
		ft := fileTables(f)
		d := &f.Decls
		ownerName := func(p model.DeclIx) string {
			if p == model.NoDecl || int(p) >= len(d.Kind) {
				return ""
			}
			if d.Kind[p] == model.DeclCallable {
				return declName[[2]uint32{fo, uint32(p)}]
			}
			if d.Kind[p] == model.DeclVariant {
				// a payload field of an enum variant: owned by <Enum>.<Variant>, so two variants' fields are two nodes
				if pp := d.Parent[p]; pp != model.NoDecl && int(pp) < len(d.Kind) && d.Kind[pp] == model.DeclTypeDecl {
					return ft.str(d.Name[pp]) + "." + ft.str(d.Name[p])
				}
				return ""
			}
			if d.Kind[p] != model.DeclTypeDecl {
				return ""
			}
			if pp := d.Parent[p]; pp != model.NoDecl && int(pp) < len(d.Kind) && d.Kind[pp] == model.DeclCallable {
				return declName[[2]uint32{fo, uint32(pp)}] + "." + ft.str(d.Name[p])
			}
			if pp := d.Parent[p]; pp != model.NoDecl && int(pp) < len(d.Kind) && d.Kind[pp] == model.DeclTypeDecl && d.Recv[p] != model.NoStr {
				// a type declared inside a type (Solidity's struct in a contract: Pos in V): its members are owned by
				// the type's name under its owner, as the language states it (Recv) and its bodies name them (V.Pos)
				if q := ft.str(d.Recv[p]); q != "" {
					return q + "." + ft.str(d.Name[p])
				}
			}
			if pp := d.Parent[p]; pp != model.NoDecl && int(pp) < len(d.Kind) && d.Kind[pp] == model.DeclNamespace && d.Recv[p] != model.NoStr {
				// a type of a namespace or an ambient module (TypeScript's namespace N, declare module 'x'): its
				// members are owned by the type's printed name under the namespace, as its methods' own Recv states
				// it, so an interface's method and a class's method of one merged declaration share one owner
				if q := ft.str(d.Recv[p]); q != "" {
					return q + "." + ft.str(d.Name[p])
				}
			}
			return ft.str(d.Name[p])
		}
		rest := map[model.DeclIx]bool{} // callables whose last parameter is a rest parameter
		for di, k := range d.Kind {
			if k == model.DeclParam && model.ParamKind(d.Sub[di]) == model.ParamRest && d.Flags[di]&model.DeclSignatureOnly == 0 {
				rest[d.Parent[di]] = true
			}
		}
		for di := range d.Kind {
			k := d.Kind[di]
			var recv, name string
			var params, results uint32
			var flags uint32
			switch k {
			case model.DeclCallable:
				ck := model.CallableKind(d.Sub[di])
				name, recv = ft.str(d.Name[di]), ft.str(d.Recv[di])
				switch ck {
				case model.CallableClosure:
					recv = declName[[2]uint32{fo, uint32(topCallable(d, model.DeclIx(di)))}]
				case model.CallableInterfaceMethod:
					recv = ownerName(d.Parent[di])
					flags |= model.ExportInterface
				case model.CallablePackageInit:
					continue
				case model.CallableInvalid, model.CallableFunction, model.CallableMethod, model.CallableInitFunc,
					model.CallableConstructor, model.CallableGetter, model.CallableSetter, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback: // from the constructor on: members of their type
					if d.Flags[di]&model.DeclHasBody == 0 {
						flags |= model.ExportNoBody // its code is not in the source
					}
				}
				if rest[model.DeclIx(di)] {
					flags |= model.ExportRest
				}
				if t := d.Type[di]; t != model.NoType && int(t) < len(f.Types.Kind) && f.Types.Kind[t] == model.TypeFunc {
					sp := f.Types.Members[t]
					for m := sp.Off; m < sp.Off+sp.N; m++ {
						switch f.TypeMembers.Kind[m] {
						case model.MemberParam:
							params++
						case model.MemberResult:
							results++
						case model.MemberInvalid, model.MemberField, model.MemberEmbedded, model.MemberMethod, model.MemberTypeArg,
							model.MemberSlot, model.MemberTerm, model.MemberIndexSignature, model.MemberCallSignature,
							model.MemberConstructSignature: // a signature holds parameters and results only
						}
					}
				}
			case model.DeclField:
				name, recv = ft.str(d.Name[di]), ownerName(d.Parent[di])
			case model.DeclVariable, model.DeclTypeDecl:
				// a type or a constant declared in a function is named under it; a type declared inside a type under
				// the owner its row states (Solidity's struct Inner in contract S: S, as the bodies name the type)
				name = ft.str(d.Name[di])
				switch p := d.Parent[di]; {
				case p != model.NoDecl && int(p) < len(d.Kind) && d.Kind[p] == model.DeclCallable:
					recv = declName[[2]uint32{fo, uint32(p)}]
				case k == model.DeclTypeDecl && p != model.NoDecl && int(p) < len(d.Kind) && d.Kind[p] == model.DeclTypeDecl &&
					d.Recv[di] != model.NoStr:
					recv = ft.str(d.Recv[di])
				}
			case model.DeclInvalid, model.DeclImport, model.DeclTypeParam, model.DeclParam, model.DeclResult:
				continue
			case model.DeclBase, model.DeclNamespace, model.DeclVariant:
				// a base is anonymous; namespaces and enum members are not export rows of this step: a reference to
				// one does not resolve here and stays unresolved
				continue
			}
			if d.Flags[di]&model.DeclExported != 0 {
				flags |= model.ExportExported
			}
			if d.Flags[di]&model.DeclOutside != 0 {
				flags |= model.ExportOutside
			}
			if d.Flags[di]&model.DeclReflectWritable != 0 {
				flags |= model.ExportReflectWritable
			}
			if d.Flags[di]&model.DeclGeneratedAccess != 0 {
				flags |= model.ExportGeneratedAccess
			}
			if k == model.DeclField && (d.Flags[di]&model.DeclReadOnly != 0 ||
				f.Header.Semantics&model.UnitSettableStated != 0 && d.Flags[di]&model.DeclReflectWritable == 0) {
				flags |= model.ExportNotSetOutside
			}
			if d.Flags[di]&model.DeclNamedUnseen != 0 {
				flags |= model.ExportNamedUnseen
			}
			flags |= libraryFlags(k, d.Flags[di], u.Rec.Head.Origin)
			if k == model.DeclTypeDecl && d.Flags[di]&model.DeclNominal != 0 {
				flags |= model.ExportNominal
			}
			if (k == model.DeclTypeDecl || k == model.DeclField) && d.Flags[di]&model.DeclNominalMembers != 0 {
				flags |= model.ExportNominalMembers
			}
			if k == model.DeclTypeDecl && model.TypeDeclKind(d.Sub[di]) == model.TypeDeclDefined && holdsInPlace(f, ft, d.Type[di]) {
				flags |= model.ExportHoldsInPlace
			}
			if k == model.DeclCallable && d.Flags[di]&model.DeclVirtual != 0 {
				flags |= model.ExportVirtual
			}
			if k == model.DeclCallable && stores[[2]uint32{fo, uint32(di)}] {
				flags |= model.ExportStoresTypeParam
			}
			if k == model.DeclCallable && unlinked[d.Key[di]] {
				flags |= model.ExportUnlinked
			}
			if k == model.DeclCallable && model.CallableKind(d.Sub[di]) == model.CallableMethod && d.Flags[di]&model.DeclHasBody != 0 &&
				(f.Header.Semantics&model.UnitArityCalls != 0 || byName) {
				// a method by its name: a call of a member of that name on a value of no established type may run it
				// (FallbackNameArity; in a unit whose surface types no such receiver, namedMethodCall: unsurfaced)
				postValue(sc, in, sym{pkg: path, recv: recv, name: name, ord: d.Ord[di]}, true, namedMethodPosting(name))
			}
			ex.Recv, ex.Name, ex.Ord = append(ex.Recv, in.Intern(recv)), append(ex.Name, in.Intern(name)), append(ex.Ord, d.Ord[di])
			ex.Key, ex.Kind, ex.Sub = append(ex.Key, d.Key[di]), append(ex.Kind, k), append(ex.Sub, d.Sub[di])
			ex.Params, ex.Results, ex.Flags = append(ex.Params, params), append(ex.Results, results), append(ex.Flags, flags)
			exText = append(exText, []byte(fmt.Sprintf("%s\x00%s\x00%d\x00%x\x00%d\x00%d\x00%d\x00%d\x00%d\n", recv, name, d.Ord[di],
				d.Key[di], k, d.Sub[di], params, results, flags))...)
		}
	}
	var overridden [][3]string
	bases := classBases(files)
	if sc.Head.Methods, overridden, err = scanMethodSets(u, own, bases, sc, in); err != nil {
		return nil, errors.Join(err, release())
	}
	if err := scanCallables(u, fns, asideRows, sc, in); err != nil {
		return nil, errors.Join(err, release())
	}
	// the names the unit's modules export its callables under are its exports too: a unit naming a module's
	// namespace object reads them (registeredModule)
	for r, c := range sc.ExportNames.Callable {
		exText = append(exText, []byte(fmt.Sprintf("export name\x00%x\x00%s\n", sc.Callables.Key[c], sc.Strings.At(sc.ExportNames.Name[r])))...)
	}
	sc.Head.Exports = digest(exText)
	// Touches: the unit's own path, the package of every symbol its bodies and declarations name, and the package
	// declaring each method of its method sets (a method promoted through embedding names the embedded type's), the
	// only places a name link resolves can be declared.
	paths := map[string]bool{path: true}
	for _, p := range sc.Methods.DeclPkg {
		paths[sc.Strings.At(p)] = true
	}
	members := map[[3]string]bool{} // the members link resolves through a type's method set (memberPackages)
	for _, o := range overridden {  // the package of an inherited method a method of its classes replaces
		paths[o[0]] = true
		members[o] = true // which may be named on a type that inherits it (overrides: memberOf)
	}
	for _, f := range files {
		for _, p := range f.Syms.Pkg {
			if p != model.NoStr && int(p) < f.Strings.Len() {
				paths[f.Strings.At(p)] = true
			}
		}
		for x, kind := range f.Attributes.Kind { // the package of a declaration a body-less one is bound to
			if k := f.Attributes.Key[x]; kind == model.AttributeLinkedBody && k != model.NoStr {
				paths[f.Strings.At(k)] = true
			}
		}
	}
	ifaces := map[[2]string]bool{}
	sigs := map[model.KeyHash]bool{}
	operands := map[operandRow]bool{}  // the named types of other packages the unit's calls hand their callees
	supers := map[[2]string][]string{} // per class (module path, owner-qualified name) the members its super calls name
	for _, f := range fns {
		b := f.body
		for i := range b.Syms.Kind {
			paths[f.tab.sym(model.SymIx(i)).pkg] = true
		}
		nonCallee := b.UsedAsValue()
		for i, k := range b.Ops.Kind {
			o := &b.Ops
			if k == model.OpFuncRef {
				switch s := f.tab.sym(model.SymIx(o.A[i])); model.FuncRefForm(o.Sub[i]) {
				case model.FuncRefSuper:
					supers[[2]string{s.pkg, s.recv}] = append(supers[[2]string{s.pkg, s.recv}], s.name)
				case model.FuncRefMethod:
					if s.recv != "" && s.name != "" {
						members[[3]string{s.pkg, s.recv, s.name}] = true
					}
				case model.FuncRefInvalid, model.FuncRefFunction, model.FuncRefMethodValue, model.FuncRefMethodExpr, model.FuncRefUnbound:
				}
			}
			switch {
			case k == model.OpFuncRef || k == model.OpClosure:
				s := valueSym(f, uint32(i), declName)
				if nonCallee[uint32(i)] && (s.kind == model.SymFunction || s.kind == model.SymMethod) {
					// a callable taken as a value (a class or other declaration read as a value is no callable value)
					postValue(sc, in, s, false, valuePostings(f, o.Type[i])...)
				}
				if k == model.OpFuncRef && model.FuncRefForm(o.Sub[i]) == model.FuncRefMethod {
					ifaces[[2]string{s.pkg, s.recv}] = true
				}
			case o.IndirectCall(i):
				// a call, or a range over a function, of a value that is no reference: a fallback node
				key, _ := fallbackOf(f, i)
				sigs[key] = true
			case k == model.OpConvert && model.ConvertKind(o.Sub[i]) == model.ConvertToInterface:
				// a named type of another package converted to an interface: link posts a converted library interface's
				// methods as the interface's candidates (convertedLibraryInterface, methodPostings), resolving each in
				// the package declaring it, which may be one the unit names nothing of (an embedded interface's:
				// gogoproto's Resolver embeds protodesc.Resolver) — every member of its method set (everyMember)
				if v := uint32(o.A[i]); v < uint32(len(o.Kind)) {
					s, ok := namedTypeSym(f, o.Type[v])
					if _, dok := namedTypeSym(f, o.Type[i]); ok && dok && s.pkg != path {
						members[[3]string{s.pkg, joinOwner(s.recv, s.name), everyMember}] = true
					}
				}
			}
			if k == model.OpCall && !o.IndirectCall(i) {
				callOperandTypes(f, i, path, operands)
			}
		}
	}
	r := &sc.Refs
	delete(paths, "")
	for _, p := range sortedKeys(paths) {
		r.Touches = append(r.Touches, in.Intern(p))
	}
	for cls, names := range supers {
		if b, ok := bases[cls]; ok {
			for _, n := range names {
				members[[3]string{b[0], b[1], n}] = true
			}
		}
	}
	mk := make([][3]string, 0, len(members))
	for m := range members {
		mk = append(mk, m)
	}
	sort.Slice(mk, func(i, j int) bool {
		a, b := mk[i], mk[j]
		return a[0] < b[0] || a[0] == b[0] && (a[1] < b[1] || a[1] == b[1] && a[2] < b[2])
	})
	for _, m := range mk {
		r.MemberPkg, r.MemberType = append(r.MemberPkg, in.Intern(m[0])), append(r.MemberType, in.Intern(m[1]))
		r.MemberName = append(r.MemberName, in.Intern(m[2]))
	}
	ors := make([]operandRow, 0, len(operands))
	for k := range operands {
		ors = append(ors, k)
	}
	sort.Slice(ors, func(i, j int) bool { return ors[i].less(ors[j]) })
	for _, k := range ors {
		r.OperandCalleePkg, r.OperandCalleeRecv = append(r.OperandCalleePkg, in.Intern(k.calleePkg)), append(r.OperandCalleeRecv, in.Intern(k.calleeRecv))
		r.OperandCalleeName = append(r.OperandCalleeName, in.Intern(k.calleeName))
		r.OperandPkg, r.OperandType = append(r.OperandPkg, in.Intern(k.pkg)), append(r.OperandType, in.Intern(k.typ))
	}
	ik := make([][2]string, 0, len(ifaces))
	for k := range ifaces {
		ik = append(ik, k)
	}
	sort.Slice(ik, func(i, j int) bool { return ik[i][0] < ik[j][0] || ik[i][0] == ik[j][0] && ik[i][1] < ik[j][1] })
	for _, k := range ik {
		r.IfacePkg, r.Iface = append(r.IfacePkg, in.Intern(k[0])), append(r.Iface, in.Intern(k[1]))
	}
	sk := make([]model.KeyHash, 0, len(sigs))
	for k := range sigs {
		sk = append(sk, k)
	}
	sortKeys(sk)
	r.CallSig = sk
	if err := release(); err != nil {
		return nil, err
	}
	blob := store.NewBuilder(store.KindPortion, store.NewStamps(0))
	if err := blob.Add(store.SecLinkScan, 0, 0, sc); err != nil {
		return nil, err
	}
	data, err := blob.Bytes()
	if err != nil {
		return nil, err
	}
	a, _, err := putBlob(ctx, inp.Reader, data)
	if err != nil {
		return nil, err
	}
	out := store.NewBuilder(store.KindFragment, store.NewStamps(0))
	if err := out.Add(store.SecScanOutput, 0, 0, &store.ScanOutput{Scan: a, Exports: sc.Head.Exports, Methods: sc.Head.Methods,
		Callables: callablesDigest(sc), CallableCount: uint32(len(sc.Callables.Key))}); err != nil {
		return nil, err
	}
	return out.Bytes()
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortKeys(ks []model.KeyHash) {
	sort.Slice(ks, func(i, j int) bool { return string(ks[i][:]) < string(ks[j][:]) })
}

// callablesDigest is the digest of a scan's callables' keys in unit-wide index order.
func callablesDigest(sc *model.LinkScan) model.KeyHash {
	h := &rowHash{}
	for _, k := range sc.Callables.Key {
		h.key(k)
	}
	return h.sum()
}

// withScan maps the scan a scan unit's output names, calls f with it and unmaps it: f keeps nothing of the view.
func withScan(ctx context.Context, rd store.Reader, out []byte, f func(*model.LinkScan) error) error {
	sc, release, err := openScan(ctx, rd, out)
	if err != nil {
		return err
	}
	return errors.Join(f(sc), release())
}

// scanHead reads a scan unit's output, its fixed head.
func scanHead(out []byte) (*store.ScanOutput, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecScanOutput)
	if !ok {
		return nil, fmt.Errorf("%w: link scan output without its head", store.ErrCorrupt)
	}
	var h store.ScanOutput
	return &h, b.View(i, store.SecScanOutput, &h)
}

// openScan maps the scan a scan unit's output names; release unmaps it (the view is not read after).
func openScan(ctx context.Context, rd store.Reader, out []byte) (sc *model.LinkScan, release func() error, err error) {
	h, err := scanHead(out)
	if err != nil {
		return nil, nil, err
	}
	m, err := rd.Source.Open(ctx, rd.Project, h.Scan)
	if err != nil {
		return nil, nil, &run.ToolError{Err: fmt.Errorf("opening link scan %s: %w", h.Scan, err)}
	}
	i, ok := m.First(store.SecLinkScan)
	if !ok {
		return nil, nil, errors.Join(fmt.Errorf("%w: link scan blob %s without its section", store.ErrCorrupt, h.Scan), m.Close())
	}
	sc = &model.LinkScan{}
	if err := m.View(i, store.SecLinkScan, sc); err != nil {
		return nil, nil, errors.Join(err, m.Close())
	}
	return sc, m.Close, nil
}

// callableFlags are a callable's link flags from its file class, its role, its kind and its declaration's flags. A
// callable outside code can name is Outside whatever its kind: a function literal bound to an exported name is
// callable from outside as much as a declared function (the language decides DeclOutside, never link). A callable
// the test runner calls is a test, never Outside too: the runner is what calls it, as Go's TestXxx in a _test.go
// file no other package imports (a Foundry test contract's public function, a GoogleTest body's public member, which
// the language states callable from outside, are the same).
func callableFlags(test bool, role model.CallableRole, kind model.CallableKind, decl model.DeclFlags) uint8 {
	var flags uint8
	if test {
		flags |= model.CallableTestFile
	}
	if role == model.RoleMain {
		flags |= model.CallableMain
	}
	if kind == model.CallableInitFunc || kind == model.CallablePackageInit {
		flags |= model.CallableInit
	}
	switch {
	case testRunnerRoles[role]:
		flags |= model.CallableTest
	case decl&model.DeclOutside != 0:
		flags |= model.CallableOutside
	}
	return flags
}
