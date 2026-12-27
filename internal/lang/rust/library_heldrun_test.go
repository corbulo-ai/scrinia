package rust

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// heldChainApp is heldApp depending on zzdep too: zzheld and zzdep are generated in dependency order, anyhow beside.
func heldChainApp() map[string]string {
	files := map[string]string{}
	for k, v := range heldApp {
		files[k] = v
	}
	files["Cargo.toml"] = strings.Replace(files["Cargo.toml"], "zzgone = \"0.3\"\n", "zzgone = \"0.3\"\nzzdep = \"0.2\"\n", 1)
	files["Cargo.lock"] = strings.Replace(files["Cargo.lock"], " \"zzgone\",\n", " \"zzdep\",\n \"zzgone\",\n", 1)
	return files
}

// The held crates a unit reads are generated at the run's width: the stored output is the same at width 1 and 8.
func TestHeldCratesWidthIdentical(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	files := heldChainApp()
	out := func(w int) map[string][]byte {
		l := sharedLanguage(t).WithLibraries(&lang.Libraries{Held: held})
		tr := langtest.TranslateAt(t, l, files, nil, w, viewRecord)
		require.Empty(t, tr.Errs)
		return tr.Outs
	}
	one, eight := out(1), out(8)
	require.NotEmpty(t, one)
	require.Equal(t, one, eight)
}

// A unit whose context is cancelled while its held crates are generated fails with the cancellation: it is never
// read as if the crates were refused.
func TestHeldCratesCancelled(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	l := sharedLanguage(t).WithLibraries(&lang.Libraries{Held: held})
	src := langtest.Src{}
	var lf []lang.File
	for _, p := range sortedNames(heldApp) {
		b := []byte(heldApp[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, 4)
	require.NoError(t, err)
	st := l.Steps()
	ps := st.Parse(lf, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(context.Background(), nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	rs, err := st.Resolve(context.Background(), lf, parsed, src, lim)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = rs.Units[0].Work(ctx, phasesOnly{}, nil)
	require.ErrorIs(t, err, context.Canceled)
}

// phasesOnly is a resolve unit whose work may mark its phases (on a nil profile, which records nothing) and must do
// nothing else: a cancelled unit stops before it settles a sub-unit or charges its budget.
type phasesOnly struct{ run.Unit }

func (phasesOnly) Profile() *run.Profile { return nil }

// A panic while a held crate is generated is that crate's failure, recorded like any refusal: never a crate read
// with no shapes.
func TestHeldCratePanicIsItsFailure(t *testing.T) {
	h := &heldCrate{sel: &lockPackage{Name: "zzpanic", Version: "1.0.0"}}
	h.run(context.Background(), nil) // no language: generation dereferences it
	require.ErrorContains(t, h.err, "held crate zzpanic 1.0.0: panic")
	require.Nil(t, h.sc)
}

// The generation reads only what the library's module tree reaches for the target: a module another platform
// compiles, a file no module declares, and the crate's tests are never read — here they cannot be (unreadable), and
// the crate generates all the same.
func TestHeldCrateUnreachedNotRead(t *testing.T) {
	dir := t.TempDir()
	for p, c := range map[string]string{
		"Cargo.toml":       "[package]\nname = \"zzbig\"\nversion = \"1.0.0\"\nedition = \"2021\"\n",
		"src/lib.rs":       "pub mod used;\n#[cfg(windows)]\nmod other;\n",
		"src/used.rs":      "pub fn f() {}\n",
		"src/other.rs":     "pub fn g() {}\n",
		"src/orphan.rs":    "pub fn h() {}\n",
		"tests/it.rs":      "#[test]\nfn t() {}\n",
		"benches/bench.rs": "fn main() {}\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644))
	}
	for _, p := range []string{"src/other.rs", "src/orphan.rs", "tests/it.rs", "benches/bench.rs"} {
		require.NoError(t, os.Chmod(filepath.Join(dir, p), 0))
	}
	t.Cleanup(func() {
		for _, p := range []string{"src/other.rs", "src/orphan.rs", "tests/it.rs", "benches/bench.rs"} {
			_ = os.Chmod(filepath.Join(dir, p), 0o644)
		}
	})
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	require.NoError(t, err)
	paths, err := sourceFiles(dir, dir)
	require.NoError(t, err)
	l := sharedLanguage(t)
	deps := map[string]*surface{}
	for name, c := range l.shapes.std {
		deps[name] = c.surface
	}
	sc, err := l.crateShape(context.Background(), dir, readManifest(manifestName, raw), paths, "zzbig", deps)
	require.NoError(t, err)
	var read []string
	for _, f := range sc.files {
		read = append(read, f.Path)
	}
	require.ElementsMatch(t, []string{"src/lib.rs", "src/used.rs", "Cargo.toml"}, read)
}

// A generated held crate's method lookup indexes are built: its inherent method is found by name, as a shape loaded
// from a record has it (an inherent method of a dependency's type wins over a trait method of the repository's impl on
// that type, so a call of it must not be read as the trait's).
func TestHeldCrateMethodsIndexed(t *testing.T) {
	dir := t.TempDir()
	for p, c := range map[string]string{
		"Cargo.toml": "[package]\nname = \"zzdb\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub struct Tx;\n\nimpl Tx {\n    pub fn commit(self) {}\n}\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644))
	}
	raw, err := os.ReadFile(filepath.Join(dir, manifestName))
	require.NoError(t, err)
	paths, err := sourceFiles(dir, dir)
	require.NoError(t, err)
	l := sharedLanguage(t)
	deps := map[string]*surface{}
	for name, c := range l.shapes.std {
		deps[name] = c.surface
	}
	sc, err := l.crateShape(context.Background(), dir, readManifest(manifestName, raw), paths, "zzdb", deps)
	require.NoError(t, err)
	require.Len(t, sc.env.byName["commit"], 1)
}
