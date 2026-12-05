package acme

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
)

var b64 = base64.RawURLEncoding

// jwk returns the JSON Web Key of an account key, members in the
// lexicographic order RFC 7638 needs for the thumbprint.
func jwk(pub *ecdsa.PublicKey) ([]byte, error) {
	if pub.Curve != elliptic.P256() {
		return nil, errors.New("acme: account keys are ECDSA P-256")
	}
	pt, err := pub.Bytes()
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, `{"crv":"P-256","kty":"EC","x":"%s","y":"%s"}`, b64.EncodeToString(pt[1:33]), b64.EncodeToString(pt[33:])), nil
}

// Thumbprint returns the RFC 7638 thumbprint of an account key, the
// second half of key authorizations.
func Thumbprint(pub *ecdsa.PublicKey) (string, error) {
	j, err := jwk(pub)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(j)
	return b64.EncodeToString(sum[:]), nil
}

// signJWS returns the flattened JSON serialization of payload signed with
// key. kid is the account URL; when empty the public key goes in the
// header instead (newAccount). A nil payload is a POST-as-GET.
func signJWS(key *ecdsa.PrivateKey, kid, nonce, url string, payload []byte) ([]byte, error) {
	header := map[string]any{"alg": "ES256", "nonce": nonce, "url": url}
	if kid != "" {
		header["kid"] = kid
	} else {
		j, err := jwk(&key.PublicKey)
		if err != nil {
			return nil, err
		}
		header["jwk"] = jsontext.Value(j)
	}
	h, err := json.Marshal(header)
	if err != nil {
		return nil, err
	}
	protected := b64.EncodeToString(h)
	body := ""
	if payload != nil {
		body = b64.EncodeToString(payload)
	}
	digest := sha256.Sum256([]byte(protected + "." + body))
	der, err := key.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		return nil, err
	}
	var rs struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(der, &rs); err != nil {
		return nil, err
	}
	sig := make([]byte, 64)
	rs.R.FillBytes(sig[:32])
	rs.S.FillBytes(sig[32:])
	return json.Marshal(map[string]string{
		"protected": protected, "payload": body, "signature": b64.EncodeToString(sig),
	})
}
