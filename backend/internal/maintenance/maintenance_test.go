package maintenance

import (
	"archive/tar"
	"compress/gzip"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
)

func certOf(t *testing.T, rpath string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(rpath)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := pem.Decode(b)
	c, err := x509.ParseCertificate(p.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCertMqtt(t *testing.T) {
	d := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := CertMQTT{Folder: d, Names: []string{"tonatiuh.local"}, IPs: []string{"192.0.2.61"}, Now: func() time.Time { return now }}
	did, err := m.Review()
	if err != nil || !did {
		t.Fatal(did, err)
	}
	ca, srv := certOf(t, filepath.Join(d, "ca.crt")), certOf(t, filepath.Join(d, "server.crt"))
	if !ca.IsCA || srv.IsCA || srv.CheckSignatureFrom(ca) != nil || !slices.Contains(srv.DNSNames, "tonatiuh.local") || len(srv.IPAddresses) != 1 || srv.IPAddresses[0].String() != "192.0.2.61" {
		t.Fatalf("%+v", srv)
	}
	for k, mode := range map[string]os.FileMode{"ca.key": 0o600, "server.key": 0o640} { // mosquitto reads the server's through its group
		if i, _ := os.Stat(filepath.Join(d, k)); i.Mode().Perm() != mode {
			t.Fatal(k, i.Mode())
		}
	}
	if did, _ := m.Review(); did {
		t.Fatal("still valid: not touched")
	}
	now = srv.NotAfter.Add(-31 * 24 * time.Hour)
	if did, _ := m.Review(); did {
		t.Fatal("31 days left: not yet")
	}
	now = srv.NotAfter.Add(-29 * 24 * time.Hour)
	if did, err := m.Review(); !did || err != nil {
		t.Fatal("30 days before, it is renewed", err)
	}
	if n := certOf(t, filepath.Join(d, "server.crt")); !n.NotAfter.After(srv.NotAfter) || n.CheckSignatureFrom(ca) != nil {
		t.Fatal("the new one, with the same CA (the agents change nothing)")
	}
}

func TestBackup(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	now := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	r := Backup{Destination: filepath.Join(d, "archives"), Recipients: []string{id.Recipient().String()}, Now: func() time.Time { return now },
		Prepare: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base de prueba"), 0o600)
		}}
	if did, err := r.Run(t.Context()); did || err != nil {
		t.Fatal("the 14th doesn't run", did, err)
	}
	now = now.Add(24 * time.Hour)
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal("the 15th does", err)
	}
	if did, _ := r.Run(t.Context()); did {
		t.Fatal("once a day")
	}
	f, err := os.Open(filepath.Join(d, "archives", "20261215.tar.gz.age"))
	if err != nil {
		t.Fatal(err)
	}
	if i, _ := f.Stat(); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	c, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal("encrypted for its recipient", err)
	}
	z, _ := gzip.NewReader(c)
	tr := tar.NewReader(z)
	h, err := tr.Next()
	if err != nil || h.Name != "o.db" {
		t.Fatal(h, err)
	}
	if b, _ := io.ReadAll(tr); string(b) != "base de prueba" {
		t.Fatal(string(b))
	}
	os.WriteFile(filepath.Join(d, "archives", "20260101.tar.gz.age"), nil, 0o600) // older than 6 months
	os.WriteFile(filepath.Join(d, "archives", "notes.txt"), nil, 0o600)           // not ours: not touched
	now = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal(err)
	}
	l, _ := filepath.Glob(filepath.Join(d, "archives", "*"))
	if len(l) != 3 || slices.Contains(l, filepath.Join(d, "archives", "20260101.tar.gz.age")) {
		t.Fatal("what is older than 183 days is pruned, and nothing that isn't ours", l)
	}
	sin := r
	sin.Recipients = nil
	now = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	if _, err := sin.Run(t.Context()); err == nil {
		t.Fatal("without recipients there is no plain-text backup")
	}
}

// #5: the copy doesn't use the process's /tmp (in the container it is a 64 MB tmpfs): with an unusable TMPDIR, it still works.
func TestBackupWithoutTmp(t *testing.T) {
	ro := t.TempDir()
	os.Chmod(ro, 0o500)
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	t.Setenv("TMPDIR", ro)
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	r := Backup{Destination: filepath.Join(d, "archives"), Recipients: []string{id.Recipient().String()}, Now: func() time.Time { return time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC) },
		Prepare: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal(did, err)
	}
	if l, _ := os.ReadDir(filepath.Join(d, "archives")); len(l) != 1 {
		t.Fatal("only the copy; the temporary files go away", l)
	}
}

// Mutant: if the CA changes, the server certificate is issued again with the new one.
func TestChangeOfCaReissues(t *testing.T) {
	d := t.TempDir()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := CertMQTT{Folder: d, Names: []string{"tonatiuh.local"}, Now: func() time.Time { return now }}
	if _, err := m.Review(); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(d, "ca.crt"))
	os.Remove(filepath.Join(d, "ca.key"))
	other := t.TempDir()
	if _, err := (CertMQTT{Folder: other, Now: m.Now}).Review(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ca.crt", "ca.key"} { // another CA, as if someone changed it by hand
		b, _ := os.ReadFile(filepath.Join(other, n))
		os.WriteFile(filepath.Join(d, n), b, 0o600)
	}
	if did, err := m.Review(); !did || err != nil {
		t.Fatal("with another CA, the server's no longer counts: it is issued again", did, err)
	}
	if certOf(t, filepath.Join(d, "server.crt")).CheckSignatureFrom(certOf(t, filepath.Join(d, "ca.crt"))) != nil {
		t.Fatal("signed by the current CA")
	}
}

// Audit 0.3 D2: if the process died halfway, the plain-text copies of the databases stayed next to the encrypted ones (a NAS, a USB).
// Now they are prepared in a private folder (Workshop), and any leftover, there or next to the copies, is removed on the next run.
func TestBackupNotLeavesNothingInClear(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	destination, workshop := filepath.Join(d, "archives"), filepath.Join(d, "data", "archive-staging")
	for _, r := range []string{filepath.Join(destination, ".preparando-123", "operations.db"), filepath.Join(workshop, ".preparando-456", "operations.db")} {
		os.MkdirAll(filepath.Dir(r), 0o700)
		os.WriteFile(r, []byte("base en claro"), 0o600)
	}
	os.WriteFile(filepath.Join(destination, ".nuevo-789"), []byte("a medias"), 0o600) // 0.3's names: a run that died before the upgrade
	os.WriteFile(filepath.Join(destination, ".new-790"), []byte("a medias"), 0o600)
	day := 3
	r := Backup{Destination: destination, Workshop: workshop, Recipients: []string{id.Recipient().String()}, Now: func() time.Time { return time.Date(2026, 12, day, 3, 0, 0, 0, time.UTC) },
		Prepare: func(dir string) error {
			if !strings.HasPrefix(dir, workshop+string(filepath.Separator)) {
				t.Errorf("prepared in %s, outside the private folder", dir)
			}
			return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600)
		}}
	if did, err := r.Run(t.Context()); did || err != nil {
		t.Fatal(did, err)
	}
	for _, c := range []string{destination, workshop} {
		if l, _ := os.ReadDir(c); len(l) != 0 {
			t.Fatal("leftovers stay even on a day without a copy:", c, l)
		}
	}
	day = 15
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal(did, err)
	}
	if l, _ := os.ReadDir(destination); len(l) != 1 {
		t.Fatal("only the encrypted copy:", l)
	}
}

// Audit 0.3 D5: the copy also carries the folders the databases point to (switch configuration backups, floor backgrounds); without
// them, a restored database names files that don't exist. They are read in place, not copied first.
func TestBackupCarriesFolders(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	resp, backgrounds := filepath.Join(d, "backups"), filepath.Join(d, "backgrounds")
	os.MkdirAll(filepath.Join(resp, "sw"), 0o700)
	os.MkdirAll(backgrounds, 0o700)
	os.WriteFile(filepath.Join(resp, "sw", "20261201.cfg"), []byte("hostname SW"), 0o600)
	os.WriteFile(filepath.Join(backgrounds, "pb"), []byte("<svg/>"), 0o600)
	r := Backup{Destination: filepath.Join(d, "archives"), Recipients: []string{id.Recipient().String()}, Now: func() time.Time { return time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC) },
		Folders: map[string]string{"backups": resp, "backgrounds": backgrounds, "nada": filepath.Join(d, "no-existe")},
		Prepare: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal(did, err)
	}
	f, _ := os.Open(filepath.Join(d, "archives", "20261215.tar.gz.age"))
	c, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal(err)
	}
	z, _ := gzip.NewReader(c)
	tr := tar.NewReader(z)
	there := map[string]string{}
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		b, _ := io.ReadAll(tr)
		there[h.Name] = string(b)
	}
	if there["o.db"] != "base" || there["backups/sw/20261201.cfg"] != "hostname SW" || there["backgrounds/pb"] != "<svg/>" || len(there) != 3 {
		t.Fatal(there)
	}
}

// Audit 0.3: the encrypted copy only ran on days 1 and 15. The days can be configured, and a copy can be asked for at any time by
// leaving a file named «request» next to the copies (the host's CLI does it); it is removed when the copy is done.
func TestBackupDaysAlreadyRequest(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	day := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	destination := filepath.Join(d, "archives")
	r := Backup{Destination: destination, Recipients: []string{id.Recipient().String()}, Days: []int{7, 21}, Now: func() time.Time { return day },
		Prepare: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if did, err := r.Run(t.Context()); did || err != nil {
		t.Fatal("day 1 isn't one of its days:", did, err)
	}
	day = time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal("day 7 is:", did, err)
	}
	day = time.Date(2026, 12, 9, 14, 30, 5, 0, time.UTC)
	os.WriteFile(filepath.Join(destination, Request), nil, 0o600)
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal("asked for:", did, err)
	}
	if _, err := os.Stat(filepath.Join(destination, Request)); err == nil {
		t.Fatal("the request stays")
	}
	if _, err := os.Stat(filepath.Join(destination, "20261209-143005.tar.gz.age")); err != nil {
		t.Fatal("named with its time:", err)
	}
	day = day.AddDate(1, 0, 0) // a year later both are older than 6 months
	os.WriteFile(filepath.Join(destination, Request), nil, 0o600)
	r.Run(t.Context())
	if l, _ := os.ReadDir(destination); len(l) != 1 {
		t.Fatal("copies asked for are pruned like the others:", l)
	}
}

// Audit 0.3: pruning the copies didn't pass the clock guard: a clock a year ahead would delete every copy. Without a trusted
// clock, nothing is pruned.
func TestPruneArchivesWithGuardOfClock(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	destination := filepath.Join(d, "archives")
	os.MkdirAll(destination, 0o700)
	os.WriteFile(filepath.Join(destination, "20261201.tar.gz.age"), nil, 0o600)
	trusted := false
	r := Backup{Destination: destination, Recipients: []string{id.Recipient().String()}, Now: func() time.Time { return time.Date(2028, 1, 1, 3, 0, 0, 0, time.UTC) },
		GoodHour: func() (bool, error) { return trusted, nil },
		Prepare:  func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if did, err := r.Run(t.Context()); !did || err != nil {
		t.Fatal(did, err)
	}
	if _, err := os.Stat(filepath.Join(destination, "20261201.tar.gz.age")); err != nil {
		t.Fatal("pruned with a clock that isn't trusted")
	}
	trusted = true
	os.WriteFile(filepath.Join(destination, Request), nil, 0o600)
	r.Run(t.Context())
	if _, err := os.Stat(filepath.Join(destination, "20261201.tar.gz.age")); err == nil {
		t.Fatal("with a trusted clock, it is pruned")
	}
}
