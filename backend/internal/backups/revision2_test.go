package backups

import (
	"context"
	"testing"

	"tonatiuh/backend/internal/fault"
)

// In the middle of a plan, what is read is neither saved nor used, and what was forgotten doesn't come back through a read that was already on its way.
func TestNotReadsToAverages(t *testing.T) {
	r, busy := newer(t).r, false
	time := int64(0)
	r.Busy = func(string) (bool, int64) { return busy, time }
	good := r.sources["switch"]
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { busy = true; return good(ctx) } // it starts changing while it is read
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	if _, err := r.Config(ctx, "switch", true, "x"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	busy = false
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { time++; return good(ctx) } // it started and finished while it was read
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { r.Forget("switch"); return good(ctx) }
	if _, err := r.Config(ctx, "switch", true, "x"); err != nil {
		t.Error(err)
	}
	if _, there := r.readItems["switch/running"]; there {
		t.Error("what was forgotten came back")
	}
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); err != nil {
		t.Error(err)
	}
	if _, there := r.readItems["switch/running"]; there {
		t.Error("what was forgotten came back through a backup")
	}
}
