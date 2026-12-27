package libfetch

import (
	"bytes"
	"crypto/sha1" //nolint:gosec // an npm integrity value may be SHA-1: it is checked as the lock states it, never trusted alone
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// verify checks the archive at path against it's lock hash.
func verify(it item, archive string) error {
	if it.eco == ecoGo {
		got, err := dirhash.HashZip(archive, dirhash.Hash1)
		if err != nil {
			return err
		}
		if got != it.hash {
			return fmt.Errorf("module zip hash %s, go.sum states %s", got, it.hash)
		}
		return nil
	}
	digests, err := expected(it)
	if err != nil {
		return err
	}
	if it.eco == ecoPyPI {
		return verifyAny(digests, archive)
	}
	for _, d := range digests {
		got, err := fileDigest(archive, d.h())
		if err != nil {
			return err
		}
		if !bytes.Equal(got, d.sum) {
			return fmt.Errorf("archive %s %s, the lock states %s", d.alg, hex.EncodeToString(got), hex.EncodeToString(d.sum))
		}
	}
	return nil
}

// digest is one hash the lock states of an archive.
type digest struct {
	alg string
	h   func() hash.Hash
	sum []byte
}

// expected are the hashes it's lock value states: npm's integrity (space-separated "<alg>-<base64>", every one of a
// known algorithm checked, at least one required), crates.io's hex SHA-256, pypi's "sha256:<hex>" (one per archive of
// the version when the entry lists several, lang.HashListSep: any one matching is enough, verifyAny).
func expected(it item) ([]digest, error) {
	switch it.eco {
	case ecoNPM:
		algs := map[string]func() hash.Hash{"sha512": sha512.New, "sha384": sha512.New384, "sha256": sha256.New, "sha1": sha1.New}
		var out []digest
		for _, f := range strings.Fields(it.hash) {
			alg, b64, ok := strings.Cut(f, "-")
			h, known := algs[alg]
			if !ok || !known {
				continue // an integrity value may list algorithms the checker does not know (W3C SRI)
			}
			b64, _, _ = strings.Cut(b64, "?")
			sum, err := base64.StdEncoding.DecodeString(b64)
			if err != nil {
				return nil, fmt.Errorf("integrity %q: %w", f, err)
			}
			out = append(out, digest{alg, h, sum})
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("integrity %q states no hash of a known algorithm", it.hash)
		}
		return out, nil
	case ecoCrates:
		sum, err := hex.DecodeString(it.hash)
		if err != nil || len(sum) != sha256.Size {
			return nil, fmt.Errorf("checksum %q is not a hex SHA-256", it.hash)
		}
		return []digest{{"sha256", sha256.New, sum}}, nil
	case ecoPyPI:
		var out []digest
		for _, one := range strings.Split(it.hash, lang.HashListSep) {
			h, ok := strings.CutPrefix(one, "sha256:")
			sum, err := hex.DecodeString(h)
			if !ok || err != nil || len(sum) != sha256.Size {
				return nil, fmt.Errorf("hash %q is not sha256:<hex>", one)
			}
			out = append(out, digest{"sha256", sha256.New, sum})
		}
		return out, nil
	}
	return nil, fmt.Errorf("ecosystem %q", it.eco)
}

// verifyAny checks a pypi archive against the hashes its lock entry lists, one per archive of the version: the
// archive is the version's when it matches one of them (pip's hash-checking mode).
func verifyAny(digests []digest, archive string) error {
	got, err := fileDigest(archive, sha256.New())
	if err != nil {
		return err
	}
	for _, d := range digests {
		if bytes.Equal(got, d.sum) {
			return nil
		}
	}
	return fmt.Errorf("archive sha256 %s matches none of the hashes the lock states", hex.EncodeToString(got))
}

func fileDigest(file string, h hash.Hash) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(h, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return h.Sum(nil), err
}
