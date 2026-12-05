package security

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/cbor"
	"github.com/smxgit/tenon/web"
)

// authenticator is a software passkey authenticator for the tests.
type authenticator struct {
	rpID   string
	origin string
	id     []byte
	cose   []byte
	sign   func(msg []byte) []byte
	count  uint32
	flags  byte
	user   []byte
}

func newAuthenticator(t *testing.T, alg int64) *authenticator {
	t.Helper()
	a := &authenticator{rpID: "example.com", origin: "https://example.com", id: make([]byte, 16), flags: flagUP | flagUV | flagBE}
	rand.Read(a.id)
	var e cbor.Encoder
	switch alg {
	case algES256:
		k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		pt, _ := k.PublicKey.Bytes()
		e.Map(5)
		e.Int(1)
		e.Int(2)
		e.Int(3)
		e.Int(algES256)
		e.Int(-1)
		e.Int(1)
		e.Int(-2)
		e.ByteString(pt[1:33])
		e.Int(-3)
		e.ByteString(pt[33:])
		a.sign = func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := ecdsa.SignASN1(rand.Reader, k, h[:])
			return s
		}
	case algEdDSA:
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		e.Map(4)
		e.Int(1)
		e.Int(1)
		e.Int(3)
		e.Int(algEdDSA)
		e.Int(-1)
		e.Int(6)
		e.Int(-2)
		e.ByteString(pub)
		a.sign = func(m []byte) []byte { return ed25519.Sign(priv, m) }
	case algRS256:
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		e.Map(4)
		e.Int(1)
		e.Int(3)
		e.Int(3)
		e.Int(algRS256)
		e.Int(-1)
		e.ByteString(k.N.Bytes())
		e.Int(-2)
		e.ByteString(big.NewInt(int64(k.E)).Bytes())
		a.sign = func(m []byte) []byte {
			h := sha256.Sum256(m)
			s, _ := rsa.SignPKCS1v15(rand.Reader, k, 5 /* crypto.SHA256 */, h[:])
			return s
		}
	}
	a.cose = append([]byte(nil), e.Bytes()...)
	return a
}

func (a *authenticator) authData(attested bool) []byte {
	h := sha256.Sum256([]byte(a.rpID))
	b := append(h[:], a.flags)
	b = binary.BigEndian.AppendUint32(b, a.count)
	if attested {
		b = append(b, make([]byte, 16)...) // AAGUID
		b = binary.BigEndian.AppendUint16(b, uint16(len(a.id)))
		b = append(b, a.id...)
		b = append(b, a.cose...)
	}
	return b
}

func (a *authenticator) clientData(typ string, challenge []byte) []byte {
	b, _ := json.Marshal(map[string]any{
		"type": typ, "challenge": base64.RawURLEncoding.EncodeToString(challenge), "origin": a.origin, "crossOrigin": false,
	})
	return b
}

func (a *authenticator) create(o CreationOptions) RegistrationResponse {
	a.user = o.User.ID
	f := a.flags
	a.flags |= flagAT
	var e cbor.Encoder
	e.Map(3)
	e.Text("fmt")
	e.Text("none")
	e.Text("attStmt")
	e.Map(0)
	e.Text("authData")
	e.ByteString(a.authData(true))
	a.flags = f
	var r RegistrationResponse
	r.ID, r.RawID, r.Type = base64.RawURLEncoding.EncodeToString(a.id), a.id, "public-key"
	r.Response.ClientDataJSON = a.clientData("webauthn.create", o.Challenge)
	r.Response.AttestationObject = e.Bytes()
	r.Response.Transports = []string{"internal", "hybrid", "bogus"}
	return r
}

func (a *authenticator) get(o RequestOptions) LoginResponse {
	a.count++
	var r LoginResponse
	r.ID, r.RawID, r.Type = base64.RawURLEncoding.EncodeToString(a.id), a.id, "public-key"
	r.Response.ClientDataJSON = a.clientData("webauthn.get", o.Challenge)
	r.Response.AuthenticatorData = a.authData(false)
	cd := sha256.Sum256(r.Response.ClientDataJSON)
	r.Response.Signature = a.sign(append(r.Response.AuthenticatorData, cd[:]...))
	r.Response.UserHandle = a.user
	return r
}

// browser runs functions inside requests of one session.
type browser struct {
	h      http.Handler
	cookie *http.Cookie
	fn     func(ctx context.Context)
}

func newBrowser(t *testing.T) *browser {
	b := &browser{}
	mw, err := Sessions(SessionOptions{SessionConfig: SessionConfig{IdleTimeout: time.Hour, AbsoluteTimeout: time.Hour}})
	if err != nil {
		t.Fatal(err)
	}
	b.h = mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { b.fn(r.Context()) }))
	return b
}

func (b *browser) in(f func(ctx context.Context)) {
	b.fn = f
	r := httptest.NewRequest("POST", "https://example.com/", nil)
	if b.cookie != nil {
		r.AddCookie(b.cookie)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		b.cookie = c
	}
}

func newTestPasskeys(t *testing.T, now func() time.Time) *Passkeys {
	t.Helper()
	p, err := NewPasskeys(PasskeyOptions{RPID: "example.com", RPName: "Example", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// register runs a registration and returns the stored passkey.
func register(t *testing.T, p *Passkeys, b *browser, a *authenticator) Passkey {
	t.Helper()
	var o CreationOptions
	var err error
	b.in(func(ctx context.Context) {
		o, err = p.BeginRegistration(ctx, PasskeyUser{ID: NewPasskeyUserID(), Name: "ada@example.com"}, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	r := a.create(o)
	var k Passkey
	b.in(func(ctx context.Context) { k, err = p.FinishRegistration(ctx, r) })
	if err != nil {
		t.Fatalf("FinishRegistration: %v", err)
	}
	return k
}

func login(p *Passkeys, b *browser, a *authenticator, allow []Passkey, stored Passkey, tamper func(*LoginResponse)) (Passkey, error) {
	var o RequestOptions
	var err error
	b.in(func(ctx context.Context) { o, err = p.BeginLogin(ctx, allow) })
	if err != nil {
		return Passkey{}, err
	}
	r := a.get(o)
	if tamper != nil {
		tamper(&r)
	}
	var k Passkey
	b.in(func(ctx context.Context) {
		k, err = p.FinishLogin(ctx, r, func(_ context.Context, id []byte) (Passkey, error) {
			if string(id) != string(stored.ID) {
				return Passkey{}, ErrNoPasskey
			}
			return stored, nil
		})
	})
	return k, err
}

func TestPasskeyAlgorithms(t *testing.T) {
	for name, alg := range map[string]int64{"ES256": algES256, "EdDSA": algEdDSA, "RS256": algRS256} {
		t.Run(name, func(t *testing.T) {
			p := newTestPasskeys(t, nil)
			b := newBrowser(t)
			a := newAuthenticator(t, alg)
			k := register(t, p, b, a)
			if string(k.ID) != string(a.id) || !k.BackupEligible || k.BackedUp || strings.Join(k.Transports, ",") != "internal,hybrid" {
				t.Fatalf("passkey = %+v", k)
			}
			for range 2 {
				k2, err := login(p, b, a, nil, k, nil)
				if err != nil {
					t.Fatalf("login: %v", err)
				}
				if k2.SignCount != a.count {
					t.Fatalf("counter = %d, want %d", k2.SignCount, a.count)
				}
				k = k2
			}
		})
	}
}

func TestPasskeyRefusals(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := newTestPasskeys(t, func() time.Time { return now })
	b := newBrowser(t)
	a := newAuthenticator(t, algES256)
	k := register(t, p, b, a)

	for name, tamper := range map[string]func(*LoginResponse){
		"signature": func(r *LoginResponse) { r.Response.Signature[len(r.Response.Signature)-1] ^= 1 },
		"origin": func(r *LoginResponse) {
			r.Response.ClientDataJSON = []byte(strings.Replace(string(r.Response.ClientDataJSON), "example.com", "evil.example", 1))
		},
		"type": func(r *LoginResponse) {
			r.Response.ClientDataJSON = []byte(strings.Replace(string(r.Response.ClientDataJSON), "webauthn.get", "webauthn.create", 1))
		},
		"user handle":   func(r *LoginResponse) { r.Response.UserHandle = []byte("someone else") },
		"no handle":     func(r *LoginResponse) { r.Response.UserHandle = nil },
		"id mismatch":   func(r *LoginResponse) { r.ID = "AAAA" },
		"rp hash":       func(r *LoginResponse) { r.Response.AuthenticatorData[0] ^= 1 },
		"trailing data": func(r *LoginResponse) { r.Response.AuthenticatorData = append(r.Response.AuthenticatorData, 0) },
	} {
		if _, err := login(p, b, a, nil, k, tamper); err == nil {
			t.Errorf("%s: accepted", name)
		} else if e, ok := errors.AsType[*web.Error](err); !ok || e.Status != 401 {
			t.Errorf("%s: %v", name, err)
		}
	}

	check := func(name string, f func() (Passkey, error)) {
		t.Helper()
		if _, err := f(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	a.flags &^= flagUV
	check("no user verification", func() (Passkey, error) { return login(p, b, a, nil, k, nil) })
	a.flags |= flagUV
	a.flags &^= flagBE
	check("backup eligibility changed", func() (Passkey, error) { return login(p, b, a, nil, k, nil) })
	a.flags |= flagBE

	k.SignCount = a.count + 5
	check("cloned counter", func() (Passkey, error) { return login(p, b, a, nil, k, nil) })
	k.SignCount = 0

	other := Passkey{ID: []byte("another")}
	check("not allowed", func() (Passkey, error) { return login(p, b, a, []Passkey{other}, k, nil) })
	check("unknown passkey", func() (Passkey, error) { return login(p, b, a, nil, Passkey{ID: []byte("x")}, nil) })

	// Replay: the same answer twice.
	var o RequestOptions
	b.in(func(ctx context.Context) { o, _ = p.BeginLogin(ctx, nil) })
	r := a.get(o)
	find := func(context.Context, []byte) (Passkey, error) { return k, nil }
	var err error
	b.in(func(ctx context.Context) { _, err = p.FinishLogin(ctx, r, find) })
	if err != nil {
		t.Fatal(err)
	}
	b.in(func(ctx context.Context) { _, err = p.FinishLogin(ctx, r, find) })
	if err == nil {
		t.Error("replayed assertion accepted")
	}

	// Expired ceremony.
	b.in(func(ctx context.Context) { o, _ = p.BeginLogin(ctx, nil) })
	r = a.get(o)
	now = now.Add(6 * time.Minute)
	b.in(func(ctx context.Context) { _, err = p.FinishLogin(ctx, r, find) })
	if err == nil {
		t.Error("expired challenge accepted")
	}

	// A failing store is a server error, not a 401.
	b.in(func(ctx context.Context) { o, _ = p.BeginLogin(ctx, nil) })
	r = a.get(o)
	b.in(func(ctx context.Context) {
		_, err = p.FinishLogin(ctx, r, func(context.Context, []byte) (Passkey, error) { return Passkey{}, errors.New("db down") })
	})
	if _, ok := errors.AsType[*web.Error](err); ok || err == nil {
		t.Errorf("store failure = %v", err)
	}
}

func TestPasskeyRegistrationRefusals(t *testing.T) {
	p := newTestPasskeys(t, nil)
	for name, tamper := range map[string]func(*authenticator, *RegistrationResponse){
		"no ceremony": nil,
		"origin": func(a *authenticator, r *RegistrationResponse) {
			a.origin = "https://example.com.evil"
			r.Response.ClientDataJSON = a.clientData("webauthn.create", nil)
		},
		"raw id":   func(a *authenticator, r *RegistrationResponse) { r.RawID, r.ID = []byte("other"), "b3RoZXI" },
		"bad cbor": func(a *authenticator, r *RegistrationResponse) { r.Response.AttestationObject = []byte{0xff} },
	} {
		b := newBrowser(t)
		a := newAuthenticator(t, algES256)
		var o CreationOptions
		if tamper != nil {
			b.in(func(ctx context.Context) { o, _ = p.BeginRegistration(ctx, PasskeyUser{ID: []byte{1}, Name: "u"}, nil) })
		}
		r := a.create(o)
		if tamper != nil {
			tamper(a, &r)
			if name == "origin" {
				r.Response.ClientDataJSON = a.clientData("webauthn.create", o.Challenge)
			}
		}
		var err error
		b.in(func(ctx context.Context) { _, err = p.FinishRegistration(ctx, r) })
		if e, ok := errors.AsType[*web.Error](err); !ok || e.Status != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestNewPasskeys(t *testing.T) {
	for _, o := range []PasskeyOptions{
		{}, {RPID: "Example.com"}, {RPID: "example.com:443"},
		{RPID: "example.com", Origins: []string{"https://evil.com"}},
		{RPID: "example.com", Origins: []string{"http://example.com"}},
		{RPID: "example.com", Origins: []string{"https://example.com/path"}},
		{RPID: "example.com", Origins: []string{"https://notexample.com"}},
	} {
		if _, err := NewPasskeys(o); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
	for _, o := range []PasskeyOptions{
		{RPID: "example.com", Origins: []string{"https://app.example.com", "https://example.com:8443"}},
		{RPID: "localhost", Origins: []string{"http://localhost:8080"}},
	} {
		if _, err := NewPasskeys(o); err != nil {
			t.Errorf("%+v: %v", o, err)
		}
	}
}

func TestPasskeyOptionsJSON(t *testing.T) {
	p := newTestPasskeys(t, nil)
	b := newBrowser(t)
	var out []byte
	b.in(func(ctx context.Context) {
		o, _ := p.BeginRegistration(ctx, PasskeyUser{ID: []byte{0xff, 0xfe}, Name: "ada"}, []Passkey{{ID: []byte{1}, Transports: []string{"usb"}}})
		out, _ = json.Marshal(o)
	})
	s := string(out)
	for _, want := range []string{`"user":{"id":"__4","name":"ada","displayName":"ada"}`, `"rp":{"id":"example.com","name":"Example"}`,
		`{"type":"public-key","alg":-7}`, `"excludeCredentials":[{"type":"public-key","id":"AQ","transports":["usb"]}]`,
		`"residentKey":"required","userVerification":"required"`, `"attestation":"none"`, `"timeout":300000`} {
		if !strings.Contains(s, want) {
			t.Errorf("options lack %s:\n%s", want, s)
		}
	}
	var r LoginResponse
	if err := json.Unmarshal([]byte(`{"id":"AQ","rawId":"AQ","type":"public-key","response":{"signature":"AQI="}}`), &r); err != nil ||
		string(r.Response.Signature) != "\x01\x02" {
		t.Fatalf("decode = %+v %v", r, err)
	}
}

func FuzzPasskeyAuthData(f *testing.F) {
	a := newAuthenticator(&testing.T{}, algES256)
	a.flags |= flagAT
	f.Add(a.authData(true), true)
	f.Add(a.cose, false)
	p, _ := NewPasskeys(PasskeyOptions{RPID: "example.com"})
	f.Fuzz(func(t *testing.T, b []byte, create bool) {
		_, _ = p.parseAuthData(b, create)
		_, _ = coseVerifier(b)
	})
}

// TestBrowserJSONExtraMembers decodes a response shaped like Chrome's
// toJSON(), with members Tenon ignores, under the strict options request
// bodies use.
func TestBrowserJSONExtraMembers(t *testing.T) {
	body := `{"credential":{"id":"AQ","rawId":"AQ","type":"public-key","authenticatorAttachment":"platform",
	"clientExtensionResults":{"credProps":{"rk":true}},
	"response":{"clientDataJSON":"e30","attestationObject":"oA","transports":["internal"],
	"publicKey":"MFkw","publicKeyAlgorithm":-7,"authenticatorData":"AA"}}}`
	var in struct {
		Credential RegistrationResponse `json:"credential"`
	}
	if err := json.Unmarshal([]byte(body), &in, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if string(in.Credential.RawID) != "\x01" || in.Credential.Response.Transports[0] != "internal" {
		t.Fatalf("%+v", in.Credential)
	}
	var l struct {
		Credential LoginResponse `json:"credential"`
	}
	login := `{"credential":{"id":"AQ","rawId":"AQ","type":"public-key","authenticatorAttachment":"platform","clientExtensionResults":{},
	"response":{"clientDataJSON":"e30","authenticatorData":"AA","signature":"AQ","userHandle":"AQ"}}}`
	if err := json.Unmarshal([]byte(login), &l, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
}
