package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A member rule names its type, states a label, a wiring or an input source of a defined kind, a wiring with no
// argument and a catalogue basis; one member has one rule. Its digest is recorded under the member's key.
func TestMemberRules(t *testing.T) {
	env := Member{Pkg: "scope", Type: "Env", Name: ""}
	exact := Member{Pkg: "scope", Type: "Env", Name: "HOME"}
	c, err := New(&Package{ID: 9, Name: "lib", Members: []MemberRule{
		MemberOf(env, MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Wiring: []Wiring{{Kind: WireConfigEnv, KeyIsMember: true}}}),
		MemberOf(exact, MemberRule{Input: model.InputEnv}),
	}})
	require.NoError(t, err)
	require.NotEqual(t, model.KeyHash{}, c.Digest(Key(env.String())))
	require.NotEqual(t, c.Digest(Key(env.String())), c.Digest(Key(exact.String())))
	tests := []struct {
		name string
		m    Member
		r    MemberRule
		err  string
	}{
		{"a wiring with an argument", env, MemberRule{Wiring: []Wiring{{Kind: WireConfigEnv, Path: &Endpoint{Kind: model.PositionArg}}}}, "no arguments"},
		{"a basis of another kind", env, MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Basis: model.BasisTyped}, "basis"},
		{"nothing stated", env, MemberRule{}, "states a label, a wiring or an input source"},
		{"an undefined input source", env, MemberRule{Input: 200}, "undefined input source"},
		{"no type", Member{Pkg: "scope"}, MemberRule{Input: model.InputEnv}, "names its type's module and name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(&Package{ID: 9, Name: "lib", Members: []MemberRule{MemberOf(tt.m, tt.r)}})
			require.ErrorContains(t, err, tt.err)
		})
	}
	_, err = New(&Package{ID: 9, Name: "lib", Members: []MemberRule{MemberOf(env, MemberRule{Input: model.InputEnv}), MemberOf(env, MemberRule{Input: model.InputEnv})}})
	require.ErrorIs(t, err, ErrDuplicate)
}

// File rules are keyed per required dependency by their content, whatever the order of the packages stating them;
// an invalid file rule is reported.
func TestFileRuleDigests(t *testing.T) {
	rule := func(root string) FileRule {
		return FileConvention(FileRule{Requires: "next", Roots: []string{root}, Index: "index", Exts: []string{".ts"},
			Exports: []FileExport{{Name: "default", Method: model.MethodAny}}, Entry: model.EntryHTTPRoute})
	}
	p1 := &Package{ID: 1, Name: "a", Files: []FileRule{rule("pages/api")}}
	p2 := &Package{ID: 2, Name: "b", Files: []FileRule{rule("app")}}
	ab, err := New(p1, p2)
	require.NoError(t, err)
	ba, err := New(p2, p1)
	require.NoError(t, err)
	require.NotEqual(t, model.KeyHash{}, ab.Digest(Key("files:next")))
	require.Equal(t, ab.Digest(Key("files:next")), ba.Digest(Key("files:next")))
	require.Len(t, ab.files, 2)
	bad := rule("app")
	bad.Exports = []FileExport{{Name: "GET"}}
	_, err = New(&Package{ID: 1, Name: "a", Files: []FileRule{bad}})
	require.ErrorContains(t, err, "export 0 names its export and request method")
}

// A site state names its value and setter as results, its initial value and reducer as inputs, and an InitSetter
// names the argument its initialiser receives.
func TestSiteStateValidation(t *testing.T) {
	a0, r0 := Arg(0), Res(0)
	pkg := func(st SiteState) *Package {
		return &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Summary: &Summary{Params: 1, NResults: 1,
			SiteStates: []SiteState{st}}})}}
	}
	setter := r0.Elem()
	tests := []struct {
		name string
		st   SiteState
		err  string
	}{
		{"a state hook", SiteState{Init: &a0, Lazy: true, Value: Endpoint{Kind: model.PositionResult, Field: "0"}, Setter: &setter}, ""},
		{"a value that is an input", SiteState{Value: a0}, "its value is a result of the call"},
		{"an initial value that is a result", SiteState{Init: &r0, Value: r0}, "its initial value is an input, not result 0"},
		{"a lazy value without its function", SiteState{Lazy: true, Value: r0}, "a lazy initial value names the function"},
		{"an InitSetter without init args", SiteState{Init: &a0, Value: r0, InitSetter: true}, "InitSetter"},
		{"a hook and a getter", SiteState{Value: r0, Hook: true, Getter: true}, "not both"},
		{"a condition that is no form", SiteState{Value: r0, If: Arity(r0, FormPassed)}, "whole argument"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(pkg(tt.st))
			if tt.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.err)
		})
	}
}

// A wiring's condition is an argument form; a member key is only a member rule's; a wiring conditioned on a form,
// naming the last function argument, or of a kind with no stored form is one derive across refuses (Deferred).
func TestWiringForms(t *testing.T) {
	a0, a1 := Arg(0), Arg(1)
	pkg := func(w Wiring) *Package {
		return &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Summary: &Summary{Params: 2, NResults: 1}, Wiring: []Wiring{w}})}}
	}
	tests := []struct {
		name string
		w    Wiring
		err  string
	}{
		{"a wiring on a form", Wiring{Kind: WireRoute, Handler: &a1, If: Arity(a1, FormPassed)}, ""},
		{"a wiring on a comparison", Wiring{Kind: WireRoute, If: &Condition{Subject: a0, Operator: "=="}}, "argument form"},
		{"a wiring on a form outside the signature", Wiring{Kind: WireRoute, If: Arity(Arg(2), FormPassed)}, "outside 2 parameters"},
		{"a member key on a call", Wiring{Kind: WireConfigEnv, KeyIsMember: true}, "not by the member read"},
		{"no kind", Wiring{}, "undefined wiring kind 0"},
		{"a kind past the last", Wiring{Kind: WireModel + 1}, "undefined wiring kind"},
		{"a prefix on a decorated class", Wiring{Kind: WirePrefix, Path: &a0, Target: true}, ""},
		{"a registration of an entry kind", Wiring{Kind: WireRegister, Handler: &a1, Entry: model.EntryConsumer}, ""},
		{"a registration of no entry kind (no entry)", Wiring{Kind: WireRegister, Path: &a0, Handler: &a1}, ""},
		{"a registration of an undefined entry kind", Wiring{Kind: WireRegister, Handler: &a1, Entry: model.EntryProposer + 1}, "undefined entry kind"},
		{"an entry kind on a route", Wiring{Kind: WireRoute, Handler: &a1, Entry: model.EntryTest}, "only a registration names an entry kind"},
		{"methods by prefix", Wiring{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "Test"}}, ""},
		{"methods by shape, keyed by type", Wiring{Kind: WireRegister, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsShape, Shape: model.ShapeArgsReply, Key: KeyType}}, ""},
		{"methods through an interface", Wiring{Kind: WireRegister, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsNamed, Calls: []Callee{M("lib", "Job", "Run")}}}, ""},
		{"a method filter on a route", Wiring{Kind: WireRoute, Handler: &a1, Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "T"}},
			"a method filter names the methods of a registration's, a held route's or a decorator middleware's handler"},
		{"methods by name on a held route", Wiring{Kind: WireRoute, Held: true, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsNames, Names: []string{"get", "post"}}}, ""},
		{"a held route's methods by prefix", Wiring{Kind: WireRoute, Held: true, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "T"}}, "each the route of the request method its name names"},
		{"a names filter with no names", Wiring{Kind: WireRoute, Held: true, Handler: &a1, Methods: &MethodFilter{Form: MethodsNames}},
			"states its names only"},
		{"names on a prefix filter", Wiring{Kind: WireRegister, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "T", Names: []string{"get"}}}, "only a names filter states names"},
		{"a prefix filter with no prefix", Wiring{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{Form: MethodsPrefix}}, "prefix only"},
		{"an undefined shape", Wiring{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{Form: MethodsShape, Shape: 1 << 7}}, "defined shape"},
		{"a named method with no interface", Wiring{Kind: WireRegister, Handler: &a1,
			Methods: &MethodFilter{Form: MethodsNamed, Calls: []Callee{Fn("lib", "Run")}}}, "its package, interface and name"},
		{"no form", Wiring{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{}}, "undefined method form"},
		{"a chain on a use", Wiring{Kind: WireUse, Handler: &a1, Chain: true}, "a chain is a route's"},
		{"a chain of a variadic rest", Wiring{Kind: WireRoute, Handler: &a1, Rest: true, Chain: true}, "a chain is a route's"},
		{"an optional path with no handler after it", Wiring{Kind: WireUse, Path: &a0, Handler: &a0, Rest: true, OptionalPath: true},
			"an optional path is a use's"},
		{"an error arity on a plain route", Wiring{Kind: WireRoute, Handler: &a1, ErrorParams: 4}, "an error-handler arity"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(pkg(tt.w))
			if tt.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.err)
		})
	}
	// One call's method rows are told apart by how link found them and by the operand: a second filter of a form on
	// one handler, or a summary callback of a method on a handler a named filter covers, is refused.
	two := &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Wiring: []Wiring{
		{Kind: WireRegister, Handler: &a0, Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "Test"}},
		{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{Form: MethodsShape, Shape: model.ShapeArgsReply}}}})}}
	_, err := New(two)
	require.ErrorContains(t, err, "a second method filter")
	both := &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{
		Summary: &Summary{Params: 2, Callbacks: []Callback{{Function: a1, Method: &Callee{Pkg: "lib", Recv: "Job", Name: "Run"}, When: WhenRepeated}}},
		Wiring:  []Wiring{{Kind: WireRegister, Handler: &a1, Methods: &MethodFilter{Form: MethodsNamed, Calls: []Callee{M("lib", "Job", "Run")}}}}})}}
	_, err = New(both)
	require.ErrorContains(t, err, "a summary callback of a method on the handler a named filter covers")
	lf := LastFunc()
	for _, w := range []Wiring{{Kind: WireServe, Handler: &lf}, {Kind: WireRoute, Handler: &a1, If: Arity(a1, FormPassed)},
		{Kind: WirePrefix}, {Kind: WireProvide}, {Kind: WireInject}, {Kind: WireModel},
		{Kind: WireRegister, Target: true, Handler: &a0}, {Kind: WireConfigEnv, KeyIsMember: true}} {
		require.True(t, w.Deferred(true), "%+v", w)
	}
	// F1/F8: a route's chain, a use's optional prefix and an error-handler arity have their stored form; so
	// has a decorator factory's registration of the declaration it decorates
	for _, w := range []Wiring{{Kind: WireRoute, Handler: &a1}, {Kind: WireRoute, Path: &a0, Handler: &a1, Chain: true, ErrorParams: 4},
		{Kind: WireUse, Path: &a0, Handler: &a1, Rest: true, OptionalPath: true, ErrorParams: 4}, {Kind: WireRegister, Target: true}} {
		require.False(t, w.Deferred(true), "%+v", w)
		require.False(t, w.Deferred(false), "%+v", w)
		_, err := New(pkg(w))
		require.NoError(t, err)
	}
	require.False(t, Wiring{Kind: WireMatch, MethodArg: &a1}.Deferred(true))
	// a decorator's route: held when a router's method makes it (its receiver is the router: Flask's @app.route) and
	// when a free decorator does (NestJS @Get: its prefix is the decorated class's @Controller's, a class's prefix
	// held too); so is a prefix of a router's (setGlobalPrefix: an ItemPrefix), not one naming no router
	require.False(t, Wiring{Kind: WireRoute, Path: &a1, Target: true}.Deferred(true))
	require.False(t, Wiring{Kind: WireRoute, Path: &a1, Target: true}.Deferred(false))
	require.False(t, Wiring{Kind: WirePrefix, Path: &a0, Target: true}.Deferred(false))
	require.False(t, Wiring{Kind: WirePrefix, Path: &a0, Handler: &a1}.Deferred(true))
	require.True(t, Wiring{Kind: WirePrefix, Path: &a0}.Deferred(true))
	require.True(t, Wiring{Kind: WireUse, Handler: &a1, Target: true}.Deferred(true), "a decorator's middleware: no stored form yet")
}

// A file convention spells routes from directory segments: groups and slots dropped, brackets as parameters and
// catch-alls, the index stem as its directory; files outside the roots, of other extensions or stems, or below a
// private segment are not routes.
func TestFileRuleRoute(t *testing.T) {
	segs := []SegmentForm{{Open: "[[...", Close: "]]", Kind: SegmentOptionalCatchAll}, {Open: "[...", Close: "]", Kind: SegmentCatchAll},
		{Open: "[", Close: "]", Kind: SegmentParam}, {Open: "(", Close: ")", Kind: SegmentDrop}, {Open: "@", Kind: SegmentDrop}}
	stemmed := &FileRule{Roots: []string{"src/app", "app"}, Stems: []string{"route"}, Private: "_", Exts: []string{".ts", ".mjs"}, Segments: segs}
	every := &FileRule{Roots: []string{"pages/api"}, Index: "index", Private: "_", Exts: []string{".ts"}, Segments: segs}
	tests := []struct {
		rule      *FileRule
		rel, want string
		ok        bool
	}{
		{stemmed, "app/route.ts", "/", true},
		{stemmed, "app/users/[id]/route.ts", "/users/:id", true},
		{stemmed, "src/app/(admin)/@modal/docs/[...slug]/route.mjs", "/docs/*slug", true},
		{stemmed, "app/shop/[[...rest]]/route.ts", "/shop/*rest?", true},
		{stemmed, "app/users/page.ts", "", false},
		{stemmed, "app/users/route.css", "", false},
		{stemmed, "app/_lib/route.ts", "", false},
		{stemmed, "lib/app/route.ts", "", false},
		{every, "pages/api/index.ts", "/", true},
		{every, "pages/api/users/[id].ts", "/users/:id", true},
		{every, "pages/api/_middleware.ts", "", false},
		{every, "pages/apis/x.ts", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.rel, func(t *testing.T) {
			got, ok := tt.rule.Route(tt.rel)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}
}

// A member rule is found by its exact member, or by its type's every-member rule; another type's member is a miss.
func TestMemberLookup(t *testing.T) {
	env := Member{Pkg: "scope", Type: "Env", Name: ""}
	exact := Member{Pkg: "scope", Type: "Env", Name: "HOME"}
	p := &Package{ID: 9, Name: "lib", Members: []MemberRule{
		MemberOf(env, MemberRule{Labels: []model.LabelKind{model.LabelEnvRead}, Wiring: []Wiring{{Kind: WireConfigEnv, KeyIsMember: true}}}),
		MemberOf(exact, MemberRule{Input: model.InputEnv}),
	}}
	c, err := New(p)
	require.NoError(t, err)
	tests := []struct {
		name string
		m    Member
		want *Member
	}{
		{"any member of the type", Member{Pkg: "scope", Type: "Env", Name: "PORT"}, &env},
		{"a member's own rule first", exact, &exact},
		{"another type's member", Member{Pkg: "scope", Type: "Other", Name: "PORT"}, nil},
		{"the same type name in another module", Member{Pkg: "other", Type: "Env", Name: "PORT"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := c.Member(tt.m)
			if tt.want == nil {
				require.Nil(t, r)
				return
			}
			require.NotNil(t, r)
			require.Equal(t, *tt.want, r.Member)
		})
	}
}

// A root's own route prefix leads every route the convention spells below it.
func TestFileRulePrefix(t *testing.T) {
	r := &FileRule{Roots: []string{"src/pages/api", "pages/api"}, Prefix: "/api", Index: "index", Exts: []string{".ts"},
		Segments: []SegmentForm{{Open: "[...", Close: "]", Kind: SegmentCatchAll}, {Open: "[", Close: "]", Kind: SegmentParam}}}
	for rel, want := range map[string]string{
		"pages/api/index.ts": "/api", "pages/api/users/[id].ts": "/api/users/:id", "src/pages/api/proposals/[...slug].ts": "/api/proposals/*slug",
	} {
		got, ok := r.Route(rel)
		require.True(t, ok, rel)
		require.Equal(t, want, got, rel)
	}
}

// A table rule lists a callable under a key member of the same object, or names the table; a registration hands a
// table over only without a method filter. Each refusal names what is wrong.
func TestTableRules(t *testing.T) {
	row := Member{Pkg: "lib", Type: "Desc", Name: "Handler"}
	tests := []struct {
		name string
		rule TableRule
		err  string
	}{
		{"a row under a key", TableOf(row, TableRule{Key: "Name"}), ""},
		{"a name", TableOf(Member{Pkg: "lib", Type: "Svc", Name: "ServiceName"}, TableRule{Name: true}), ""},
		{"a key word", TableOf(row, TableRule{Key: "Use", KeyWord: true}), ""},
		{"neither key nor name", TableOf(row, TableRule{}), "a callable listed under a key member, or the table's name"},
		{"both key and name", TableOf(row, TableRule{Key: "Name", Name: true}), "a callable listed under a key member, or the table's name"},
		{"a key word without a key", TableOf(row, TableRule{Name: true, KeyWord: true}), "a key word needs a key member"},
		{"no member name", TableOf(Member{Pkg: "lib", Type: "Desc"}, TableRule{Key: "Name"}), "names its member's package, type and name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(&Package{ID: 9, Name: "lib", Tables: []TableRule{tt.rule}})
			if tt.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.err)
		})
	}
	_, err := New(&Package{ID: 9, Name: "lib", Tables: []TableRule{TableOf(row, TableRule{Key: "Name"}), TableOf(row, TableRule{Key: "Name"})}})
	require.ErrorIs(t, err, ErrDuplicate)
	a0, a1 := Arg(0), Arg(1)
	_, err = New(&Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Wiring: []Wiring{{Kind: WireRegister, Table: &a0,
		Handler: &a1, Methods: &MethodFilter{Form: MethodsPrefix, Prefix: "T"}}}})}})
	require.ErrorContains(t, err, "a table is handed over by a registration that names no methods")
}
