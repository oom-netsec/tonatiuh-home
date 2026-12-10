package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestNeverExitsASecret(t *testing.T) {
	var b bytes.Buffer
	r := New(&b, slog.LevelInfo, "test")
	s := Secret("muy-secreto-1")
	r.Info("enters", "password", "muy-secreto-2", "X-Pin", "muy-secreto-3", "pin", "muy-secreto-4", "value", s,
		slog.Group("g", "token", "muy-secreto-5", "ap", "Norte"))
	j, _ := json.Marshal(map[string]any{"s": s})
	all := b.String() + fmt.Sprint(s) + fmt.Sprintf("%v %+v %#v", s, s, s) + string(j)
	if strings.Contains(all, "muy-secreto") {
		t.Fatalf("a secret got out: %s", all)
	}
	if !strings.Contains(b.String(), "Norte") || s.Value() != "muy-secreto-1" {
		t.Fatal("hid too much")
	}
}

// Minor: the filter also looks at the value: a URL with user:password or a «password=…» inside an error or a text.
func TestNorInsideOfValue(t *testing.T) {
	var b bytes.Buffer
	r := New(&b, slog.LevelInfo, "test")
	r.Error("failed", "error", errors.New("dial rtsp://admin:muy-secreto-1@192.0.2.5/x"), "detail", "user=u password=muy-secreto-2", "sin", "token: muy-secreto-3")
	if strings.Contains(b.String(), "muy-secreto") {
		t.Fatalf("a secret got out: %s", b.String())
	}
	if !strings.Contains(b.String(), "192.0.2.5") || !strings.Contains(b.String(), "user=u") {
		t.Fatal("hid too much", b.String())
	}
	b.Reset()
	r.Info("network", "detail", "ping: 12 ms", "other", "pin=muy-secreto-4")
	if !strings.Contains(b.String(), "ping: 12 ms") || strings.Contains(b.String(), "muy-secreto") {
		t.Fatal("«pin» is matched on a word boundary:", b.String())
	}
}
