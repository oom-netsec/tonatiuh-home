// Package pinned is the HTTP client of the read-only connectors of 0.4 (openwrt, mikrotik, unifi, omada, opnsense, tr064, netgear):
// over https it accepts only the certificate with the pinned SHA-256 fingerprint (these devices are self-signed); without one it
// reads nothing and its error says the fingerprint seen, for the wizard to propose it. Every request has a time and a size cap,
// and redirects are not followed.
package pinned

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// Client of one device.
type Client struct {
	base  string
	h     *http.Client
	limit int64
}

// Fingerprint as compared: hex, lower case; colons (as openssl prints it) and spaces dropped (audit 0.4, C13).
func Fingerprint(f string) string {
	return strings.ToLower(strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(f)))
}

// New: base is http(s)://host[:port]; fingerprint, the certificate's SHA-256 (hex, colons and case ignored), for https; wait, the cap
// per request; limit, the most bytes one response may have.
func New(base, fingerprint string, wait time.Duration, limit int64) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("the address must be http:// or https:// with a host")
	}
	if u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" { // every request would miss (audit 0.4, C14)
		return nil, errors.New("the address is the device's, without a path: http(s)://host[:port]")
	}
	fp := Fingerprint(fingerprint)
	if b, err := hex.DecodeString(fp); fp != "" && (err != nil || len(b) != sha256.Size) {
		return nil, errors.New("the fingerprint must be the certificate's SHA-256 (64 hex digits)")
	}
	if fp != "" && u.Scheme == "http" { // it would be ignored: the user thinks it is pinned (audit 0.4, C11)
		return nil, errors.New("a fingerprint goes only with https://; over http:// nothing is pinned and everything travels unencrypted")
	}
	t := &http.Transport{MaxConnsPerHost: 2, IdleConnTimeout: 2 * time.Minute, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: true, // self-signed: the chain says nothing, the fingerprint is compared
		VerifyPeerCertificate: func(c [][]byte, _ [][]*x509.Certificate) error {
			if len(c) == 0 {
				return errors.New("the device sent no certificate")
			}
			s := sha256.Sum256(c[0])
			seen := hex.EncodeToString(s[:])
			switch {
			case fp == "":
				return fmt.Errorf("https without a fingerprint: nothing is read; the device's certificate is %s", seen)
			case seen != fp:
				return fmt.Errorf("the device's certificate changed: it is %s, not the one pinned", seen)
			}
			return nil
		}}}
	jar, _ := cookiejar.New(nil) // a login's session cookie (unifi), only for this device
	return &Client{base: strings.TrimRight(base, "/"), limit: limit, h: &http.Client{Transport: t, Timeout: wait, Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Get a path.
func (c *Client) Get(ctx context.Context, rpath string, headers ...map[string]string) ([]byte, error) {
	var h map[string]string
	if len(headers) > 0 {
		h = headers[0]
	}
	return c.Do(ctx, http.MethodGet, rpath, "", nil, h)
}

// Post a body. Reading APIs ask with POST too (JSON-RPC, SOAP, logins): what is sent is each connector's closed list.
func (c *Client) Post(ctx context.Context, rpath, contentType string, body []byte, headers map[string]string) ([]byte, error) {
	return c.Do(ctx, http.MethodPost, rpath, contentType, body, headers)
}

// Do one request; anything but a 2xx is an error with its status.
func (c *Client) Do(ctx context.Context, method, rpath, contentType string, body []byte, headers map[string]string) ([]byte, error) {
	status, _, b, err := c.Exchange(ctx, method, rpath, contentType, body, headers)
	if err == nil && (status < 200 || status > 299) {
		err = fmt.Errorf("%s answered %d", rpath, status)
	}
	return b, err
}

// Exchange is Do that also gives the status and the headers, with no error for a status (a digest login reads its 401).
func (c *Client) Exchange(ctx context.Context, method, rpath, contentType string, body []byte, headers map[string]string) (int, http.Header, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, method, c.base+rpath, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w, err := c.h.Do(r)
	if err != nil {
		return 0, nil, nil, err
	}
	defer w.Body.Close()
	b, err := io.ReadAll(io.LimitReader(w.Body, c.limit+1))
	if err != nil {
		return 0, nil, nil, err
	}
	if int64(len(b)) > c.limit {
		return 0, nil, nil, fmt.Errorf("%s answered more than %d KB", rpath, c.limit/1024)
	}
	return w.StatusCode, w.Header, b, nil
}
