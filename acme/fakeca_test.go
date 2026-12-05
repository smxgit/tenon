package acme

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCA is a minimal ACME server (RFC 8555) that checks what a real CA
// checks: JWS signatures, nonces, URLs and accounts, and validates
// challenges by connecting to the server under test.
type fakeCA struct {
	t    *testing.T
	srv  *httptest.Server
	key  *ecdsa.PrivateKey
	cert *x509.Certificate

	// target is the host:port the challenges are checked against.
	target   string
	lifetime time.Duration
	ari      bool
	window   func(*x509.Certificate) (start, end time.Time)
	badNonce int // how many requests to refuse with badNonce

	nonceMu  sync.Mutex
	nonces   map[string]bool
	mu       sync.Mutex
	accounts map[string]*ecdsa.PublicKey // by account URL
	orders   map[string]*fakeOrder
	authzs   map[string]*fakeAuthz
	certs    map[string][]byte // PEM chains by ID
	issued   []*x509.Certificate
	replaces []string
	seq      int
}

type fakeOrder struct {
	Order
	account string
	authzs  []string
	certID  string
}

type fakeAuthz struct {
	Authorization
	account string
}

func newFakeCA(t *testing.T) *fakeCA {
	t.Helper()
	ca := &fakeCA{t: t, lifetime: 90 * 24 * time.Hour, nonces: map[string]bool{}, accounts: map[string]*ecdsa.PublicKey{},
		orders: map[string]*fakeOrder{}, authzs: map[string]*fakeAuthz{}, certs: map[string][]byte{}}
	ca.key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Fake ACME CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(10 * 365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, SubjectKeyId: []byte{1, 2, 3, 4},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &ca.key.PublicKey, ca.key)
	ca.cert, _ = x509.ParseCertificate(der)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /dir", ca.directory)
	mux.HandleFunc("HEAD /nonce", func(w http.ResponseWriter, r *http.Request) { ca.nonce(w) })
	mux.HandleFunc("POST /", ca.post)
	mux.HandleFunc("GET /renewal/{id}", ca.renewal)
	ca.srv = httptest.NewTLSServer(mux)
	t.Cleanup(ca.srv.Close)
	return ca
}

func (ca *fakeCA) url(path string) string { return ca.srv.URL + path }

// roots trusts the CA's certificates, for clients of the server under test.
func (ca *fakeCA) roots() *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(ca.cert)
	return p
}

func (ca *fakeCA) directory(w http.ResponseWriter, r *http.Request) {
	d := map[string]any{
		"newNonce": ca.url("/nonce"), "newAccount": ca.url("/new-account"), "newOrder": ca.url("/new-order"),
		"meta": map[string]any{"termsOfService": "https://ca.example/tos"},
	}
	if ca.ari {
		d["renewalInfo"] = ca.url("/renewal")
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, d)
}

func (ca *fakeCA) nonce(w http.ResponseWriter) {
	b := make([]byte, 12)
	rand.Read(b)
	n := b64.EncodeToString(b)
	ca.nonceMu.Lock()
	ca.nonces[n] = true
	ca.nonceMu.Unlock()
	w.Header().Set("Replay-Nonce", n)
	w.Header().Set("Cache-Control", "no-store")
}

func (ca *fakeCA) problem(w http.ResponseWriter, status int, typ, detail string) {
	ca.nonce(w)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, map[string]any{"type": "urn:ietf:params:acme:error:" + typ, "detail": detail, "status": status})
}

func (ca *fakeCA) reply(w http.ResponseWriter, status int, v any) {
	ca.nonce(w)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, v)
}

// verify checks a JWS and returns the account URL (empty for a new
// account with its key) and the payload.
func (ca *fakeCA) verify(r *http.Request) (account string, key *ecdsa.PublicKey, payload []byte, err error) {
	if r.Header.Get("Content-Type") != "application/jose+json" {
		return "", nil, nil, fmt.Errorf("content type %q", r.Header.Get("Content-Type"))
	}
	body, _ := io.ReadAll(r.Body)
	var jws struct {
		Protected string `json:"protected"`
		Payload   string `json:"payload"`
		Signature string `json:"signature"`
	}
	if err := json.Unmarshal(body, &jws); err != nil {
		return "", nil, nil, err
	}
	hb, _ := b64.DecodeString(jws.Protected)
	var h struct {
		Alg   string `json:"alg"`
		Nonce string `json:"nonce"`
		URL   string `json:"url"`
		Kid   string `json:"kid"`
		JWK   *struct {
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"jwk"`
	}
	if err := json.Unmarshal(hb, &h); err != nil {
		return "", nil, nil, err
	}
	if h.Alg != "ES256" {
		return "", nil, nil, fmt.Errorf("alg %q", h.Alg)
	}
	if h.URL != ca.url(r.URL.Path) {
		return "", nil, nil, fmt.Errorf("url %q for %s", h.URL, r.URL.Path)
	}
	ca.nonceMu.Lock()
	ok := ca.nonces[h.Nonce]
	delete(ca.nonces, h.Nonce)
	ca.nonceMu.Unlock()
	if !ok {
		return "", nil, nil, errBadNonce
	}
	if (h.JWK == nil) == (h.Kid == "") {
		return "", nil, nil, fmt.Errorf("need exactly one of jwk and kid")
	}
	if h.JWK != nil {
		x, _ := b64.DecodeString(h.JWK.X)
		y, _ := b64.DecodeString(h.JWK.Y)
		key, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), slices.Concat([]byte{4}, x, y))
		if err != nil {
			return "", nil, nil, err
		}
	} else {
		ca.mu.Lock()
		key = ca.accounts[h.Kid]
		ca.mu.Unlock()
		if key == nil {
			return "", nil, nil, fmt.Errorf("unknown account %q", h.Kid)
		}
		account = h.Kid
	}
	sig, _ := b64.DecodeString(jws.Signature)
	if len(sig) != 64 {
		return "", nil, nil, fmt.Errorf("signature of %d bytes", len(sig))
	}
	digest := sha256.Sum256([]byte(jws.Protected + "." + jws.Payload))
	if !ecdsa.Verify(key, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return "", nil, nil, fmt.Errorf("bad signature")
	}
	payload, _ = b64.DecodeString(jws.Payload)
	if jws.Payload == "" {
		payload = nil
	}
	return account, key, payload, nil
}

var errBadNonce = fmt.Errorf("bad nonce")

func (ca *fakeCA) post(w http.ResponseWriter, r *http.Request) {
	ca.mu.Lock()
	refuse := ca.badNonce > 0
	if refuse {
		ca.badNonce--
	}
	ca.mu.Unlock()
	if refuse {
		ca.problem(w, 400, "badNonce", "try again")
		return
	}
	account, key, payload, err := ca.verify(r)
	if err == errBadNonce {
		ca.problem(w, 400, "badNonce", "unknown nonce")
		return
	}
	if err != nil {
		ca.problem(w, 400, "malformed", err.Error())
		return
	}
	path := r.URL.Path
	ca.mu.Lock()
	defer ca.mu.Unlock()
	switch {
	case path == "/new-account":
		var p struct {
			TermsOfServiceAgreed bool `json:"termsOfServiceAgreed"`
		}
		_ = json.Unmarshal(payload, &p)
		if !p.TermsOfServiceAgreed {
			ca.problem(w, 403, "userActionRequired", "agree to the terms")
			return
		}
		for u, k := range ca.accounts {
			if k.Equal(key) {
				w.Header().Set("Location", u)
				ca.reply(w, 200, map[string]string{"status": "valid"})
				return
			}
		}
		u := ca.url(fmt.Sprintf("/account/%d", len(ca.accounts)+1))
		ca.accounts[u] = key
		w.Header().Set("Location", u)
		ca.reply(w, 201, map[string]string{"status": "valid"})
	case account == "":
		ca.problem(w, 400, "malformed", "kid required")
	case path == "/new-order":
		var p struct {
			Identifiers []Identifier `json:"identifiers"`
			Replaces    string       `json:"replaces"`
		}
		_ = json.Unmarshal(payload, &p)
		if p.Replaces != "" {
			ca.replaces = append(ca.replaces, p.Replaces)
		}
		ca.seq++
		id := fmt.Sprint(ca.seq)
		o := &fakeOrder{account: account}
		o.Status, o.Identifiers, o.Finalize = "pending", p.Identifiers, ca.url("/finalize/"+id)
		for i, ident := range p.Identifiers {
			aid := fmt.Sprintf("%s-%d", id, i)
			a := &fakeAuthz{account: account}
			a.Status, a.Identifier = "pending", ident
			for _, typ := range []string{HTTP01, TLSALPN01, "dns-01"} {
				tok := make([]byte, 16)
				rand.Read(tok)
				a.Challenges = append(a.Challenges, Challenge{Type: typ, URL: ca.url("/chall/" + aid + "/" + typ), Status: "pending", Token: b64.EncodeToString(tok)})
			}
			ca.authzs[aid] = a
			o.Authorizations = append(o.Authorizations, ca.url("/authz/"+aid))
			o.authzs = append(o.authzs, aid)
		}
		ca.orders[id] = o
		w.Header().Set("Location", ca.url("/order/"+id))
		ca.reply(w, 201, o.Order)
	case strings.HasPrefix(path, "/authz/"):
		a := ca.authzs[strings.TrimPrefix(path, "/authz/")]
		if a == nil || a.account != account || payload != nil {
			ca.problem(w, 404, "malformed", "no such authorization")
			return
		}
		ca.reply(w, 200, a.Authorization)
	case strings.HasPrefix(path, "/chall/"):
		parts := strings.Split(strings.TrimPrefix(path, "/chall/"), "/")
		a := ca.authzs[parts[0]]
		if a == nil || a.account != account {
			ca.problem(w, 404, "malformed", "no such challenge")
			return
		}
		i := slices.IndexFunc(a.Challenges, func(c Challenge) bool { return c.Type == parts[1] })
		ch := &a.Challenges[i]
		thumb, _ := Thumbprint(ca.accounts[account])
		ka := ch.Token + "." + thumb
		ca.mu.Unlock()
		verr := ca.validate(ch.Type, a.Identifier.Value, ch.Token, ka)
		ca.mu.Lock()
		if verr != nil {
			ch.Status, a.Status = "invalid", "invalid"
			ch.Error = &Error{Type: "urn:ietf:params:acme:error:unauthorized", Detail: verr.Error()}
		} else {
			ch.Status, a.Status = "valid", "valid"
		}
		ca.reply(w, 200, ch)
	case strings.HasPrefix(path, "/order/"):
		o := ca.orders[strings.TrimPrefix(path, "/order/")]
		if o == nil || o.account != account {
			ca.problem(w, 404, "malformed", "no such order")
			return
		}
		if o.Status == "pending" {
			ready := true
			for _, aid := range o.authzs {
				switch ca.authzs[aid].Status {
				case "invalid":
					o.Status = "invalid"
				case "valid":
				default:
					ready = false
				}
			}
			if ready && o.Status == "pending" {
				o.Status = "ready"
			}
		}
		ca.reply(w, 200, o.Order)
	case strings.HasPrefix(path, "/finalize/"):
		id := strings.TrimPrefix(path, "/finalize/")
		o := ca.orders[id]
		if o == nil || o.account != account {
			ca.problem(w, 404, "malformed", "no such order")
			return
		}
		if o.Status != "ready" {
			ca.problem(w, 403, "orderNotReady", "order is "+o.Status)
			return
		}
		var p struct {
			CSR string `json:"csr"`
		}
		_ = json.Unmarshal(payload, &p)
		der, _ := b64.DecodeString(p.CSR)
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil || csr.CheckSignature() != nil {
			ca.problem(w, 400, "badCSR", "bad CSR")
			return
		}
		var want []string
		for _, i := range o.Identifiers {
			want = append(want, i.Value)
		}
		got := slices.Clone(csr.DNSNames)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			ca.problem(w, 400, "badCSR", "names differ from the order")
			return
		}
		serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
		serial.SetBit(serial, 127, 1) // a leading 1 bit, to test the DER padding of CertID
		tmpl := &x509.Certificate{
			SerialNumber: serial, DNSNames: csr.DNSNames,
			NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(ca.lifetime),
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		}
		leaf, _ := x509.CreateCertificate(rand.Reader, tmpl, ca.cert, csr.PublicKey, ca.key)
		lc, _ := x509.ParseCertificate(leaf)
		ca.issued = append(ca.issued, lc)
		var buf bytes.Buffer
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: leaf})
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: ca.cert.Raw})
		ca.certs[id] = buf.Bytes()
		o.Status, o.Certificate = "valid", ca.url("/cert/"+id)
		ca.reply(w, 200, o.Order)
	case strings.HasPrefix(path, "/cert/"):
		c := ca.certs[strings.TrimPrefix(path, "/cert/")]
		if c == nil {
			ca.problem(w, 404, "malformed", "no such certificate")
			return
		}
		ca.nonce(w)
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_, _ = w.Write(c)
	default:
		ca.problem(w, 404, "malformed", "unknown endpoint "+path)
	}
}

// validate checks a challenge against the server under test.
func (ca *fakeCA) validate(typ, name, token, keyAuth string) error {
	switch typ {
	case HTTP01:
		req, _ := http.NewRequest("GET", "http://"+ca.target+"/.well-known/acme-challenge/"+token, nil)
		req.Host = name
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || string(b) != keyAuth {
			return fmt.Errorf("http-01: %d %q", resp.StatusCode, b)
		}
		return nil
	case TLSALPN01:
		conn, err := tls.Dial("tcp", ca.target, &tls.Config{ServerName: name, NextProtos: []string{ALPNProto}, InsecureSkipVerify: true})
		if err != nil {
			return err
		}
		defer conn.Close()
		st := conn.ConnectionState()
		if st.NegotiatedProtocol != ALPNProto {
			return fmt.Errorf("tls-alpn-01: protocol %q", st.NegotiatedProtocol)
		}
		c := st.PeerCertificates[0]
		if !slices.Equal(c.DNSNames, []string{name}) {
			return fmt.Errorf("tls-alpn-01: names %v", c.DNSNames)
		}
		want := sha256.Sum256([]byte(keyAuth))
		for _, e := range c.Extensions {
			if e.Id.Equal(idPeACMEIdentifier) {
				var got []byte
				if _, err := asn1.Unmarshal(e.Value, &got); err != nil || !e.Critical || !bytes.Equal(got, want[:]) {
					return fmt.Errorf("tls-alpn-01: bad acmeIdentifier")
				}
				return nil
			}
		}
		return fmt.Errorf("tls-alpn-01: no acmeIdentifier")
	}
	return fmt.Errorf("challenge %s not supported by the fake CA", typ)
}

func (ca *fakeCA) renewal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ca.mu.Lock()
	defer ca.mu.Unlock()
	for _, c := range ca.issued {
		if cid, _ := CertID(c); cid == id {
			start, end := ca.window(c)
			w.Header().Set("Retry-After", "21600")
			w.Header().Set("Content-Type", "application/json")
			_ = json.MarshalWrite(w, map[string]any{"suggestedWindow": map[string]time.Time{"start": start, "end": end}})
			return
		}
	}
	http.NotFound(w, r)
}

// context for the tests.
func testCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}
