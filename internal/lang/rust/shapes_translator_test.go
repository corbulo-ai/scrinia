package rust

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A crate's shapes are stored data: generated under the front end's code version and under a salted one, the
// records are equal: a front-end edit
// needs no regeneration, and the shapes' tests never compare the translator they record.
func TestShapesDoNotDependOnTheTranslator(t *testing.T) {
	t.Parallel()
	l, err := New()
	require.NoError(t, err)
	salted := *l
	salted.version[0] ^= 0xff
	dir := t.TempDir()
	manifest := []byte("[package]\nname = \"tiny\"\nversion = \"0.1.0\"\nedition = \"2021\"\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Cargo.toml"), manifest, 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "src"), 0o700))
	src := "pub struct Item { pub id: u32 }\nimpl Item { pub fn id(&self) -> u32 { self.id } }\n" +
		"pub trait Named { fn name(&self) -> String { String::new() } }\nimpl Named for Item {}\n" +
		"#[macro_export]\nmacro_rules! item { ($e:expr) => { $crate::Item { id: $e } }; }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "src", "lib.rs"), []byte(src), 0o600))
	record := func(l *Language) []byte {
		sc, err := l.crateShape(context.Background(), dir, readManifest("Cargo.toml", manifest), []string{"Cargo.toml", "src/lib.rs"}, "tiny", nil)
		require.NoError(t, err)
		b, err := encodeShape(sc)
		require.NoError(t, err)
		return b
	}
	require.Equal(t, record(l), record(&salted), "a crate's shape records hold the translator's version")
}
