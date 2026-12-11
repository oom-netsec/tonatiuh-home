package tr064

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

var _ = time.Now

// Audit 0.4 (C23): the allowlist is enforced where requests leave: an operation not in it panics and nothing reaches the device.
func TestUnlistedOperationNeverLeaves(t *testing.T) {
	var asked atomic.Int32
	h := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer h.Close()
	r, err := New(h.URL, "", "u", "p", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("an unlisted operation did not panic")
			}
		}()
		r.call(t.Context(), "urn:dslforum-org:service:DeviceConfig:1", "Reboot", nil)
	}()
	if asked.Load() != 0 {
		t.Fatal("an unlisted operation reached the device")
	}
}
