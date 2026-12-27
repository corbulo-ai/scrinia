package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCallbackPackagesOfNamedWiring: the packages a link unit calling into a package reads beyond its own code are
// those declaring a method a rule of its callees has the library call, by a summary's callback or by a wiring
// registration that names the interface methods it calls on the handler (MethodsNamed). The Cosmos SDK's
// module.NewManager calls appmodule's HasBeginBlocker.BeginBlock on the modules it is handed: link resolves that
// method in cosmossdk.io/core/appmodule (registeredMethods, callbackMethod), and before, a unit calling NewManager but
// naming nothing of appmodule failed ("link looked up names in cosmossdk.io/core/appmodule, outside its touches").
func TestCallbackPackagesOfNamedWiring(t *testing.T) {
	handler := Arg(0)
	p := &Package{ID: 9, Name: "sdk", Entries: []Entry{
		{Callee: Fn("example.com/sdk/module", "NewManager"), Source: "rule 1", Wiring: []Wiring{{Kind: WireRegister, Handler: &handler, Rest: true,
			Entry: model.EntryBlockHook, Methods: &MethodFilter{Form: MethodsNamed, Calls: []Callee{
				M("example.com/core/appmodule", "HasBeginBlocker", "BeginBlock"),
				M("example.com/sdk/module", "HasName", "Name"), // the callee's own package: no other package
			}}}}},
		{Callee: Fn("example.com/fmt", "Print"), Source: "rule 2", Summary: &Summary{Params: 1,
			Callbacks: []Callback{{Function: Arg(0), Method: &Callee{Pkg: "example.com/text", Recv: "Stringer", Name: "String"}, When: WhenNow}}}},
	}}
	c, err := New(p)
	require.NoError(t, err)
	require.Equal(t, []string{"example.com/core/appmodule"}, c.CallbackPackages("example.com/sdk/module"))
	require.Equal(t, []string{"example.com/text"}, c.CallbackPackages("example.com/fmt"))

	// InputMethods: per callee, the methods its rules run on an input (callbacks' and wiring's named ones, the
	// callee's own package's too), each once; none for a callee no rule names (link resolves each on the
	// operand's type's method set, and touches the package declaring it there)
	require.Equal(t, []Callee{M("example.com/core/appmodule", "HasBeginBlocker", "BeginBlock"), M("example.com/sdk/module", "HasName", "Name")},
		c.InputMethods(Fn("example.com/sdk/module", "NewManager")))
	require.Equal(t, []Callee{M("example.com/text", "Stringer", "String")}, c.InputMethods(Fn("example.com/fmt", "Print")))
	require.Empty(t, c.InputMethods(Fn("example.com/fmt", "Println")))
}

// TestInputMethodsOfNamesFilter: a names filter's names (MethodsNames: NestJS's @UseGuards(G) runs canActivate
// on an instance of the class it is handed, G's own method or one G inherits) are among the callee's input methods,
// each a Callee of the name alone: link reads the name on the class's chain of bases (registeredNames), and the link
// unit touches each package of that chain (memberPackages). They name no package of their own to read.
func TestInputMethodsOfNamesFilter(t *testing.T) {
	handler := Arg(0)
	p := &Package{ID: 9, Name: "web", Entries: []Entry{
		{Callee: Fn("example.com/web", "UseGuards"), Source: "rule 1", Summary: &Summary{Params: 1, Variadic: true},
			Wiring: []Wiring{{Kind: WireUse, Handler: &handler, Rest: true, Target: true, Scope: UseDecorated,
				Methods: &MethodFilter{Form: MethodsNames, Names: []string{"canActivate"}}}}},
	}}
	c, err := New(p)
	require.NoError(t, err)
	require.Equal(t, []Callee{{Name: "canActivate"}}, c.InputMethods(Fn("example.com/web", "UseGuards")))
	require.Empty(t, c.CallbackPackages("example.com/web"))
}
