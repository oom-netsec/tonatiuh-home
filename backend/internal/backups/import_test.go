package backups

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestImportOfPreviousApp(t *testing.T) {
	x := newer(t)
	mx, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	set := func(rpath, d string) {
		t.Helper()
		p := filepath.Join(old, rpath)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "20260521-080000.cfg")
	os.WriteFile(outside, []byte(cfg), 0o600)
	set("switch/20260520-080000.cfg", cfg)
	set("switch/20260510-230000.cfg", strings.Replace(cfg, "Modem", "Otro", 1))
	set("switch/20260511-080000.cfg", "hostname Switch\n a medias")
	set("switch/20250101-080000.cfg", cfg) // older than 6 months: no longer kept
	set("switch/20260512-080000.json", jsonEWC)
	set("switch/20260513-080000.parcial", cfg)
	set("switch/20269999-080000.cfg", cfg)
	set("switch/20270101-080000.cfg", cfg) // from the future
	set("ewc/20260519-030000.json", jsonEWC)
	set("modem/20250101-120000.bin", "\x00binario") // what was uploaded by hand doesn't expire
	set("modem/20260101-120000.bin", strings.Repeat("x", maxPrevious+1))
	set("modem/20260102-120000.bin", "")
	set("desconocido/20260101-120000.bin", "x")
	os.Symlink(outside, filepath.Join(old, "switch/20260521-080000.cfg"))
	os.Symlink(filepath.Dir(outside), filepath.Join(old, "dvr"))
	before, err := x.r.Upload(ctx, "modem", []byte("new"), "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	list := func() (r []string) {
		l, err := x.r.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l {
			for _, y := range e.Backups {
				r = append(r, strings.Join([]string{e.ID, y.ID, y.Type, y.Origin}, " "))
			}
		}
		return r
	}
	want := []string{"switch 20260520-023000 text weekly", "switch 20260510-173000 text weekly", "ewc 20260518-213000 json weekly", "modem " + before.ID + " binary uploaded", "modem 20250101-063000 binary uploaded"} // +05:30: what 0.3 named in local time, in UTC
	n, skipped, err := x.r.Import(ctx, old, mx)
	if err != nil || n != 4 || !slices.Equal(list(), want) {
		t.Fatal(n, err, list())
	}
	for _, s := range []string{"20260511-080000.cfg", "20260521-080000.cfg", "20260512-080000.json", "20260101-120000.bin", "dvr", "20270101-080000.cfg"} {
		if !slices.ContainsFunc(skipped, func(y string) bool { return strings.Contains(y, s) }) {
			t.Error("it didn't say it skipped", s, skipped)
		}
	}
	if i, err := os.Stat(filepath.Join(x.dir, "switch", "20260520-023000.cfg")); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if t2, err := x.r.View(ctx, "switch", "20260520-023000"); err != nil || !strings.Contains(t2, "hostname Switch") || strings.Contains(t2, "$9$ABCDEF") {
		t.Error(t2, err)
	}
	// it repeats without duplicating, without more audit entries and without reviving what was deleted here
	if err := x.r.Delete(ctx, "switch", "20260510-173000", "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	b0, _ := x.bit.Page(ctx, 0, 100)
	want = slices.Delete(want, 1, 2)
	if n, _, err = x.r.Import(ctx, old, mx); err != nil || n != 0 || !slices.Equal(list(), want) {
		t.Fatal(n, err, list())
	}
	if b1, _ := x.bit.Page(ctx, 0, 100); len(b1) != len(b0) {
		t.Error("extra audit entries")
	}
	set("switch/20260522-080000.cfg", strings.Replace(cfg, "Modem", "Más", 1)) // what is new does go in
	if n, _, err = x.r.Import(ctx, old, mx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if d, err := os.ReadFile(filepath.Join(old, "switch/20260520-080000.cfg")); err != nil || string(d) != cfg {
		t.Error("the old ones are not touched")
	}
	if err := x.r.prune(ctx); err != nil || len(list()) != 5 {
		t.Error(list(), err)
	}
	link := filepath.Join(t.TempDir(), "link")
	os.Symlink(old, link)
	if _, _, err := x.r.Import(ctx, link, mx); err == nil {
		t.Error("the folder cannot be a link")
	}
	if _, _, err := x.r.Import(ctx, link+"/", mx); err == nil {
		t.Error("not even with a trailing slash")
	}
	if _, _, err := x.r.Import(ctx, old+"/no", mx); err == nil {
		t.Error("it doesn't exist and doesn't say so")
	}
}

// An expired backup goes in if there is nothing better for that device, and then only the newest.
func TestExpiredImportIfUniqueIs(t *testing.T) {
	x := newer(t)
	old := t.TempDir()
	if err := os.MkdirAll(filepath.Join(old, "switch"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"20240101-080000.cfg", "20240201-080000.cfg"} {
		os.WriteFile(filepath.Join(old, "switch", n), []byte(cfg), 0o600)
	}
	n, skipped, err := x.r.Import(ctx, old, time.UTC)
	if err != nil || n != 1 || len(skipped) != 1 || !strings.Contains(skipped[0], "20240101-080000.cfg: older than 6 months") {
		t.Fatal(n, skipped, err)
	}
	l, err := x.r.List(ctx)
	if err != nil || len(l[0].Backups) != 1 || l[0].Backups[0].ID != "20240201-080000" {
		t.Fatal(l, err)
	}
	if n, _, err = x.r.Import(ctx, old, time.UTC); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
