// Package acme obtains and renews TLS certificates from an ACME
// certificate authority (RFC 8555) such as Let's Encrypt, with the
// standard library only.
//
// [Manager] does everything for a server: it answers TLS-ALPN-01 and
// HTTP-01 challenges, keeps the certificate in a [Store], and renews it
// when the CA says to (ACME Renewal Information, RFC 9773) or when a third
// of its lifetime is left. [Client] is the protocol itself.
package acme

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Let's Encrypt directories.
const (
	LetsEncrypt        = "https://acme-v02.api.letsencrypt.org/directory"
	LetsEncryptStaging = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

// maxResponse bounds what is read from the CA.
const maxResponse = 1 << 20

// Client speaks ACME with one CA for one account.
type Client struct {
	// DirectoryURL is the CA's directory.
	DirectoryURL string
	// Key is the account key, ECDSA P-256.
	Key *ecdsa.PrivateKey
	// HTTPClient makes the requests; nil means a client with a 30s timeout.
	HTTPClient *http.Client
	// UserAgent identifies the software to the CA.
	UserAgent string

	mu     sync.Mutex
	dir    *Directory
	kid    string
	nonces []string
}

// Directory lists the CA's endpoints.
type Directory struct {
	NewNonce    string `json:"newNonce"`
	NewAccount  string `json:"newAccount"`
	NewOrder    string `json:"newOrder"`
	RevokeCert  string `json:"revokeCert"`
	KeyChange   string `json:"keyChange"`
	RenewalInfo string `json:"renewalInfo"`
	Meta        struct {
		TermsOfService          string            `json:"termsOfService"`
		ExternalAccountRequired bool              `json:"externalAccountRequired"`
		Profiles                map[string]string `json:"profiles"`
	} `json:"meta"`
}

// Error is a problem document returned by the CA.
type Error struct {
	Status      int     `json:"status"`
	Type        string  `json:"type"`
	Detail      string  `json:"detail"`
	Subproblems []Error `json:"subproblems"`
	// RetryAfter is the CA's Retry-After, for rate limits.
	RetryAfter time.Duration `json:"-"`
}

func (e *Error) Error() string {
	s := fmt.Sprintf("acme: %s: %s", strings.TrimPrefix(e.Type, "urn:ietf:params:acme:error:"), e.Detail)
	for _, p := range e.Subproblems {
		s += "; " + p.Detail
	}
	return s
}

// Identifier names what a certificate is for.
type Identifier struct {
	Type  string `json:"type"` // "dns"
	Value string `json:"value"`
}

// Order is a request for a certificate.
type Order struct {
	URL            string       `json:"-"`
	Status         string       `json:"status"`
	Expires        time.Time    `json:"expires"`
	Identifiers    []Identifier `json:"identifiers"`
	Authorizations []string     `json:"authorizations"`
	Finalize       string       `json:"finalize"`
	Certificate    string       `json:"certificate"`
	Error          *Error       `json:"error"`
}

// Authorization is the proof of control asked for one identifier.
type Authorization struct {
	Status     string      `json:"status"`
	Identifier Identifier  `json:"identifier"`
	Challenges []Challenge `json:"challenges"`
	Wildcard   bool        `json:"wildcard"`
}

// Challenge is one way to prove control.
type Challenge struct {
	Type   string `json:"type"`
	URL    string `json:"url"`
	Status string `json:"status"`
	Token  string `json:"token"`
	Error  *Error `json:"error"`
}

// RenewalInfo is the CA's advice on when to renew (RFC 9773).
type RenewalInfo struct {
	SuggestedWindow struct {
		Start time.Time `json:"start"`
		End   time.Time `json:"end"`
	} `json:"suggestedWindow"`
	ExplanationURL string `json:"explanationURL"`
	// RetryAfter is when to ask again.
	RetryAfter time.Duration `json:"-"`
}

func (c *Client) http() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// Discover fetches the directory, once.
func (c *Client) Discover(ctx context.Context) (*Directory, error) {
	c.mu.Lock()
	d := c.dir
	c.mu.Unlock()
	if d != nil {
		return d, nil
	}
	resp, err := c.get(ctx, c.DirectoryURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	d = new(Directory)
	if err := decode(resp, d); err != nil {
		return nil, fmt.Errorf("acme: directory: %w", err)
	}
	if d.NewNonce == "" || d.NewAccount == "" || d.NewOrder == "" {
		return nil, errors.New("acme: directory lacks newNonce, newAccount or newOrder")
	}
	c.mu.Lock()
	c.dir = d
	c.mu.Unlock()
	return d, nil
}

func (c *Client) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return c.do(req)
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	} else {
		req.Header.Set("User-Agent", "tenon-acme")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, fmt.Errorf("acme: %s %s: %w", req.Method, req.URL, err)
	}
	if n := resp.Header.Get("Replay-Nonce"); n != "" {
		c.mu.Lock()
		if len(c.nonces) < 16 {
			c.nonces = append(c.nonces, n)
		}
		c.mu.Unlock()
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		e := &Error{Status: resp.StatusCode, RetryAfter: retryAfter(resp, 0)}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
		if json.Unmarshal(body, e) != nil || e.Type == "" {
			e.Type, e.Detail = "http", fmt.Sprintf("%s %s: %s", req.Method, req.URL, resp.Status)
		}
		return nil, e
	}
	return resp, nil
}

func decode(resp *http.Response, v any) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

// retryAfter reads Retry-After (seconds or a date), or returns def.
func retryAfter(resp *http.Response, def time.Duration) time.Duration {
	v := resp.Header.Get("Retry-After")
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return def
}

func (c *Client) nonce(ctx context.Context) (string, error) {
	c.mu.Lock()
	if n := len(c.nonces); n > 0 {
		v := c.nonces[n-1]
		c.nonces = c.nonces[:n-1]
		c.mu.Unlock()
		return v, nil
	}
	c.mu.Unlock()
	d, err := c.Discover(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, d.NewNonce, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	return c.nonce(ctx)
}

// post sends a signed request; payload nil is a POST-as-GET. A badNonce
// error is retried with a fresh nonce, as RFC 8555 6.5 says.
func (c *Client) post(ctx context.Context, url string, payload any, useJWK bool) (*http.Response, error) {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		n, err := c.nonce(ctx)
		if err != nil {
			return nil, err
		}
		kid := ""
		if !useJWK {
			c.mu.Lock()
			kid = c.kid
			c.mu.Unlock()
			if kid == "" {
				return nil, errors.New("acme: no account: call Register first")
			}
		}
		jws, err := signJWS(c.Key, kid, n, url, body)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(jws))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/jose+json")
		resp, err := c.do(req)
		if e, ok := errors.AsType[*Error](err); ok && e.Type == "urn:ietf:params:acme:error:badNonce" && attempt < 3 {
			continue
		}
		return resp, err
	}
}

// Register creates the account, or finds the existing one for the key.
// agreeTOS must be true: it states acceptance of the CA's terms.
func (c *Client) Register(ctx context.Context, contact []string, agreeTOS bool) error {
	d, err := c.Discover(ctx)
	if err != nil {
		return err
	}
	if d.Meta.ExternalAccountRequired {
		return errors.New("acme: this CA requires external account binding, which is not supported yet")
	}
	payload := map[string]any{"termsOfServiceAgreed": agreeTOS}
	if len(contact) > 0 {
		payload["contact"] = contact
	}
	resp, err := c.post(ctx, d.NewAccount, payload, true)
	if err != nil {
		return err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	if loc == "" {
		return errors.New("acme: newAccount answered without Location")
	}
	c.mu.Lock()
	c.kid = loc
	c.mu.Unlock()
	return nil
}

// NewOrder asks for a certificate for the DNS names. profile (empty for
// the CA's default) and replaces (the ARI ID of the certificate being
// renewed, or empty) are optional.
func (c *Client) NewOrder(ctx context.Context, names []string, profile, replaces string) (*Order, error) {
	d, err := c.Discover(ctx)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{}
	var ids []Identifier
	for _, n := range names {
		ids = append(ids, Identifier{Type: "dns", Value: n})
	}
	payload["identifiers"] = ids
	if profile != "" {
		payload["profile"] = profile
	}
	if replaces != "" && d.RenewalInfo != "" {
		payload["replaces"] = replaces
	}
	resp, err := c.post(ctx, d.NewOrder, payload, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	o := &Order{URL: resp.Header.Get("Location")}
	if err := decode(resp, o); err != nil {
		return nil, fmt.Errorf("acme: order: %w", err)
	}
	return o, nil
}

// Authorization fetches an authorization.
func (c *Client) Authorization(ctx context.Context, url string) (*Authorization, error) {
	resp, err := c.post(ctx, url, nil, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	a := new(Authorization)
	return a, decode(resp, a)
}

// Accept tells the CA that a challenge is ready to be checked.
func (c *Client) Accept(ctx context.Context, ch Challenge) error {
	resp, err := c.post(ctx, ch.URL, struct{}{}, false)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// poll repeats f until it reports done, honouring Retry-After.
func poll(ctx context.Context, f func() (done bool, wait time.Duration, err error)) error {
	delay := time.Second
	for {
		done, wait, err := f()
		if err != nil || done {
			return err
		}
		if wait <= 0 {
			wait = delay
			delay = min(delay*2, 10*time.Second)
		}
		t := time.NewTimer(min(wait, time.Minute))
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// WaitAuthorization polls until the authorization is valid or failed.
func (c *Client) WaitAuthorization(ctx context.Context, url string) error {
	return poll(ctx, func() (bool, time.Duration, error) {
		resp, err := c.post(ctx, url, nil, false)
		if err != nil {
			return false, 0, err
		}
		defer resp.Body.Close()
		var a Authorization
		if err := decode(resp, &a); err != nil {
			return false, 0, err
		}
		switch a.Status {
		case "valid":
			return true, 0, nil
		case "pending", "processing":
			return false, retryAfter(resp, 0), nil
		}
		for _, ch := range a.Challenges {
			if ch.Error != nil {
				return false, 0, fmt.Errorf("acme: %s for %s: %w", ch.Type, a.Identifier.Value, ch.Error)
			}
		}
		return false, 0, fmt.Errorf("acme: authorization for %s is %s", a.Identifier.Value, a.Status)
	})
}

// Finalize sends the CSR and waits for the certificate; it returns the
// chain, leaf first, in DER.
func (c *Client) Finalize(ctx context.Context, o *Order, csr []byte) ([][]byte, error) {
	// The order turns ready once every authorization is valid.
	var done Order
	err := poll(ctx, func() (bool, time.Duration, error) {
		resp, err := c.post(ctx, o.URL, nil, false)
		if err != nil {
			return false, 0, err
		}
		defer resp.Body.Close()
		if err := decode(resp, &done); err != nil {
			return false, 0, err
		}
		switch done.Status {
		case "ready", "valid", "processing":
			return true, 0, nil
		case "pending":
			return false, retryAfter(resp, 0), nil
		}
		if done.Error != nil {
			return false, 0, done.Error
		}
		return false, 0, fmt.Errorf("acme: order is %s", done.Status)
	})
	if err != nil {
		return nil, err
	}
	if done.Status == "ready" {
		resp, err := c.post(ctx, o.Finalize, map[string]string{"csr": b64.EncodeToString(csr)}, false)
		if err != nil {
			return nil, err
		}
		resp.Body.Close()
	}
	err = poll(ctx, func() (bool, time.Duration, error) {
		resp, err := c.post(ctx, o.URL, nil, false)
		if err != nil {
			return false, 0, err
		}
		defer resp.Body.Close()
		if err := decode(resp, &done); err != nil {
			return false, 0, err
		}
		switch done.Status {
		case "valid":
			return true, 0, nil
		case "processing", "ready", "pending":
			return false, retryAfter(resp, 0), nil
		}
		if done.Error != nil {
			return false, 0, done.Error
		}
		return false, 0, fmt.Errorf("acme: order is %s", done.Status)
	})
	if err != nil {
		return nil, err
	}
	resp, err := c.post(ctx, done.Certificate, nil, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, err
	}
	var chain [][]byte
	for {
		var b *pem.Block
		b, data = pem.Decode(data)
		if b == nil {
			break
		}
		if b.Type == "CERTIFICATE" {
			chain = append(chain, b.Bytes)
		}
	}
	if len(chain) == 0 {
		return nil, errors.New("acme: the CA sent no certificate")
	}
	return chain, nil
}

// CertID is the ARI identifier of a certificate (RFC 9773 4.1).
func CertID(cert *x509.Certificate) (string, error) {
	if len(cert.AuthorityKeyId) == 0 {
		return "", errors.New("acme: certificate has no authority key identifier")
	}
	serial := cert.SerialNumber.Bytes()
	if len(serial) == 0 || serial[0]&0x80 != 0 {
		serial = append([]byte{0}, serial...) // DER INTEGER, positive
	}
	return b64.EncodeToString(cert.AuthorityKeyId) + "." + b64.EncodeToString(serial), nil
}

// RenewalInfo asks the CA when to renew cert. It returns nil without error
// when the CA does not offer ARI.
func (c *Client) RenewalInfo(ctx context.Context, cert *x509.Certificate) (*RenewalInfo, error) {
	d, err := c.Discover(ctx)
	if err != nil || d.RenewalInfo == "" {
		return nil, err
	}
	id, err := CertID(cert)
	if err != nil {
		return nil, err
	}
	resp, err := c.get(ctx, strings.TrimSuffix(d.RenewalInfo, "/")+"/"+id)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	ri := &RenewalInfo{RetryAfter: retryAfter(resp, 6*time.Hour)}
	if err := decode(resp, ri); err != nil {
		return nil, fmt.Errorf("acme: renewal info: %w", err)
	}
	if !ri.SuggestedWindow.End.After(ri.SuggestedWindow.Start) {
		return nil, errors.New("acme: renewal info window is empty")
	}
	return ri, nil
}
