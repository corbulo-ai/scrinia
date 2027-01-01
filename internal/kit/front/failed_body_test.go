package front_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// oneTree is a language whose program is one file of the given callables.
type oneTree struct{ funcs []*ctree.Func }

func (oneTree) ID() model.LanguageID                         { return 250 }
func (oneTree) Name() string                                 { return "one" }
func (oneTree) Package() string                              { return "one/program" }
func (oneTree) Code() ([32]byte, error)                      { return [32]byte{250}, nil }
func (oneTree) Emitter() []byte                              { return nil }
func (oneTree) Claims(string) bool                           { return true }
func (oneTree) Compiled(string) bool                         { return true }
func (oneTree) Rows() []translate.Row                        { return []translate.Row{{No: 1, Name: "function"}} }
func (oneTree) Runtime(string) bool                          { return false }
func (oneTree) EntryRuns(model.CallableRole) model.EntryRuns { return model.RunsUnstated }
func (oneTree) Profile() model.Profile                       { return model.Profile{} }
func (oneTree) FunctionRow() uint16                          { return 1 }
func (oneTree) Access() model.DeclaredAccess                 { return model.DeclaredAccessNone }
func (oneTree) Classify(string, []byte) (lang.Classification, error) {
	return lang.Classification{Class: model.CodeClassSource, Role: lang.RoleSource}, nil
}
func (oneTree) Emit(context.Context, string, string) ([]byte, error) { return []byte("x"), nil }
func (l oneTree) Trees([]front.Output) ([]*ctree.File, error) {
	return []*ctree.File{{Path: "a.one", Funcs: l.funcs}}, nil
}

// TestOneFaultOneFunction: a callable the language could not translate, one the lowering refuses and one it panics on
// are each stored as a body that says it is missing, and named with the reason; every other callable of the file keeps
// its own.
func TestOneFaultOneFunction(t *testing.T) {
	at := func(n uint32) ctree.Site { return ctree.Site{Start: n, End: n + 1} }
	fn := func(name string, n uint32, body *ctree.Stmt, err error) *ctree.Func {
		return &ctree.Func{Name: name, Kind: model.CallableFunction, Site: at(n), Body: body, Err: err, Result: ctree.Void()}
	}
	ret := func() *ctree.Stmt { return &ctree.Stmt{Kind: ctree.StmtReturn} }
	l, err := front.New(oneTree{funcs: []*ctree.Func{
		fn("before", 0, ret(), nil),
		fn("untranslated", 1, ret(), errors.New("no such node")),
		fn("refused", 2, &ctree.Stmt{Kind: ctree.StmtContinue, Name: "gone"}, nil),
		fn("panics", 3, &ctree.Stmt{Kind: ctree.StmtLocal}, nil),
		fn("after", 4, ret(), nil),
	}})
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{"a.one": "abcdefgh"}, func([]byte) (struct{}, error) { return struct{}{}, nil })
	require.Len(t, tr.Bodies, 5, "every callable is stored")
	for _, name := range []string{"before", "after"} {
		require.Contains(t, tr.Bodies, name)
		require.Empty(t, tr.Bodies[name].Opaques.Kind, name)
	}
	for _, name := range []string{"untranslated", "refused", "panics"} {
		require.Contains(t, tr.Bodies, name)
		require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, tr.Bodies[name].Ops.Kind, name)
		require.Equal(t, []model.Reason{model.ReasonInternalFailure}, tr.Bodies[name].Opaques.Reason, name)
	}
	require.Len(t, tr.Files, 1, "the file's declarations stand")
	require.Len(t, tr.Errs, 3)
	require.Contains(t, tr.Errs[0], "no such node")
	require.Contains(t, tr.Errs[1], "refused: continue outside a loop")
	require.Contains(t, tr.Errs[2], "panic: ")
}
