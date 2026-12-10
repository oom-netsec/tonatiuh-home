package sessions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id with the OWASP minimums: 19 MiB, 2 passes, 1 thread. One computation at a time (server memory).
const (
	bKiMemory = 19 * 1024
	past      = 2
	threads   = 1
	outLength = 16
	keyLength = 32
	minKey    = 12
	maxKey    = 200
)

var turn = make(chan struct{}, 1)

func compute(ctx context.Context, password string, out []byte, t, m uint32, p uint8) ([]byte, error) {
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
		return argon2.IDKey([]byte(password), out, t, m, p, keyLength), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func hash(ctx context.Context, password string) (string, error) {
	out := make([]byte, outLength)
	_, _ = rand.Read(out) // crypto/rand never fails: it aborts the program
	k, err := compute(ctx, password, out, past, bKiMemory, threads)
	if err != nil {
		return "", err
	}
	e := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, bKiMemory, past, threads, e(out), e(k)), nil
}

func matches(ctx context.Context, password, saved string) (bool, error) {
	parts := strings.Split(saved, "$")
	var v, m, t uint32
	var p uint8
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, fmt.Errorf("password hash with an unknown format")
	}
	if _, err := fmt.Sscanf(parts[2], "v=%d", &v); err != nil || v != argon2.Version {
		return false, fmt.Errorf("unknown argon2 version")
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m > 64*1024 || t > 10 || t == 0 || p == 0 {
		return false, fmt.Errorf("invalid argon2 parameters")
	}
	out, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	k, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(k) != keyLength {
		return false, fmt.Errorf("damaged password hash")
	}
	given, err := compute(ctx, password, out, t, m, p)
	return err == nil && subtle.ConstantTimeCompare(given, k) == 1, err
}

// newSecret returns a new secret (256 bits) and its fingerprint; only the fingerprint is stored.
func newSecret() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	s := base64.RawURLEncoding.EncodeToString(b)
	return s, fingerprint(s)
}

func fingerprint(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
