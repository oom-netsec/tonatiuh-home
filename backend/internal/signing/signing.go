// Package signing authenticates requests between services: an HMAC of method, path, time, nonce and body, over a Unix socket.
package signing

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
)

const (
	header    = "X-Tonatiuh-Signature"
	window    = 30 * time.Second
	maxBody   = 4 << 20
	minKey    = 32
	maxUnique = 10_000
)

// Key is the key shared between two services.
type Key []byte

// ReadKey reads it from a file only its owner can read.
func ReadKey(rpath string) (Key, error) {
	i, err := os.Stat(rpath)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: must have mode 600", rpath)
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	if d = bytes.TrimSpace(d); len(d) < minKey {
		return nil, fmt.Errorf("%s: the key must have %d characters or more", rpath, minKey)
	}
	return d, nil
}

func (l Key) sum(method, rpath, t, unique string, body []byte) string {
	h := sha256.Sum256(body)
	m := hmac.New(sha256.New, l)
	fmt.Fprintf(m, "%s\n%s\n%s\n%s\n%x", method, rpath, t, unique, h)
	return hex.EncodeToString(m.Sum(nil))
}

// Client talks to a service over its socket.
type Client struct {
	key Key
	h   *http.Client
}

// NewClient does not connect until the first request.
func NewClient(socket string, l Key) *Client {
	t := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}, MaxIdleConns: 4, IdleConnTimeout: time.Minute}
	return &Client{key: l, h: &http.Client{Transport: t}}
}

// ErrNoService: there was nobody to talk to, the request did not go out. ErrNoResponse: it went out and what happened is unknown.
var (
	ErrNoService  = errors.New("the service is not responding")
	ErrNoResponse = errors.New("the service did not finish responding")
)

// Request sends data (JSON, or nothing) and leaves the response in destination (JSON, *[]byte or nothing). An error from the other side arrives as *fault.Failed.
func (c *Client) Request(ctx context.Context, method, rpath string, data, destination any) error {
	var body []byte
	if data != nil {
		var err error
		if body, err = json.Marshal(data); err != nil {
			return err
		}
	}
	p, err := http.NewRequestWithContext(ctx, method, "http://internal"+rpath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	u := make([]byte, 16)
	_, _ = rand.Read(u)
	t, unique := strconv.FormatInt(time.Now().Unix(), 10), hex.EncodeToString(u)
	p.Header.Set(header, t+" "+unique+" "+c.key.sum(method, p.URL.RequestURI(), t, unique, body))
	r, err := c.h.Do(p)
	var network *net.OpError
	if errors.As(err, &network) && network.Op == "dial" {
		return fmt.Errorf("%w: %w", ErrNoService, err)
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoResponse, err)
	}
	defer r.Body.Close()
	d, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoResponse, err)
	}
	if len(d) > maxBody {
		return errors.New("response too large")
	}
	if r.StatusCode >= 400 {
		f := &fault.Failed{}
		if json.Unmarshal(d, f) != nil || f.Code == "" {
			return fmt.Errorf("response %d", r.StatusCode)
		}
		f.HTTP = r.StatusCode
		return f
	}
	switch x := destination.(type) {
	case nil:
		return nil
	case *[]byte:
		*x = d
		return nil
	}
	return json.Unmarshal(d, destination)
}

// Require lets through only signed, recent, non-repeated requests.
func Require(l Key, now func() time.Time, continues http.Handler) http.Handler {
	var mu sync.Mutex
	unique := map[string]time.Time{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		parts := strings.Fields(r.Header.Get(header))
		if err != nil || len(parts) != 3 || !hmac.Equal([]byte(parts[2]), []byte(l.sum(r.Method, r.URL.RequestURI(), parts[0], parts[1], body))) {
			Respond(w, fault.NoSession("signature", "Request without a valid signature"))
			return
		}
		t, err := strconv.ParseInt(parts[0], 10, 64)
		a := now()
		if d := a.Sub(time.Unix(t, 0)); err != nil || d > window || d < -window {
			Respond(w, fault.NoSession("signature_old", "Request out of time: check the clock"))
			return
		}
		mu.Lock()
		_, repeated := unique[parts[1]]
		full := false
		if !repeated {
			if len(unique) >= maxUnique {
				for k, v := range unique {
					if a.Sub(v) > 2*window {
						delete(unique, k)
					}
				}
				full = len(unique) >= maxUnique
			}
			if !full {
				unique[parts[1]] = a
			}
		}
		mu.Unlock()
		if repeated || full {
			Respond(w, fault.NoSession("signature_replayed", "Repeated request"))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		continues.ServeHTTP(w, r)
	})
}

// Respond sends data as JSON, or an error in its format.
func Respond(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err, es := data.(error); es {
		f := fault.From(err)
		if f == nil {
			f = (&fault.Failed{HTTP: 500, Code: "internal", Message: "Internal error"}).T("error.request.internal")
		}
		w.WriteHeader(f.HTTP)
		data = f
	}
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

// Read reads a request's JSON body, with no extra fields.
func Read(r *http.Request, destination any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(destination); err != nil {
		return fault.Invalid("json", "Invalid request")
	}
	return nil
}

// Listen opens the socket (0660), removing an old one nobody serves.
func Listen(rpath string) (net.Listener, error) {
	if c, err := net.Dial("unix", rpath); err == nil {
		_ = c.Close()
		return nil, fmt.Errorf("%s: a service is already listening", rpath)
	}
	if err := os.Remove(rpath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", rpath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(rpath, 0o660); err != nil {
		return nil, errors.Join(err, l.Close())
	}
	return l, nil
}
