package integracion

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func hashDe(t *testing.T) string {
	t.Helper()
	k, err := pbkdf2.Key(sha256.New, pin, []byte("0123456789abcdef"), 1000, 32)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(k)
}
