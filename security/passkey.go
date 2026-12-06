package security

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/cbor"
	"github.com/smxgit/tenon/web"
)

// Passkeys registers and checks passkeys (WebAuthn Level 3). The browser
// side is navigator.credentials.create/get with the options returned here,
// parsed by PublicKeyCredential.parseCreationOptionsFromJSON and
// parseRequestOptionsFromJSON, and the credential's toJSON() sent back.
//
// Attestation is not requested ("none"): Tenon checks that the user holds
// the key, not which device made it.
type Passkeys struct {
	rpID    string
	rpHash  [32]byte
	rpName  string
	origins []string
	uv      bool
	timeout time.Duration
	now     func() time.Time
}

// PasskeyOptions configures [NewPasskeys].
type PasskeyOptions struct {
	// RPID is the domain passkeys are bound to, such as "example.com".
	// Passkeys made for it work on its subdomains too, and on no other site.
	RPID string
	// RPName is the name authenticators show; it defaults to RPID.
	RPName string
	// Origins are the exact origins allowed to use the passkeys; the
	// default is "https://" + RPID. Each must be RPID or a subdomain, over
	// https (http only for localhost).
	Origins []string
	// UserVerificationPreferred accepts a passkey used without PIN or
	// biometrics. By default user verification is required, so that a
	// passkey alone is a full login.
	UserVerificationPreferred bool
	// Timeout is how long a ceremony may take; the default is 5 minutes.
	Timeout time.Duration
	// Now is the clock, for tests; nil means time.Now.
	Now func() time.Time
}

// NewPasskeys returns passkey (WebAuthn) login for the site o describes:
// sign-in without password, with the device's biometrics or PIN. It
// checks o first.
func NewPasskeys(o PasskeyOptions) (*Passkeys, error) {
	id := o.RPID
	if id == "" || id != strings.ToLower(id) || strings.ContainsAny(id, ":/ ") || strings.Trim(id, ".") != id {
		return nil, fmt.Errorf("security: passkey RP ID %q is not a lowercase domain name", id)
	}
	p := &Passkeys{rpID: id, rpHash: sha256.Sum256([]byte(id)), rpName: o.RPName, uv: !o.UserVerificationPreferred,
		timeout: o.Timeout, now: o.Now}
	if p.rpName == "" {
		p.rpName = id
	}
	if p.timeout <= 0 {
		p.timeout = 5 * time.Minute
	}
	if p.now == nil {
		p.now = time.Now
	}
	origins := o.Origins
	if len(origins) == 0 {
		origins = []string{"https://" + id}
	}
	for _, o := range origins {
		u, err := url.Parse(o)
		if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil || u.Fragment != "" {
			return nil, fmt.Errorf("security: passkey origin %q is not scheme://host[:port]", o)
		}
		host := u.Hostname()
		if host != id && !strings.HasSuffix(host, "."+id) {
			return nil, fmt.Errorf("security: passkey origin %q is not on %s", o, id)
		}
		if u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || strings.HasSuffix(host, ".localhost"))) {
			return nil, fmt.Errorf("security: passkey origin %q must use https", o)
		}
		p.origins = append(p.origins, strings.ToLower(u.Scheme+"://"+u.Host))
	}
	return p, nil
}

// Passkey is a registered credential, to store with its user. Store the
// value FinishLogin returns after each login: its counter changes.
type Passkey struct {
	ID         []byte   `json:"id"`
	PublicKey  []byte   `json:"public_key"` // COSE_Key
	UserHandle []byte   `json:"user_handle"`
	SignCount  uint32   `json:"sign_count"`
	Transports []string `json:"transports,omitempty"`
	// BackupEligible reports a passkey that can be synced (it never
	// changes); BackedUp reports that it currently is.
	BackupEligible bool `json:"backup_eligible"`
	BackedUp       bool `json:"backed_up"`
}

// PasskeyUser is the account a passkey is created for. ID is an opaque
// handle of at most 64 bytes, never an email or a name: authenticators
// store it, and logins return it. Use [NewPasskeyUserID] once per user.
type PasskeyUser struct {
	ID          []byte
	Name        string // the login name, shown in account pickers
	DisplayName string
}

// NewPasskeyUserID returns a random 32-byte user handle.
func NewPasskeyUserID() []byte {
	b := make([]byte, 32)
	rand.Read(b)
	return b
}

// Base64URL is bytes encoded in JSON as unpadded base64url, as WebAuthn's
// JSON forms use.
type Base64URL []byte

// MarshalText encodes b.
func (b Base64URL) MarshalText() ([]byte, error) {
	return []byte(base64.RawURLEncoding.EncodeToString(b)), nil
}

// UnmarshalText decodes base64url, with or without padding.
func (b *Base64URL) UnmarshalText(t []byte) error {
	d, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(string(t), "="))
	if err != nil {
		return err
	}
	*b = d
	return nil
}

// CreationOptions is the JSON for PublicKeyCredential.parseCreationOptionsFromJSON.
type CreationOptions struct {
	Challenge              Base64URL        `json:"challenge"`
	RP                     rpEntity         `json:"rp"`
	User                   userEntity       `json:"user"`
	PubKeyCredParams       []credParam      `json:"pubKeyCredParams"`
	Timeout                int64            `json:"timeout"`
	ExcludeCredentials     []credDescriptor `json:"excludeCredentials,omitempty"`
	AuthenticatorSelection authenticatorSel `json:"authenticatorSelection"`
	Attestation            string           `json:"attestation"`
	Extensions             map[string]bool  `json:"extensions,omitempty"`
}

// RequestOptions is the JSON for PublicKeyCredential.parseRequestOptionsFromJSON.
type RequestOptions struct {
	Challenge        Base64URL        `json:"challenge"`
	RPID             string           `json:"rpId"`
	Timeout          int64            `json:"timeout"`
	AllowCredentials []credDescriptor `json:"allowCredentials,omitempty"`
	UserVerification string           `json:"userVerification"`
}

type rpEntity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type userEntity struct {
	ID          Base64URL `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"displayName"`
}

type credParam struct {
	Type string `json:"type"`
	Alg  int64  `json:"alg"`
}

type credDescriptor struct {
	Type       string    `json:"type"`
	ID         Base64URL `json:"id"`
	Transports []string  `json:"transports,omitempty"`
}

type authenticatorSel struct {
	ResidentKey      string `json:"residentKey"`
	UserVerification string `json:"userVerification"`
}

// RegistrationResponse is the JSON of a created credential (toJSON()).
type RegistrationResponse struct {
	ID       string    `json:"id"`
	RawID    Base64URL `json:"rawId"`
	Type     string    `json:"type"`
	Response struct {
		ClientDataJSON    Base64URL `json:"clientDataJSON"`
		AttestationObject Base64URL `json:"attestationObject"`
		Transports        []string  `json:"transports"`
	} `json:"response"`
}

// LoginResponse is the JSON of an assertion (toJSON()).
type LoginResponse struct {
	ID       string    `json:"id"`
	RawID    Base64URL `json:"rawId"`
	Type     string    `json:"type"`
	Response struct {
		ClientDataJSON    Base64URL `json:"clientDataJSON"`
		AuthenticatorData Base64URL `json:"authenticatorData"`
		Signature         Base64URL `json:"signature"`
		UserHandle        Base64URL `json:"userHandle"`
	} `json:"response"`
}

// UnmarshalJSON decodes the browser's JSON and ignores members Tenon does
// not use (authenticatorAttachment, clientExtensionResults, publicKey...):
// browsers add members as WebAuthn evolves, so this type accepts them even
// where request bodies otherwise refuse unknown members.
func (r *RegistrationResponse) UnmarshalJSON(b []byte) error {
	type plain RegistrationResponse
	return json.Unmarshal(b, (*plain)(r))
}

// UnmarshalJSON decodes the browser's JSON and ignores members Tenon does
// not use, as for [RegistrationResponse].
func (r *LoginResponse) UnmarshalJSON(b []byte) error {
	type plain LoginResponse
	return json.Unmarshal(b, (*plain)(r))
}

// COSE algorithms accepted, in order of preference.
const (
	algES256 = -7
	algEdDSA = -8
	algRS256 = -257
)

// ErrNoPasskey is returned by the find function of FinishLogin for an
// unknown credential.
var ErrNoPasskey = errors.New("security: no such passkey")

var (
	errRegistration = web.BadRequest("the passkey could not be registered")
	errPasskeyLogin = web.Unauthorized("the passkey was not accepted")
)

const passkeyKey = "tenon.passkey"

// ceremony is the pending challenge, kept in the session.
type ceremony struct {
	Kind      string   `json:"k"`
	Challenge []byte   `json:"c"`
	Expires   int64    `json:"e"`
	User      []byte   `json:"u,omitempty"`
	Allow     [][]byte `json:"a,omitempty"`
}

func (p *Passkeys) begin(ctx context.Context, c ceremony) ([]byte, error) {
	c.Challenge = make([]byte, 32)
	rand.Read(c.Challenge)
	c.Expires = p.now().Add(p.timeout).Unix()
	return c.Challenge, SetValue(SessionOf(ctx), passkeyKey, c)
}

// take returns the pending ceremony of kind and forgets it: a challenge
// serves once.
func (p *Passkeys) take(ctx context.Context, kind string) (ceremony, error) {
	s := SessionOf(ctx)
	c, ok := GetValue[ceremony](s, passkeyKey)
	s.Delete(passkeyKey)
	switch {
	case !ok:
		return c, errors.New("no ceremony in progress")
	case c.Kind != kind:
		return c, fmt.Errorf("ceremony is %q, not %q", c.Kind, kind)
	case p.now().Unix() > c.Expires:
		return c, errors.New("ceremony expired")
	}
	return c, nil
}

func (p *Passkeys) uvString() string {
	if p.uv {
		return "required"
	}
	return "preferred"
}

func descriptors(keys []Passkey) []credDescriptor {
	var d []credDescriptor
	for _, k := range keys {
		d = append(d, credDescriptor{Type: "public-key", ID: k.ID, Transports: k.Transports})
	}
	return d
}

// BeginRegistration starts adding a passkey to u; exclude lists the
// passkeys u already has, so that one authenticator is not added twice.
// Send the options to the browser.
func (p *Passkeys) BeginRegistration(ctx context.Context, u PasskeyUser, exclude []Passkey) (CreationOptions, error) {
	if len(u.ID) == 0 || len(u.ID) > 64 {
		return CreationOptions{}, errors.New("security: passkey user ID must be 1 to 64 bytes")
	}
	ch, err := p.begin(ctx, ceremony{Kind: "create", User: u.ID})
	if err != nil {
		return CreationOptions{}, err
	}
	display := u.DisplayName
	if display == "" {
		display = u.Name
	}
	return CreationOptions{
		Challenge: ch,
		RP:        rpEntity{ID: p.rpID, Name: p.rpName},
		User:      userEntity{ID: u.ID, Name: u.Name, DisplayName: display},
		PubKeyCredParams: []credParam{
			{"public-key", algES256}, {"public-key", algEdDSA}, {"public-key", algRS256},
		},
		Timeout:                p.timeout.Milliseconds(),
		ExcludeCredentials:     descriptors(exclude),
		AuthenticatorSelection: authenticatorSel{ResidentKey: "required", UserVerification: p.uvString()},
		Attestation:            "none",
		Extensions:             map[string]bool{"credProps": true},
	}, nil
}

// FinishRegistration checks the browser's answer and returns the passkey
// to store for the user given to BeginRegistration. Errors are a 400
// whose cause is logged.
func (p *Passkeys) FinishRegistration(ctx context.Context, r RegistrationResponse) (Passkey, error) {
	k, err := p.finishRegistration(ctx, r)
	if err != nil {
		return Passkey{}, errRegistration.WithCause(err)
	}
	return k, nil
}

func (p *Passkeys) finishRegistration(ctx context.Context, r RegistrationResponse) (Passkey, error) {
	c, err := p.take(ctx, "create")
	if err != nil {
		return Passkey{}, err
	}
	if err := checkID(r.Type, r.ID, r.RawID); err != nil {
		return Passkey{}, err
	}
	if err := p.checkClientData(r.Response.ClientDataJSON, "webauthn.create", c.Challenge); err != nil {
		return Passkey{}, err
	}
	att, err := cbor.DecodeAll(r.Response.AttestationObject)
	if err != nil || att.Kind != cbor.Map {
		return Passkey{}, fmt.Errorf("attestation object: %v", err)
	}
	raw, ok := att.GetText("authData")
	if !ok || raw.Kind != cbor.Bytes {
		return Passkey{}, errors.New("attestation object has no authData")
	}
	ad, err := p.parseAuthData(raw.Bytes, true)
	if err != nil {
		return Passkey{}, err
	}
	if !bytes.Equal(ad.credID, r.RawID) {
		return Passkey{}, errors.New("credential ID differs from rawId")
	}
	var transports []string
	for _, t := range r.Response.Transports {
		if slices.Contains([]string{"ble", "hybrid", "internal", "nfc", "smart-card", "usb"}, t) && !slices.Contains(transports, t) {
			transports = append(transports, t)
		}
	}
	return Passkey{
		ID: ad.credID, PublicKey: ad.key, UserHandle: c.User, SignCount: ad.count, Transports: transports,
		BackupEligible: ad.flags&flagBE != 0, BackedUp: ad.flags&flagBS != 0,
	}, nil
}

// BeginLogin starts a login. With no passkeys given, the browser offers
// every passkey it holds for the site (a login without user name); give
// the user's passkeys when the user is already known.
func (p *Passkeys) BeginLogin(ctx context.Context, allow []Passkey) (RequestOptions, error) {
	c := ceremony{Kind: "get"}
	for _, k := range allow {
		c.Allow = append(c.Allow, k.ID)
	}
	ch, err := p.begin(ctx, c)
	if err != nil {
		return RequestOptions{}, err
	}
	return RequestOptions{
		Challenge: ch, RPID: p.rpID, Timeout: p.timeout.Milliseconds(),
		AllowCredentials: descriptors(allow), UserVerification: p.uvString(),
	}, nil
}

// FinishLogin checks an assertion. find returns the stored passkey with
// the given ID (ErrNoPasskey if none). It returns the passkey with its new
// counter, to store; its UserHandle names the user, to log in with
// [SetUser]. Errors are a 401 whose cause is logged.
func (p *Passkeys) FinishLogin(ctx context.Context, r LoginResponse, find func(ctx context.Context, id []byte) (Passkey, error)) (Passkey, error) {
	k, err := p.finishLogin(ctx, r, find)
	if err != nil {
		if errors.Is(err, errFind) { // the store failed, not the client: a 500
			return Passkey{}, err
		}
		return Passkey{}, errPasskeyLogin.WithCause(err)
	}
	return k, nil
}

// errFind marks an error of the find function that is not ErrNoPasskey:
// a failure of the store, not of the client.
var errFind = errors.New("find passkey")

func (p *Passkeys) finishLogin(ctx context.Context, r LoginResponse, find func(context.Context, []byte) (Passkey, error)) (Passkey, error) {
	c, err := p.take(ctx, "get")
	if err != nil {
		return Passkey{}, err
	}
	if err := checkID(r.Type, r.ID, r.RawID); err != nil {
		return Passkey{}, err
	}
	if len(c.Allow) > 0 && !slices.ContainsFunc(c.Allow, func(id []byte) bool { return bytes.Equal(id, r.RawID) }) {
		return Passkey{}, errors.New("credential not in the allowed list")
	}
	if len(c.Allow) == 0 && len(r.Response.UserHandle) == 0 {
		return Passkey{}, errors.New("no user handle in a login without user name")
	}
	k, err := find(ctx, r.RawID)
	if errors.Is(err, ErrNoPasskey) {
		return Passkey{}, err
	}
	if err != nil {
		return Passkey{}, fmt.Errorf("%w: %w", errFind, err)
	}
	if !bytes.Equal(k.ID, r.RawID) {
		return Passkey{}, errors.New("find returned another passkey")
	}
	if len(r.Response.UserHandle) > 0 && !bytes.Equal(r.Response.UserHandle, k.UserHandle) {
		return Passkey{}, errors.New("user handle does not match the passkey")
	}
	if err := p.checkClientData(r.Response.ClientDataJSON, "webauthn.get", c.Challenge); err != nil {
		return Passkey{}, err
	}
	ad, err := p.parseAuthData(r.Response.AuthenticatorData, false)
	if err != nil {
		return Passkey{}, err
	}
	verify, err := coseVerifier(k.PublicKey)
	if err != nil {
		return Passkey{}, fmt.Errorf("stored key: %w", err)
	}
	cd := sha256.Sum256(r.Response.ClientDataJSON)
	signed := append(slices.Clip(r.Response.AuthenticatorData), cd[:]...)
	if !verify(signed, r.Response.Signature) {
		return Passkey{}, errors.New("bad signature")
	}
	if (ad.count != 0 || k.SignCount != 0) && ad.count <= k.SignCount {
		return Passkey{}, fmt.Errorf("signature counter went from %d to %d: the authenticator may be cloned", k.SignCount, ad.count)
	}
	if (ad.flags&flagBE != 0) != k.BackupEligible {
		return Passkey{}, errors.New("backup eligibility changed")
	}
	k.SignCount = ad.count
	k.BackedUp = ad.flags&flagBS != 0
	return k, nil
}

func checkID(typ, id string, raw []byte) error {
	if typ != "public-key" {
		return fmt.Errorf("credential type %q", typ)
	}
	if len(raw) == 0 || len(raw) > 1023 || id != base64.RawURLEncoding.EncodeToString(raw) {
		return errors.New("credential id and rawId disagree")
	}
	return nil
}

func (p *Passkeys) checkClientData(raw []byte, typ string, challenge []byte) error {
	var cd struct {
		Type        string    `json:"type"`
		Challenge   Base64URL `json:"challenge"`
		Origin      string    `json:"origin"`
		CrossOrigin bool      `json:"crossOrigin"`
	}
	if err := json.Unmarshal(raw, &cd); err != nil {
		return fmt.Errorf("client data: %w", err)
	}
	switch {
	case cd.Type != typ:
		return fmt.Errorf("client data type %q, want %q", cd.Type, typ)
	case subtle.ConstantTimeCompare(cd.Challenge, challenge) != 1:
		return errors.New("challenge does not match")
	case !slices.Contains(p.origins, cd.Origin):
		return fmt.Errorf("origin %q is not allowed", cd.Origin)
	case cd.CrossOrigin:
		return errors.New("cross-origin ceremony")
	}
	return nil
}

// Authenticator data flags.
const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40
	flagED = 0x80
)

type authData struct {
	flags  byte
	count  uint32
	credID []byte
	key    []byte
}

func (p *Passkeys) parseAuthData(b []byte, create bool) (authData, error) {
	var ad authData
	if len(b) < 37 {
		return ad, errors.New("authenticator data too short")
	}
	if subtle.ConstantTimeCompare(b[:32], p.rpHash[:]) != 1 {
		return ad, errors.New("RP ID hash does not match")
	}
	ad.flags, ad.count = b[32], binary.BigEndian.Uint32(b[33:37])
	switch {
	case ad.flags&flagUP == 0:
		return ad, errors.New("user not present")
	case p.uv && ad.flags&flagUV == 0:
		return ad, errors.New("user not verified")
	case ad.flags&flagBS != 0 && ad.flags&flagBE == 0:
		return ad, errors.New("backed up but not backup eligible")
	case create != (ad.flags&flagAT != 0):
		return ad, errors.New("attested credential data flag is wrong for this ceremony")
	}
	rest := b[37:]
	if create {
		if len(rest) < 18 {
			return ad, errors.New("attested credential data too short")
		}
		n := int(binary.BigEndian.Uint16(rest[16:18]))
		rest = rest[18:]
		if n == 0 || n > 1023 || len(rest) < n {
			return ad, errors.New("bad credential ID length")
		}
		ad.credID, rest = rest[:n], rest[n:]
		_, after, err := cbor.Decode(rest)
		if err != nil {
			return ad, fmt.Errorf("credential public key: %w", err)
		}
		ad.key, rest = rest[:len(rest)-len(after)], after
		if _, err := coseVerifier(ad.key); err != nil {
			return ad, err
		}
	}
	if ad.flags&flagED != 0 {
		ext, after, err := cbor.Decode(rest)
		if err != nil || ext.Kind != cbor.Map {
			return ad, fmt.Errorf("extensions: %v", err)
		}
		rest = after
	}
	if len(rest) != 0 {
		return ad, errors.New("trailing bytes in authenticator data")
	}
	return ad, nil
}

// coseVerifier parses a COSE_Key (RFC 9053) of an accepted algorithm and
// returns a function that checks a signature of a message.
func coseVerifier(key []byte) (func(msg, sig []byte) bool, error) {
	k, err := cbor.DecodeAll(key)
	if err != nil || k.Kind != cbor.Map {
		return nil, fmt.Errorf("COSE key: %v", err)
	}
	get := func(label int64, kind cbor.Kind) (cbor.Value, bool) {
		v, ok := k.Get(label)
		return v, ok && v.Kind == kind
	}
	kty, ok1 := get(1, cbor.Int)
	alg, ok2 := get(3, cbor.Int)
	if !ok1 || !ok2 {
		return nil, errors.New("COSE key without kty or alg")
	}
	switch {
	case kty.Int == 2 && alg.Int == algES256:
		crv, ok := get(-1, cbor.Int)
		x, okx := get(-2, cbor.Bytes)
		y, oky := get(-3, cbor.Bytes)
		if !ok || crv.Int != 1 || !okx || !oky || len(x.Bytes) != 32 || len(y.Bytes) != 32 {
			return nil, errors.New("bad P-256 key")
		}
		pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), slices.Concat([]byte{4}, x.Bytes, y.Bytes))
		if err != nil {
			return nil, err
		}
		return func(msg, sig []byte) bool {
			h := sha256.Sum256(msg)
			return ecdsa.VerifyASN1(pub, h[:], sig)
		}, nil
	case kty.Int == 1 && alg.Int == algEdDSA:
		crv, ok := get(-1, cbor.Int)
		x, okx := get(-2, cbor.Bytes)
		if !ok || crv.Int != 6 || !okx || len(x.Bytes) != ed25519.PublicKeySize {
			return nil, errors.New("bad Ed25519 key")
		}
		pub := ed25519.PublicKey(x.Bytes)
		return func(msg, sig []byte) bool { return ed25519.Verify(pub, msg, sig) }, nil
	case kty.Int == 3 && alg.Int == algRS256:
		n, okn := get(-1, cbor.Bytes)
		e, oke := get(-2, cbor.Bytes)
		if !okn || !oke || len(e.Bytes) == 0 || len(e.Bytes) > 4 {
			return nil, errors.New("bad RSA key")
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n.Bytes)}
		for _, b := range e.Bytes {
			pub.E = pub.E<<8 | int(b)
		}
		if bits := pub.N.BitLen(); bits < 2048 || bits > 8192 || pub.E < 3 || pub.E%2 == 0 {
			return nil, errors.New("RSA key size or exponent not accepted")
		}
		return func(msg, sig []byte) bool {
			h := sha256.Sum256(msg)
			return rsa.VerifyPKCS1v15(pub, crypto.SHA256, h[:], sig) == nil
		}, nil
	}
	return nil, fmt.Errorf("COSE key type %d with algorithm %d is not accepted", kty.Int, alg.Int)
}
