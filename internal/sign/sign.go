// Package sign holds Tenon's release keys and signatures: a hybrid of
// Ed25519 and ML-DSA-65, both of which must verify.
package sign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Signature contexts: a signature for one purpose does not verify for
// another.
const (
	ContextSums  = "tenon-sha256sums-v1"
	ContextImage = "tenon-image-v1"
)

// MediaType is the media type of a signature: the layer of the OCI
// referrer that attaches it to an image.
const MediaType = "application/vnd.tenon.signature.v1+json"

// ArtifactType is the artifactType of that referrer's manifest. Some
// registries (GitLab's) refuse a manifest whose artifactType they do not
// know, while accepting any layer type: the signature is JSON. tenon
// verify also reads referrers whose artifactType is MediaType, as
// releases before v0.7.0 pushed them; the signature check decides.
const ArtifactType = "application/json"

const (
	privateHeader   = "tenon-signing-key v1"
	publicHeader    = "tenon-public-key v1"
	signatureFormat = "tenon-signature v1"
	dateLayout      = "2006-01-02"
)

// PrivateKey is a signing key: an Ed25519 key and an ML-DSA-65 key.
type PrivateKey struct {
	// ID identifies the key: 16 hex digits of the SHA-256 of its public
	// keys.
	ID string
	ed ed25519.PrivateKey
	ml *mldsa.PrivateKey
}

// PublicKey is a key of a keyring.
type PublicKey struct {
	ID      string
	Ed25519 ed25519.PublicKey
	MLDSA   *mldsa.PublicKey
	// Retired is the day the key stopped signing; zero while it signs.
	Retired time.Time
}

// Ring is the content of tenon.pub: the project's public keys.
type Ring []PublicKey

// Signature is a signature file: SHA256SUMS.sig, or the signature of an
// image with the payload it signs.
type Signature struct {
	Format  string `json:"format"`
	Key     string `json:"key"`
	Ed25519 string `json:"ed25519"`
	MLDSA   string `json:"ml-dsa-65"`
	Payload string `json:"payload,omitempty"`
}

func keyID(ed ed25519.PublicKey, ml *mldsa.PublicKey) string {
	sum := sha256.Sum256(append(append([]byte{}, ed...), ml.Bytes()...))
	return hex.EncodeToString(sum[:8])
}

// Generate returns a new signing key.
func Generate() (*PrivateKey, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	ml, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return nil, err
	}
	return newPrivate(ed25519.NewKeyFromSeed(seed), ml), nil
}

func newPrivate(ed ed25519.PrivateKey, ml *mldsa.PrivateKey) *PrivateKey {
	return &PrivateKey{ID: keyID(ed.Public().(ed25519.PublicKey), ml.PublicKey()), ed: ed, ml: ml}
}

// Public returns the public half of k.
func (k *PrivateKey) Public() PublicKey {
	return PublicKey{ID: k.ID, Ed25519: k.ed.Public().(ed25519.PublicKey), MLDSA: k.ml.PublicKey()}
}

var b64 = base64.StdEncoding

// Marshal writes k as tenon.key: its seeds, which must stay secret.
func (k *PrivateKey) Marshal() []byte {
	return fmt.Appendf(nil, "%s\nid %s\ned25519 %s\nml-dsa-65 %s\n", privateHeader, k.ID, b64.EncodeToString(k.ed.Seed()), b64.EncodeToString(k.ml.Bytes()))
}

// lines splits text into trimmed lines, ignoring CRLF and blank lines at
// both ends; the first line must be header.
func lines(b []byte, header string) ([]string, error) {
	text := strings.Trim(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n \t")
	ls := strings.Split(text, "\n")
	for i := range ls {
		ls[i] = strings.TrimSpace(ls[i])
	}
	if ls[0] != header {
		return nil, fmt.Errorf("want a file starting with %q", header)
	}
	return ls[1:], nil
}

func field(line string) (string, string) {
	k, v, _ := strings.Cut(line, " ")
	return k, strings.TrimSpace(v)
}

// ParsePrivate reads tenon.key, as written by Marshal; CRLF line ends and
// surrounding blank lines, as CI secrets often have, are accepted.
func ParsePrivate(b []byte) (*PrivateKey, error) {
	ls, err := lines(b, privateHeader)
	if err != nil {
		return nil, fmt.Errorf("signing key: %w", err)
	}
	f := map[string]string{}
	for i, l := range ls {
		if l == "" {
			continue
		}
		k, v := field(l)
		if _, dup := f[k]; dup || (k != "id" && k != "ed25519" && k != "ml-dsa-65") {
			// The line is not quoted: it may hold a seed.
			return nil, fmt.Errorf("signing key: line %d: want id, ed25519 or ml-dsa-65, each once", i+2)
		}
		f[k] = v
	}
	edSeed, err := b64.DecodeString(f["ed25519"])
	if err != nil || len(edSeed) != ed25519.SeedSize {
		return nil, errors.New("signing key: bad ed25519 seed")
	}
	mlSeed, err := b64.DecodeString(f["ml-dsa-65"])
	if err != nil {
		return nil, errors.New("signing key: bad ml-dsa-65 seed")
	}
	ml, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), mlSeed)
	if err != nil {
		return nil, fmt.Errorf("signing key: ml-dsa-65: %w", err)
	}
	k := newPrivate(ed25519.NewKeyFromSeed(edSeed), ml)
	if f["id"] != k.ID {
		return nil, fmt.Errorf("signing key: id %q does not match its keys (%s)", f["id"], k.ID)
	}
	return k, nil
}

// Marshal writes the ring as tenon.pub.
func (r Ring) Marshal() []byte {
	var b bytes.Buffer
	b.WriteString(publicHeader + "\n")
	for _, k := range r {
		fmt.Fprintf(&b, "\nkey %s\ned25519 %s\nml-dsa-65 %s\n", k.ID, b64.EncodeToString(k.Ed25519), b64.EncodeToString(k.MLDSA.Bytes()))
		if !k.Retired.IsZero() {
			fmt.Fprintf(&b, "retired %s\n", k.Retired.UTC().Format(dateLayout))
		}
	}
	return b.Bytes()
}

// ParseRing reads tenon.pub: after its header, a block per key starting
// with "key <id>".
func ParseRing(b []byte) (Ring, error) {
	ls, err := lines(b, publicHeader)
	if err != nil {
		return nil, fmt.Errorf("tenon.pub: %w", err)
	}
	var ring Ring
	var blocks []map[string]string
	for _, l := range ls {
		if l == "" {
			continue
		}
		k, v := field(l)
		if k == "key" {
			blocks = append(blocks, map[string]string{"key": v})
			continue
		}
		if len(blocks) == 0 {
			return nil, fmt.Errorf("tenon.pub: %q before the first key line", k)
		}
		cur := blocks[len(blocks)-1]
		if _, dup := cur[k]; dup || (k != "ed25519" && k != "ml-dsa-65" && k != "retired") {
			return nil, fmt.Errorf("tenon.pub: key %s: unexpected line %q", cur["key"], k)
		}
		cur[k] = v
	}
	if len(blocks) == 0 {
		return nil, errors.New("tenon.pub: no key")
	}
	for _, f := range blocks {
		ed, err := b64.DecodeString(f["ed25519"])
		if err != nil || len(ed) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("tenon.pub: key %s: bad ed25519 key", f["key"])
		}
		mlb, err := b64.DecodeString(f["ml-dsa-65"])
		if err != nil {
			return nil, fmt.Errorf("tenon.pub: key %s: bad ml-dsa-65 key", f["key"])
		}
		ml, err := mldsa.NewPublicKey(mldsa.MLDSA65(), mlb)
		if err != nil {
			return nil, fmt.Errorf("tenon.pub: key %s: ml-dsa-65: %w", f["key"], err)
		}
		k := PublicKey{ID: keyID(ed, ml), Ed25519: ed, MLDSA: ml}
		if f["key"] != k.ID {
			return nil, fmt.Errorf("tenon.pub: key id %q does not match its keys (%s)", f["key"], k.ID)
		}
		if d, ok := f["retired"]; ok {
			if k.Retired, err = time.Parse(dateLayout, d); err != nil {
				return nil, fmt.Errorf("tenon.pub: key %s: retired %q: want YYYY-MM-DD", k.ID, d)
			}
		}
		ring = append(ring, k)
	}
	return ring, nil
}

// Find returns the key of the ring with that id.
func (r Ring) Find(id string) (PublicKey, bool) {
	for _, k := range r {
		if k.ID == id {
			return k, true
		}
	}
	return PublicKey{}, false
}

// Sign signs msg for the purpose context with both keys.
func (k *PrivateKey) Sign(context string, msg []byte) (Signature, error) {
	ed, err := k.ed.Sign(nil, msg, &ed25519.Options{Context: context})
	if err != nil {
		return Signature{}, err
	}
	ml, err := k.ml.Sign(rand.Reader, msg, &mldsa.Options{Context: context})
	if err != nil {
		return Signature{}, err
	}
	return Signature{Format: signatureFormat, Key: k.ID, Ed25519: b64.EncodeToString(ed), MLDSA: b64.EncodeToString(ml)}, nil
}

// Verify checks s over msg for the purpose context: the key it names must
// be in the ring, and both of its signatures must verify. It returns the
// key, whose retirement the caller weighs.
func (r Ring) Verify(context string, msg []byte, s Signature) (PublicKey, error) {
	if s.Format != signatureFormat {
		return PublicKey{}, fmt.Errorf("signature format %q, want %q", s.Format, signatureFormat)
	}
	k, ok := r.Find(s.Key)
	if !ok {
		return PublicKey{}, fmt.Errorf("signed by key %s, which is not in tenon.pub", s.Key)
	}
	ed, err := b64.DecodeString(s.Ed25519)
	if err != nil {
		return k, errors.New("ed25519 signature: not base64")
	}
	if err := ed25519.VerifyWithOptions(k.Ed25519, msg, ed, &ed25519.Options{Context: context}); err != nil {
		return k, fmt.Errorf("ed25519 signature: %w", err)
	}
	ml, err := b64.DecodeString(s.MLDSA)
	if err != nil {
		return k, errors.New("ml-dsa-65 signature: not base64")
	}
	if err := mldsa.Verify(k.MLDSA, msg, ml, &mldsa.Options{Context: context}); err != nil {
		return k, fmt.Errorf("ml-dsa-65 signature: %w", err)
	}
	return k, nil
}
