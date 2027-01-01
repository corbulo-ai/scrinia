package libfetch

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// signingKey is a registry signing key of a test registry.
type signingKey struct {
	priv *ecdsa.PrivateKey
	der  []byte
	id   string
}

func newSigningKey(t *testing.T) signingKey {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	require.NoError(t, err)
	return signingKey{priv: priv, der: der, id: npmKeyID(t, &priv.PublicKey)}
}

// npmKeyID is the id npm's registry gives key: the OpenSSH SHA256 fingerprint of its SSH wire form. Checked against
// a key registry.npmjs.org publishes at /-/npm/v1/keys (TestNPMKeyID).
func npmKeyID(t *testing.T, key *ecdsa.PublicKey) string {
	t.Helper()
	e, err := key.ECDH()
	require.NoError(t, err)
	var w []byte
	for _, f := range [][]byte{[]byte("ecdsa-sha2-nistp256"), []byte("nistp256"), e.Bytes()} {
		w = append(w, byte(len(f)>>24), byte(len(f)>>16), byte(len(f)>>8), byte(len(f)))
		w = append(w, f...)
	}
	sum := sha256.Sum256(w)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

// TestNPMKeyID: the key id npm's registry publishes for its first signing key is the id its bytes give.
func TestNPMKeyID(t *testing.T) {
	der, err := base64.StdEncoding.DecodeString("MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE1Olb3zMAFFxXKHiIkQO5cJ3Yhl5i6UPp+IhuteBJbuHcA5UogKo0EWtlWwW6KSaKoTNEYL7JlCQiVnkhBktUgg==")
	require.NoError(t, err)
	pub, err := x509.ParsePKIXPublicKey(der)
	require.NoError(t, err)
	got, err := sshFingerprint(pub.(*ecdsa.PublicKey))
	require.NoError(t, err)
	require.Equal(t, "SHA256:jl3bwswu80PjjokCgh0o2w5c2U4LhQAE57gj9cz1kzA", got)
	require.Equal(t, got, npmKeyID(t, pub.(*ecdsa.PublicKey)))
}

// sign is the registry's signature of name@version's integrity under k.
func (k signingKey) sign(t *testing.T, name, version, integrity string) string {
	t.Helper()
	d := sha256.Sum256([]byte(name + "@" + version + ":" + integrity))
	sig, err := ecdsa.SignASN1(rand.Reader, k.priv, d[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

// published is a key as /-/npm/v1/keys lists it, expiring at expires (nil: never).
func (k signingKey) published(expires *time.Time) npmKey {
	return npmKey{Expires: expires, KeyID: k.id, KeyType: "ecdsa-sha2-nistp256", Scheme: "ecdsa-sha2-nistp256", Key: base64.StdEncoding.EncodeToString(k.der)}
}

func jsonOf(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

// versionDoc is a registry's version document of a package stating integrity, signed by sigs (keyid → sig).
func versionDoc(t *testing.T, integrity string, sigs map[string]string) []byte {
	t.Helper()
	type sig struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}
	var ss []sig
	for id, s := range sigs {
		ss = append(ss, sig{id, s})
	}
	return jsonOf(t, map[string]any{"name": "@scope/pad", "version": "1.0.0", "dist": map[string]any{"integrity": integrity, "signatures": ss}})
}

// TestFetchSignedByRegistry: a version a Yarn Berry lock installs from npm carries the lock's Yarn checksum,
// which is no hash of its archive. Its archive is checked against the integrity the registry signs, under a key the
// registry publishes; VERIFIED states the lock's checksum first, then the signed integrity and the key. A key that
// expired after the version was published still vouches for it (npm's rule); every other gap is a refusal naming it,
// and nothing of a refused version is held.
func TestFetchSignedByRegistry(t *testing.T) {
	archive := tgzOf(t, entry{name: "package/package.json", body: `{"name":"@scope/pad","version":"1.0.0"}`},
		entry{name: "package/index.js", body: "module.exports = (s) => s\n"})
	integrity := sri(archive)
	current, old, stranger := newSigningKey(t), newSigningKey(t), newSigningKey(t)
	expired := time.Date(2025, 1, 29, 0, 0, 0, 0, time.UTC)
	const (
		tgzPath  = "/npm/@scope/pad/-/pad-1.0.0.tgz"
		docPath  = "/npm/@scope/pad/1.0.0"
		pkgPath  = "/npm/@scope/pad"
		keysPath = "/npm/-/npm/v1/keys"
	)
	keys := jsonOf(t, map[string]any{"keys": []npmKey{old.published(&expired), current.published(nil)}})
	packument := func(published string) []byte {
		return []byte(`{"name":"@scope/pad","versions":{"1.0.0":{"dist":{"integrity":"` + integrity + `"}},"0.9.0":{"x":[1,{"y":2}]}},` +
			`"time":{"created":"2020-01-01T00:00:00.000Z","1.0.0":"` + published + `"},"readme":"r"}`)
	}
	it := item{eco: ecoNPM, module: "@scope/pad", version: "1.0.0", hash: lang.YarnChecksumPrefix + "8/" + hex.EncodeToString([]byte("yarn zip hash"))}
	for _, tt := range []struct {
		name  string
		files map[string][]byte
		want  string // "" when it is fetched
		key   signingKey
	}{
		{name: "signed by a current key", key: current, files: map[string][]byte{
			docPath: versionDoc(t, integrity, map[string]string{current.id: current.sign(t, "@scope/pad", "1.0.0", integrity)}), keysPath: keys}},
		{name: "signed by an expired key before it expired", key: old, files: map[string][]byte{
			docPath: versionDoc(t, integrity, map[string]string{old.id: old.sign(t, "@scope/pad", "1.0.0", integrity)}), keysPath: keys,
			pkgPath: packument("2023-11-01T10:00:00.000Z")}},
		{name: "signed by an expired key after it expired", want: "which expired 2025-01-29T00:00:00Z, before the version was published 2025-03-01T00:00:00Z",
			files: map[string][]byte{docPath: versionDoc(t, integrity, map[string]string{old.id: old.sign(t, "@scope/pad", "1.0.0", integrity)}),
				keysPath: keys, pkgPath: packument("2025-03-01T00:00:00.000Z")}},
		{name: "signed by a key the registry does not publish (revoked)", want: "is by a key registry", files: map[string][]byte{
			docPath: versionDoc(t, integrity, map[string]string{stranger.id: stranger.sign(t, "@scope/pad", "1.0.0", integrity)}), keysPath: keys}},
		{name: "no signature", want: "publishes no signature of @scope/pad@1.0.0", files: map[string][]byte{
			docPath: versionDoc(t, integrity, nil), keysPath: keys}},
		{name: "no signing keys", want: "publishes no signing keys", files: map[string][]byte{
			docPath: versionDoc(t, integrity, map[string]string{current.id: current.sign(t, "@scope/pad", "1.0.0", integrity)})}},
		{name: "a signature of another integrity", want: "does not verify", files: map[string][]byte{
			docPath: versionDoc(t, integrity, map[string]string{current.id: current.sign(t, "@scope/pad", "1.0.0", sri([]byte("x")))}), keysPath: keys}},
		{name: "an archive that is not the signed one", want: "checked against the integrity its registry signs", files: map[string][]byte{
			docPath: versionDoc(t, sri([]byte("x")), map[string]string{current.id: current.sign(t, "@scope/pad", "1.0.0", sri([]byte("x")))}), keysPath: keys}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.files[tgzPath] = archive
			srv := serve(t, tt.files)
			held := t.TempDir()
			var results []Result
			err := fetchEach(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held, 0, []item{it}, 1, nil,
				func(r Result) error { results = append(results, r); return nil })
			require.NoError(t, err)
			require.Len(t, results, 1)
			dir, err := heldDir(held, it)
			require.NoError(t, err)
			if tt.want != "" {
				require.Equal(t, Failed, results[0].Outcome)
				require.ErrorContains(t, results[0].Err, tt.want)
				_, serr := os.Stat(dir)
				require.True(t, os.IsNotExist(serr), "nothing of a refused version is held")
				return
			}
			require.NoError(t, results[0].Err)
			require.Equal(t, Fetched, results[0].Outcome)
			sum := sha256.Sum256(tt.key.der)
			line := "registry-signature " + srv.URL + "/npm keyid=" + tt.key.id + " key-sha256=" + hex.EncodeToString(sum[:]) + " integrity=" + integrity
			require.Equal(t, line, results[0].Provenance)
			require.Equal(t, it.hash+"\n"+line+"\n", read(t, filepath.Join(dir, lang.HeldVerified)))
			require.Equal(t, "module.exports = (s) => s\n", read(t, filepath.Join(dir, "index.js")))
			ok, err := isHeld(held, it)
			require.NoError(t, err)
			require.True(t, ok, "held under the lock's checksum")
			require.NoError(t, fetchAll(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held, []item{it}, io.Discard))
			require.Equal(t, 1, srv.hits[tgzPath], "a held version is not fetched again")
		})
	}
}
