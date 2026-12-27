package memgraph_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_fieldsPerObject: a field's place is keyed by the object holding it (owner 2026-12-15, "fields are per
// object"; a large project's OpTxDeps.GetCallOpts: 71 literals each setting their own closure, 205 calls through a
// parameter, each told about ~76 callees under one place per declaration). Each call through a parameter runs the
// closure of the one literal that reaches it; a helper reached by two literals runs both; a field written after the
// allocation (depsC) is that object's; a struct local whose address the source takes (&d) is its objects.
func TestValueFlow_fieldsPerObject(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldsPerObject")
	for at, want := range map[string][]string{
		"useA:18":   {"depsA.func1"},
		"useB:19":   {"depsB.func1"},
		"useC:20":   {"depsC.func1"},
		"shared:21": {"depsA.func1", "depsB.func1"},
		"runA:27":   {"depsA.func1"},
		"runB:34":   {"depsB.func1"},
		"runC:40":   {"depsC.func1"},
		"useD:50":   {"runD.func1"}, // the storage's address the source takes (&d): its objects
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_fieldsPerObjectCopy: a struct value's copy (a local or parameter held by value) is the object it
// copies: a read through a copy reads the object's place, and a write to a copy is a write to the object (writesCopy
// reads fb, which Go's copy would not hold: sound, one identity per object). A promoted field is read through the
// embedded struct held in place: the objects stored in the embedding object's field (Outer.Deps), so o.Get() runs fe.
func TestValueFlow_fieldsPerObjectCopy(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldsPerObjectCopy")
	for at, want := range map[string][]string{
		"viaCopy:20":    {"fa"},
		"writesCopy:26": {"fb", "fc"},
		"other:29":      {"fd"},
		"promoted:31":   {"fe"},
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
		require.False(t, s.PerDecl, at)
	}
}

// TestValueFlow_fieldsPerObjectUnknown: a read on an object outside code may pass (Use's parameter) reads the field's
// per-declaration place, every write of it, and the record says so (SitePerDecl); a write on one (Set's) reaches
// every object's place, and so does a struct stored through a pointer (Three's `*p = Deps{Get: fd}`): call and
// callTwo, each reached by its own objects, read their writes and those. The field is exported in a library package:
// its writers are outside code too (Open).
func TestValueFlow_fieldsPerObjectUnknown(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldsPerObjectUnknown")
	for at, want := range map[string][]string{
		"Use:12":     {"fa", "fb", "fc", "fd"},
		"call:16":    {"fa", "fc", "fd"},
		"callTwo:18": {"fb", "fc", "fd"},
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonOutsideCode, s.Why, at)
		require.Equal(t, want, s.Callees, at)
		require.Equal(t, at == "Use:12", s.PerDecl, at)
	}
}

// TestValueFlow_fieldsPerObjectAnon: a field of an anonymous struct type is keyed by the object holding it, as a
// declared field is.
func TestValueFlow_fieldsPerObjectAnon(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldsPerObjectAnon")
	for at, want := range map[string][]string{"runA:6": {"fa"}, "runB:7": {"fb"}} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_fieldsPerObjectMemberCopy: `Hooks { run: c, ..base }` copies base's done (b) into h and writes run
// itself (c): use_it's (h.run)(1) runs c alone, never base's a; use_done's (h.done)(2) runs b.
func TestValueFlow_fieldsPerObjectMemberCopy(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldsPerObjectMemberCopy")
	for at, want := range map[string][]string{"use_it:5": {"c"}, "use_done:6": {"b"}} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_fieldOfEmptyName: a property under the empty-string key (a gettext catalog's header, Sentry's
// catalog[”]) is a field whose symbol has no name: the run keys it as any field and completes (it read the name of
// every field op and failed on this one).
func TestValueFlow_fieldOfEmptyName(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldOfEmptyName")
	s := vfAt(t, sites, model.ValueSiteCall, "setLocale:9")
	require.NotEqual(t, model.ReasonInvalid, s.Why, "plural is read from a parameter outside code passes")
}

// TestValueFlow_zeroValuedField: a field of an object the program constructs starts as its zero value: never's x.h is
// never written on its object, so the call through it runs nothing (only nil: the call panics), closed; once writes a
// before the call, so it runs a. Before, never's call was empty and opened (NotBuilt): no nil reached it.
func TestValueFlow_zeroValuedField(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "zeroField")
	s := vfAt(t, sites, model.ValueSiteCall, "never:9")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Empty(t, s.Callees)
	s = vfAt(t, sites, model.ValueSiteCall, "once:15")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"a"}, s.Callees)
}

// TestValueFlow_literalPropertyReachesCalledDeclaration: an object literal of no stated type holding a function under
// a property name (run's `{show: true, onHide: hide}`) handed where a type declaring that name is expected (modal's
// props: Props): a call through the declaration's member (props.onHide()) may run it. Its per-declaration place holds
// hide, read as such (PerDecl: which object's property is not told apart), and stays open (Props is exported: outside
// code may hand any object of its shape). Before, the literal's property reached no place: the call named nothing.
func TestValueFlow_literalPropertyReachesCalledDeclaration(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "tsPropertyCallback")
	s := vfAt(t, sites, model.ValueSiteCall, "modal:7")
	require.Equal(t, []string{"hide"}, s.Callees)
	require.True(t, s.PerDecl)
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_literalPropertyStaysInItsLanguage: an object literal's property (m.ts's `{handler: quiet}`) lands in
// the declared members of its name its own language's calls read (H.handler: use's h.handler() names quiet), never in
// another language's declaration of the same name: m.go's x[0].handler(), read through t.handler's per-declaration
// place, runs hi alone, closed. Before, it also named quiet (ca4: TypeScript literals reached Go fields of their
// names).
func TestValueFlow_literalPropertyStaysInItsLanguage(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "propertyAcrossLanguages")
	s := vfAt(t, sites, model.ValueSiteCall, "call:7")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hi"}, s.Callees)
}
