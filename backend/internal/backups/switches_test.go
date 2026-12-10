package backups

import (
	"context"
	"slices"
	"testing"

	"tonatiuh/backend/internal/reading"
)

// The other switches with write access are backed up like the main one: with their key, through the executor, and their configuration is read the same way.
func TestOtherSwitchBacks_up(t *testing.T) {
	x := newer(t)
	var requests []string
	x.r.Others = func() []string { return []string{"sotano"} }
	x.r.FromOther = func(keyName, which string) Source {
		return func(context.Context) ([]byte, error) {
			requests = append(requests, keyName+" "+which)
			return []byte(cfg), nil
		}
	}
	x.r.OtherName = func(c string) string { return "Sótano" }
	l, err := x.r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l, func(e FromDevice) bool { return e.ID == "sotano" })
	if i < 0 || l[i].Name != "Sótano" || !l[i].Automatic || !l[i].Start || l[i].Texts["name"].Key != "backup.device.other_switch" {
		t.Fatalf("%+v", l)
	}
	r, _, err := x.r.Take(ctx, "sotano", "button", "jefe", "192.0.2.9")
	if err != nil || r.Type != "text" || !slices.Contains(requests, "sotano running") {
		t.Fatal(r, err, requests)
	}
	c, err := x.r.Config(ctx, "sotano", false, "")
	if err != nil || len(c.Lines) == 0 {
		t.Fatal(err)
	}
	if _, _, err := x.r.Take(ctx, "bodega", "button", "jefe", "192.0.2.9"); code(err) != 404 {
		t.Error("one that isn't there is not backed up:", err)
	}
}

// A switch key cannot collide with a backup device.
func TestReservedKeys(t *testing.T) {
	for _, e := range Devices {
		if reading.OtherSwitchKey(e.ID) {
			t.Error(e.ID)
		}
	}
}
