package rust

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// holdCrate writes a held crate version's source and its VERIFIED (the lock checksum it was verified against).
func holdCrate(t *testing.T, held, name, version, checksum string, files map[string]string) {
	t.Helper()
	dir, err := lang.HeldDir(held, ecosystem, name, version)
	require.NoError(t, err)
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644))
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, lang.HeldVerified), []byte(checksum+"\n"), 0o644))
}

func sum(c string) string { return strings.Repeat(c, 64) }

// heldApp is a package depending on three registry crates its Cargo.lock locks: zzheld 0.1.0 (which depends on
// zzdep 0.2.0), anyhow 1.0.100 (a version the embedded stubs hold) and zzgone 0.3.0 (held nowhere, no stub).
var heldApp = map[string]string{
	"Cargo.toml": "[package]\nname = \"app\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nzzheld = \"0.1\"\nanyhow = \"1\"\nzzgone = \"0.3\"\n",
	"Cargo.lock": "version = 4\n\n" +
		"[[package]]\nname = \"anyhow\"\nversion = \"1.0.100\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + sum("a") + "\"\n\n" +
		"[[package]]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\n \"anyhow\",\n \"zzgone\",\n \"zzheld\",\n]\n\n" +
		"[[package]]\nname = \"zzdep\"\nversion = \"0.2.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + sum("d") + "\"\n\n" +
		"[[package]]\nname = \"zzgone\"\nversion = \"0.3.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + sum("e") + "\"\n\n" +
		"[[package]]\nname = \"zzheld\"\nversion = \"0.1.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + sum("b") + "\"\n" +
		"dependencies = [\n \"zzdep\",\n]\n",
	"src/lib.rs": "use zzheld::f;\nuse zzheld::g;\nuse anyhow::Context;\nuse zzheld::generated;\nuse zzheld::Derived;\nuse zzgone::h;\n",
}

// holdApp holds heldApp's crates: zzheld re-exports a::f and its dependency's g, includes a file its build script
// would write (include!(OUT_DIR)) and derives with a procedural macro; anyhow 1.0.100 is held with source of its own,
// declaring Context in a module ctx the stub does not have.
func holdApp(t *testing.T, held string) {
	t.Helper()
	holdCrate(t, held, "zzheld", "0.1.0", sum("b"), map[string]string{
		"Cargo.toml": "[package]\nname = \"zzheld\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nzzdep = \"0.2\"\nzzmacros = \"0.1\"\n",
		"build.rs":   "fn main() { std::fs::write(std::env::var(\"OUT_DIR\").unwrap() + \"/gen.rs\", \"pub fn generated() {}\").unwrap(); }\n",
		"src/lib.rs": "pub mod a {\n    pub fn f() -> u32 {\n        1\n    }\n}\npub use a::f;\npub use zzdep::g;\n" +
			"include!(concat!(env!(\"OUT_DIR\"), \"/gen.rs\"));\n#[derive(zzmacros::Made)]\npub struct Derived;\n",
	})
	holdCrate(t, held, "zzdep", "0.2.0", sum("d"), map[string]string{
		"Cargo.toml": "[package]\nname = \"zzdep\"\nversion = \"0.2.0\"\nedition = \"2021\"\n",
		"src/lib.rs": "pub fn g() {}\n",
	})
	holdCrate(t, held, "anyhow", "1.0.100", sum("a"), map[string]string{
		"Cargo.toml": "[package]\nname = \"anyhow\"\nversion = \"1.0.100\"\nedition = \"2018\"\n",
		"src/lib.rs": "pub mod ctx {\n    pub trait Context {}\n}\npub use ctx::Context;\n",
	})
}

// declLines are the decl lines of the translated checkout's fragments, sorted.
func declLines(t *testing.T, l *Language, files map[string]string) []string {
	t.Helper()
	tr := langtest.Translate(t, l, files, viewRecord)
	require.Empty(t, tr.Errs)
	var got []string
	for path, f := range tr.Files {
		got = append(got, linesOf(fragmentLines(path, f), "decl")...)
	}
	sort.Strings(got)
	return got
}

// A registry dependency whose locked version is held is read from its held source (Cargo.lock's version, generated
// by the stubs' own walk): zzheld's f resolves to its declaring module a; its re-export of its own dependency's g
// names zzdep, which the held directory holds but this repository does not depend on — the run reads only the plan's
// held crates, so whatever else a shared held directory holds changes nothing: g stays open (TestHeldCrateDependency
// is the same repository depending on zzdep too); anyhow, which the embedded stubs hold at the
// locked version, is read from the held source all the same — real source wins: Context is ctx::Context. Nothing of
// a crate is run: the function its build script would write (include! of OUT_DIR) is no declaration — a name the
// crate does not declare may come from that unexpanded macro, so it is Open UnexpandedMacro, never missing — and
// what its procedural macro would derive is not there either; the struct is, as written. zzgone, held nowhere with
// no stub, stays open. Without the held directory the same imports read the stub (anyhow) or nothing.
func TestHeldCrateDeclarations(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	base := sharedLanguage(t)
	withHeld := base.WithLibraries(&lang.Libraries{Held: held}).(*Language)
	require.Equal(t, []string{
		"decl src/lib.rs:1 import-plain f -> zzheld a::f exact",
		"decl src/lib.rs:2 import-plain g -> zzdep g open:MissingDependency",
		"decl src/lib.rs:3 import-plain Context -> anyhow ctx::Context exact",
		"decl src/lib.rs:4 import-plain generated -> app/lib zzheld::generated open:UnexpandedMacro",
		"decl src/lib.rs:5 import-plain Derived -> zzheld Derived exact",
		"decl src/lib.rs:6 import-plain h -> zzgone h open:MissingDependency",
	}, declLines(t, withHeld, heldApp))
	require.Equal(t, []string{
		"decl src/lib.rs:1 import-plain f -> zzheld f open:MissingDependency",
		"decl src/lib.rs:2 import-plain g -> zzheld g open:MissingDependency",
		"decl src/lib.rs:3 import-plain Context -> anyhow Context exact",
		"decl src/lib.rs:4 import-plain generated -> zzheld generated open:MissingDependency",
		"decl src/lib.rs:5 import-plain Derived -> zzheld Derived open:MissingDependency",
		"decl src/lib.rs:6 import-plain h -> zzgone h open:MissingDependency",
	}, declLines(t, base, heldApp))
}

// When the repository depends on zzdep too, zzdep is one of the plan's held crates: zzheld's re-export of its g
// resolves through it (the version the same lock selects for zzheld), Exact.
func TestHeldCrateDependency(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	files := map[string]string{}
	for k, v := range heldApp {
		files[k] = v
	}
	files["Cargo.toml"] = strings.Replace(files["Cargo.toml"], "zzgone = \"0.3\"\n", "zzgone = \"0.3\"\nzzdep = \"0.2\"\n", 1)
	files["Cargo.lock"] = strings.Replace(files["Cargo.lock"], " \"zzgone\",\n", " \"zzdep\",\n \"zzgone\",\n", 1)
	withHeld := sharedLanguage(t).WithLibraries(&lang.Libraries{Held: held}).(*Language)
	require.Contains(t, declLines(t, withHeld, files), "decl src/lib.rs:2 import-plain g -> zzdep g exact")
}

// A held crate whose source the walk refuses (a manifest Cargo refuses) is read as nothing, never as its stub: the
// import of anyhow's Context stays open, where the stub of that version would have typed it.
func TestHeldCrateRefusedNotStub(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	holdCrate(t, held, "anyhow", "1.0.100", sum("a"), map[string]string{
		"Cargo.toml": "[package\nname = \"anyhow\"\n",
		"src/lib.rs": "pub trait Context {}\n",
	})
	withHeld := sharedLanguage(t).WithLibraries(&lang.Libraries{Held: held}).(*Language)
	require.Contains(t, declLines(t, withHeld, heldApp), "decl src/lib.rs:3 import-plain Context -> anyhow Context open:MissingDependency")
}

// A held version whose VERIFIED states another hash than the lock's checksum is not the locked version's source:
// it is not read (the stub is, where there is one).
func TestHeldCrateOtherHashNotRead(t *testing.T) {
	held := t.TempDir()
	holdApp(t, held)
	holdCrate(t, held, "anyhow", "1.0.100", sum("f"), map[string]string{
		"Cargo.toml": "[package]\nname = \"anyhow\"\nversion = \"1.0.100\"\nedition = \"2018\"\n",
		"src/lib.rs": "pub mod ctx {\n    pub trait Context {}\n}\npub use ctx::Context;\n",
	})
	withHeld := sharedLanguage(t).WithLibraries(&lang.Libraries{Held: held}).(*Language)
	require.Contains(t, declLines(t, withHeld, heldApp), "decl src/lib.rs:3 import-plain Context -> anyhow Context exact")
}
