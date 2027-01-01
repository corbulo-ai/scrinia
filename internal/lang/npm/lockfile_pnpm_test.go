package npm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadPNPM_managerDocument: pnpm writes what it needs of itself (packageManagerDependencies, configDependencies) as a document
// of its own before the project's. The project's packages are in the second one, and its lines count from the start of the file.
func TestReadPNPM_managerDocument(t *testing.T) {
	const text = `---
lockfileVersion: '9.0'

importers:

  .:
    configDependencies: {}
    packageManagerDependencies:
      pnpm:
        specifier: 12.23.0
        version: 12.23.0

packages:

  pnpm@12.23.0:
    resolution: {integrity: sha512-cG5wbQ==}

---
lockfileVersion: '9.0'

importers:

  .:
    devDependencies:
      b:
        specifier: ^5.0.0
        version: 5.0.0

  packages/web:
    dependencies:
      b:
        specifier: 'catalog:'
        version: 3.0.0(zod@4.0.0)

packages:

  b@3.0.0:
    resolution: {integrity: sha512-Yg==}
`
	l := ReadLockfile("pnpm-lock.yaml", []byte(text))
	require.Empty(t, l.Err)
	require.Equal(t, map[string]bool{".": true, "packages/web": true}, l.Members)
	pin, ok := Lockfiles{l}.Pinned("packages/web", "b", "catalog:")
	require.True(t, ok, "the project's document is read")
	require.Equal(t, "3.0.0", pin.Version)
	require.Equal(t, "sha512-Yg==", pin.Integrity)
	e, ok := l.Entry(".", "b", "^5.0.0")
	require.True(t, ok)
	require.Equal(t, LockEntry{Version: "5.0.0", Line: 25}, e)
}
