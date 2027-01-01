package libfetch

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// A version a Yarn Berry lock installs from an npm registry (its hash starts with lang.YarnChecksumPrefix) has no
// lock hash an archive can be checked against: Yarn's checksum is of its own cache's zip. Its archive is checked
// against the integrity the registry states for the version instead, and that integrity is trusted only under the
// registry's signature: an ECDSA P-256 signature over "<name>@<version>:<integrity>" (the version document's
// dist.signatures) by a key the registry publishes at /-/npm/v1/keys, fetched over the registry's own URL. A
// registry that publishes no keys or no signature of the version is refused, as is a signature by a key it no
// longer publishes (revoked), one that does not verify, and one by a key whose expiry is before the version's
// publication (npm's rule: a key signs nothing after it expires, and what it signed before stays valid).

// attestation is the registry's signed statement of a version's archive hash, and the key that signed it.
type attestation struct {
	registry  string
	integrity string
	keyID     string // the key's id as the registry publishes it (sshFingerprint)
	keySHA256 string // hex SHA-256 of the key's DER bytes: the key the signature verified under
}

// line is the attestation as VERIFIED's second line states it.
func (a attestation) line() string {
	return "registry-signature " + a.registry + " keyid=" + a.keyID + " key-sha256=" + a.keySHA256 + " integrity=" + a.integrity
}

// signedByRegistry reports whether it's archive hash comes from its registry's signature rather than its lock.
func signedByRegistry(it item) bool {
	return it.eco == ecoNPM && strings.HasPrefix(it.hash, lang.YarnChecksumPrefix)
}

// npmKey is one key of a registry's /-/npm/v1/keys.
type npmKey struct {
	Expires *time.Time `json:"expires"`
	KeyID   string     `json:"keyid"`
	KeyType string     `json:"keytype"`
	Scheme  string     `json:"scheme"`
	Key     string     `json:"key"`
}

// keyring is the signing keys of each registry a fetch asked, by key id; a registry's keys are fetched once.
type keyring struct {
	mu sync.Mutex // versions are fetched side by side: held while a registry's keys are asked for
	of map[string]map[string]npmKey
}

// errNotPublished is a registry answering 404: it does not publish what was asked.
var errNotPublished = errors.New("not published")

// getJSON hands the body of a GET of url to decode (status 200 only; 404 is errNotPublished).
func getJSON(ctx context.Context, c *http.Client, url, auth string, decode func(*json.Decoder) error) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return fmt.Errorf("GET %s: %w", url, errNotPublished)
	default:
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if err := decode(json.NewDecoder(resp.Body)); err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	return nil
}

// into decodes a whole JSON document into dst.
func into(dst any) func(*json.Decoder) error {
	return func(d *json.Decoder) error { return d.Decode(dst) }
}

// keys are registry base's signing keys by id, fetched once per fetch.
func (kr *keyring) keys(ctx context.Context, c *http.Client, reg registries, base string) (map[string]npmKey, error) {
	kr.mu.Lock()
	defer kr.mu.Unlock()
	if ks, ok := kr.of[base]; ok {
		return ks, nil
	}
	var doc struct {
		Keys []npmKey `json:"keys"`
	}
	u := base + "/-/npm/v1/keys"
	if err := getJSON(ctx, c, u, reg.authorization(u), into(&doc)); err != nil {
		if errors.Is(err, errNotPublished) {
			return nil, fmt.Errorf("registry %s publishes no signing keys (%s): a version a Yarn Berry lock installs is verified by its registry's signature only", base, u)
		}
		return nil, err
	}
	if len(doc.Keys) == 0 {
		return nil, fmt.Errorf("registry %s publishes no signing keys (%s lists none)", base, u)
	}
	ks := make(map[string]npmKey, len(doc.Keys))
	for _, k := range doc.Keys {
		ks[k.KeyID] = k
	}
	kr.of[base] = ks
	return ks, nil
}

// escapedName is an npm package name as a registry URL's path segment: a scope's slash escaped ("@s%2fn").
func escapedName(name string) string { return strings.Replace(name, "/", "%2f", 1) }

// attest returns the integrity it's registry signs for its version, verified (the rules above).
func (kr *keyring) attest(ctx context.Context, c *http.Client, reg registries, it item) (attestation, error) {
	base, err := reg.npmBase(it)
	if err != nil {
		return attestation{}, err
	}
	var doc struct {
		Dist struct {
			Integrity  string `json:"integrity"`
			Signatures []struct {
				KeyID string `json:"keyid"`
				Sig   string `json:"sig"`
			} `json:"signatures"`
		} `json:"dist"`
	}
	u := base + "/" + escapedName(it.module) + "/" + it.version
	if err := getJSON(ctx, c, u, reg.authorization(u), into(&doc)); err != nil {
		return attestation{}, err
	}
	if doc.Dist.Integrity == "" {
		return attestation{}, fmt.Errorf("registry %s states no integrity of %s@%s", base, it.module, it.version)
	}
	if len(doc.Dist.Signatures) == 0 {
		return attestation{}, fmt.Errorf("registry %s publishes no signature of %s@%s: a version a Yarn Berry lock installs is verified by its registry's signature only",
			base, it.module, it.version)
	}
	ks, err := kr.keys(ctx, c, reg, base)
	if err != nil {
		return attestation{}, err
	}
	msg := sha256.Sum256([]byte(it.module + "@" + it.version + ":" + doc.Dist.Integrity))
	var signed *attestation
	var unknown []string
	for _, s := range doc.Dist.Signatures {
		k, ok := ks[s.KeyID]
		if !ok {
			unknown = append(unknown, s.KeyID) // revoked, or another registry's: it vouches for nothing here
			continue
		}
		der, err := verifySignature(k, s.Sig, msg[:])
		if err != nil {
			return attestation{}, fmt.Errorf("registry %s's signature of %s@%s: %w", base, it.module, it.version, err)
		}
		if k.Expires != nil {
			published, err := publishedAt(ctx, c, reg, base, it)
			if err != nil {
				return attestation{}, err
			}
			if !published.Before(*k.Expires) {
				return attestation{}, fmt.Errorf("registry %s signed %s@%s with key %s, which expired %s, before the version was published %s",
					base, it.module, it.version, k.KeyID, k.Expires.Format(time.RFC3339), published.Format(time.RFC3339))
			}
		}
		sum := sha256.Sum256(der)
		signed = &attestation{registry: base, integrity: doc.Dist.Integrity, keyID: k.KeyID, keySHA256: hex.EncodeToString(sum[:])}
	}
	if signed == nil {
		return attestation{}, fmt.Errorf("no signature of %s@%s is by a key registry %s publishes (signed by %s)", it.module, it.version, base,
			strings.Join(unknown, ", "))
	}
	return *signed, nil
}

// verifySignature checks sig (base64 ASN.1 ECDSA) of digest under key k and returns the key's DER bytes. The key id
// must be the one the key gives (sshFingerprint).
func verifySignature(k npmKey, sig string, digest []byte) ([]byte, error) {
	if k.KeyType != "ecdsa-sha2-nistp256" || k.Scheme != "ecdsa-sha2-nistp256" {
		return nil, fmt.Errorf("key %s is %s/%s, not ecdsa-sha2-nistp256", k.KeyID, k.KeyType, k.Scheme)
	}
	der, err := base64.StdEncoding.DecodeString(k.Key)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", k.KeyID, err)
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", k.KeyID, err)
	}
	ec, ok := pub.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, fmt.Errorf("key %s is no P-256 ECDSA key", k.KeyID)
	}
	id, err := sshFingerprint(ec)
	if err != nil {
		return nil, fmt.Errorf("key %s: %w", k.KeyID, err)
	}
	if id != k.KeyID {
		return nil, fmt.Errorf("key %s: its bytes give the id %s", k.KeyID, id)
	}
	raw, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return nil, fmt.Errorf("signature by key %s: %w", k.KeyID, err)
	}
	if !ecdsa.VerifyASN1(ec, digest, raw) {
		return nil, fmt.Errorf("the signature by key %s does not verify", k.KeyID)
	}
	return der, nil
}

// publishedAt is when it's version was published, as the registry's package document's "time" states it. The
// document is read as a stream: only "time" is decoded, every other member skipped token by token (a package with
// thousands of versions has a document of tens of megabytes).
func publishedAt(ctx context.Context, c *http.Client, reg registries, base string, it item) (time.Time, error) {
	u := base + "/" + escapedName(it.module)
	var at string
	read := func(dec *json.Decoder) error {
		if err := expectDelim(dec, '{'); err != nil {
			return err
		}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return err
			}
			if k != "time" {
				if err := skipValue(dec); err != nil {
					return err
				}
				continue
			}
			var times map[string]string
			if err := dec.Decode(&times); err != nil {
				return err
			}
			at = times[it.version]
		}
		return nil
	}
	if err := getJSON(ctx, c, u, reg.authorization(u), read); err != nil {
		return time.Time{}, fmt.Errorf("reading when %s@%s was published: %w", it.module, it.version, err)
	}
	if at == "" {
		return time.Time{}, fmt.Errorf("registry %s states no publication time of %s@%s", base, it.module, it.version)
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return time.Time{}, fmt.Errorf("publication time of %s@%s: %w", it.module, it.version, err)
	}
	return t, nil
}

// expectDelim reads the next token, which must be delimiter d.
func expectDelim(dec *json.Decoder, d json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if t != d {
		return fmt.Errorf("expected %v, read %v", d, t)
	}
	return nil
}

// skipValue reads past the next JSON value without keeping it.
func skipValue(dec *json.Decoder) error {
	depth := 0
	for {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			depth++
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
		if depth == 0 {
			return nil
		}
	}
}

// sshFingerprint is a P-256 key's id as npm's registry publishes it: OpenSSH's SHA256 fingerprint, "SHA256:" and the
// unpadded base64 of the SHA-256 of the key's SSH wire form (string "ecdsa-sha2-nistp256", string "nistp256", string
// the uncompressed point).
func sshFingerprint(k *ecdsa.PublicKey) (string, error) {
	e, err := k.ECDH()
	if err != nil {
		return "", err
	}
	var w []byte
	for _, f := range [][]byte{[]byte("ecdsa-sha2-nistp256"), []byte("nistp256"), e.Bytes()} {
		w = binary.BigEndian.AppendUint32(w, uint32(len(f)))
		w = append(w, f...)
	}
	sum := sha256.Sum256(w)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]), nil
}
