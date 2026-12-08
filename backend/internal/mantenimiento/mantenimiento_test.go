package mantenimiento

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

func certDe(t *testing.T, ruta string) *x509.Certificate {
	t.Helper()
	b, err := os.ReadFile(ruta)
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

func TestCertMQTT(t *testing.T) {
	d := t.TempDir()
	ahora := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := CertMQTT{Carpeta: d, Nombres: []string{"tonatiuh.local"}, IPs: []string{"192.0.2.61"}, Ahora: func() time.Time { return ahora }}
	hizo, err := m.Revisar()
	if err != nil || !hizo {
		t.Fatal(hizo, err)
	}
	ca, srv := certDe(t, filepath.Join(d, "ca.crt")), certDe(t, filepath.Join(d, "servidor.crt"))
	if !ca.IsCA || srv.IsCA || srv.CheckSignatureFrom(ca) != nil || !slices.Contains(srv.DNSNames, "tonatiuh.local") || len(srv.IPAddresses) != 1 || srv.IPAddresses[0].String() != "192.0.2.61" {
		t.Fatalf("%+v", srv)
	}
	for k, modo := range map[string]os.FileMode{"ca.key": 0o600, "servidor.key": 0o640} { // la del servidor la lee mosquitto por grupo
		if i, _ := os.Stat(filepath.Join(d, k)); i.Mode().Perm() != modo {
			t.Fatal(k, i.Mode())
		}
	}
	if hizo, _ := m.Revisar(); hizo {
		t.Fatal("vigente: no se toca")
	}
	ahora = srv.NotAfter.Add(-31 * 24 * time.Hour)
	if hizo, _ := m.Revisar(); hizo {
		t.Fatal("faltan 31 días: todavía no")
	}
	ahora = srv.NotAfter.Add(-29 * 24 * time.Hour)
	if hizo, err := m.Revisar(); !hizo || err != nil {
		t.Fatal("30 días antes se renueva", err)
	}
	if n := certDe(t, filepath.Join(d, "servidor.crt")); !n.NotAfter.After(srv.NotAfter) || n.CheckSignatureFrom(ca) != nil {
		t.Fatal("el nuevo, con la misma CA (los agentes no cambian nada)")
	}
}

func TestRespaldo(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	ahora := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	r := Respaldo{Destino: filepath.Join(d, "copias"), Destinatarios: []string{id.Recipient().String()}, Ahora: func() time.Time { return ahora },
		Preparar: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base de prueba"), 0o600)
		}}
	if hizo, err := r.Correr(t.Context()); hizo || err != nil {
		t.Fatal("el 14 no toca", hizo, err)
	}
	ahora = ahora.Add(24 * time.Hour)
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal("el 15 sí", err)
	}
	if hizo, _ := r.Correr(t.Context()); hizo {
		t.Fatal("una vez por día")
	}
	f, err := os.Open(filepath.Join(d, "copias", "20261215.tar.gz.age"))
	if err != nil {
		t.Fatal(err)
	}
	if i, _ := f.Stat(); i.Mode().Perm() != 0o600 {
		t.Fatal(i.Mode())
	}
	c, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal("cifrado para su destinatario", err)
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
	os.WriteFile(filepath.Join(d, "copias", "20260101.tar.gz.age"), nil, 0o600) // de hace más de 6 meses
	os.WriteFile(filepath.Join(d, "copias", "notas.txt"), nil, 0o600)           // ajeno: no se toca
	ahora = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal(err)
	}
	l, _ := filepath.Glob(filepath.Join(d, "copias", "*"))
	if len(l) != 3 || slices.Contains(l, filepath.Join(d, "copias", "20260101.tar.gz.age")) {
		t.Fatal("se poda lo de más de 183 días, y nada ajeno", l)
	}
	sin := r
	sin.Destinatarios = nil
	ahora = time.Date(2027, 1, 15, 3, 0, 0, 0, time.UTC)
	if _, err := sin.Correr(t.Context()); err == nil {
		t.Fatal("sin destinatarios no se respalda en claro")
	}
}

// #5: la copia no usa el /tmp del proceso (en el contenedor es un tmpfs de 64 MB): con TMPDIR inservible, igual sale.
func TestRespaldoSinTmp(t *testing.T) {
	ro := t.TempDir()
	os.Chmod(ro, 0o500)
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	t.Setenv("TMPDIR", ro)
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	r := Respaldo{Destino: filepath.Join(d, "copias"), Destinatarios: []string{id.Recipient().String()}, Ahora: func() time.Time { return time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC) },
		Preparar: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal(hizo, err)
	}
	if l, _ := os.ReadDir(filepath.Join(d, "copias")); len(l) != 1 {
		t.Fatal("solo la copia; lo temporal se va", l)
	}
}

// Mutante: si cambia la CA, el certificado del servidor se vuelve a emitir con la nueva.
func TestCambioDeCAReemite(t *testing.T) {
	d := t.TempDir()
	ahora := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := CertMQTT{Carpeta: d, Nombres: []string{"tonatiuh.local"}, Ahora: func() time.Time { return ahora }}
	if _, err := m.Revisar(); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(d, "ca.crt"))
	os.Remove(filepath.Join(d, "ca.key"))
	otra := t.TempDir()
	if _, err := (CertMQTT{Carpeta: otra, Ahora: m.Ahora}).Revisar(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ca.crt", "ca.key"} { // otra CA, como si alguien la cambiara a mano
		b, _ := os.ReadFile(filepath.Join(otra, n))
		os.WriteFile(filepath.Join(d, n), b, 0o600)
	}
	if hizo, err := m.Revisar(); !hizo || err != nil {
		t.Fatal("con otra CA, el del servidor ya no vale: se reemite", hizo, err)
	}
	if certDe(t, filepath.Join(d, "servidor.crt")).CheckSignatureFrom(certDe(t, filepath.Join(d, "ca.crt"))) != nil {
		t.Fatal("firmado por la CA de ahora")
	}
}

// Audit 0.3 D2: if the process died halfway, the plain-text copies of the databases stayed next to the encrypted ones (a NAS, a USB).
// Now they are prepared in a private folder (Taller), and any leftover, there or next to the copies, is removed on the next run.
func TestRespaldoNoDejaNadaEnClaro(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	destino, taller := filepath.Join(d, "copias"), filepath.Join(d, "datos", "copia-en-preparacion")
	for _, r := range []string{filepath.Join(destino, ".preparando-123", "operacion.db"), filepath.Join(taller, ".preparando-456", "operacion.db")} {
		os.MkdirAll(filepath.Dir(r), 0o700)
		os.WriteFile(r, []byte("base en claro"), 0o600)
	}
	os.WriteFile(filepath.Join(destino, ".nuevo-789"), []byte("a medias"), 0o600)
	dia := 3
	r := Respaldo{Destino: destino, Taller: taller, Destinatarios: []string{id.Recipient().String()}, Ahora: func() time.Time { return time.Date(2026, 12, dia, 3, 0, 0, 0, time.UTC) },
		Preparar: func(dir string) error {
			if !strings.HasPrefix(dir, taller+string(filepath.Separator)) {
				t.Errorf("prepared in %s, outside the private folder", dir)
			}
			return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600)
		}}
	if hizo, err := r.Correr(t.Context()); hizo || err != nil {
		t.Fatal(hizo, err)
	}
	for _, c := range []string{destino, taller} {
		if l, _ := os.ReadDir(c); len(l) != 0 {
			t.Fatal("leftovers stay even on a day without a copy:", c, l)
		}
	}
	dia = 15
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal(hizo, err)
	}
	if l, _ := os.ReadDir(destino); len(l) != 1 {
		t.Fatal("only the encrypted copy:", l)
	}
}

// Audit 0.3 D5: the copy also carries the folders the databases point to (switch configuration backups, floor backgrounds); without
// them, a restored database names files that don't exist. They are read in place, not copied first.
func TestRespaldoLlevaLasCarpetas(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	resp, fondos := filepath.Join(d, "respaldos"), filepath.Join(d, "fondos")
	os.MkdirAll(filepath.Join(resp, "sw"), 0o700)
	os.MkdirAll(fondos, 0o700)
	os.WriteFile(filepath.Join(resp, "sw", "20261201.cfg"), []byte("hostname SW"), 0o600)
	os.WriteFile(filepath.Join(fondos, "pb"), []byte("<svg/>"), 0o600)
	r := Respaldo{Destino: filepath.Join(d, "copias"), Destinatarios: []string{id.Recipient().String()}, Ahora: func() time.Time { return time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC) },
		Carpetas: map[string]string{"respaldos": resp, "fondos": fondos, "nada": filepath.Join(d, "no-existe")},
		Preparar: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal(hizo, err)
	}
	f, _ := os.Open(filepath.Join(d, "copias", "20261215.tar.gz.age"))
	c, err := age.Decrypt(f, id)
	if err != nil {
		t.Fatal(err)
	}
	z, _ := gzip.NewReader(c)
	tr := tar.NewReader(z)
	hay := map[string]string{}
	for h, err := tr.Next(); err == nil; h, err = tr.Next() {
		b, _ := io.ReadAll(tr)
		hay[h.Name] = string(b)
	}
	if hay["o.db"] != "base" || hay["respaldos/sw/20261201.cfg"] != "hostname SW" || hay["fondos/pb"] != "<svg/>" || len(hay) != 3 {
		t.Fatal(hay)
	}
}

// Audit 0.3: the encrypted copy only ran on days 1 and 15. The days can be configured, and a copy can be asked for at any time by
// leaving a file named «pedir» next to the copies (the host's CLI does it); it is removed when the copy is done.
func TestRespaldoDiasYAPedido(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	dia := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	destino := filepath.Join(d, "copias")
	r := Respaldo{Destino: destino, Destinatarios: []string{id.Recipient().String()}, Dias: []int{7, 21}, Ahora: func() time.Time { return dia },
		Preparar: func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if hizo, err := r.Correr(t.Context()); hizo || err != nil {
		t.Fatal("day 1 isn't one of its days:", hizo, err)
	}
	dia = time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal("day 7 is:", hizo, err)
	}
	dia = time.Date(2026, 12, 9, 14, 30, 5, 0, time.UTC)
	os.WriteFile(filepath.Join(destino, Pedir), nil, 0o600)
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal("asked for:", hizo, err)
	}
	if _, err := os.Stat(filepath.Join(destino, Pedir)); err == nil {
		t.Fatal("the request stays")
	}
	if _, err := os.Stat(filepath.Join(destino, "20261209-143005.tar.gz.age")); err != nil {
		t.Fatal("named with its time:", err)
	}
	dia = dia.AddDate(1, 0, 0) // a year later both are older than 6 months
	os.WriteFile(filepath.Join(destino, Pedir), nil, 0o600)
	r.Correr(t.Context())
	if l, _ := os.ReadDir(destino); len(l) != 1 {
		t.Fatal("copies asked for are pruned like the others:", l)
	}
}

// Audit 0.3: pruning the copies didn't pass the clock guard: a clock a year ahead would delete every copy. Without a trusted
// clock, nothing is pruned.
func TestPodarCopiasConLaGuardiaDelReloj(t *testing.T) {
	d := t.TempDir()
	id, _ := age.GenerateX25519Identity()
	destino := filepath.Join(d, "copias")
	os.MkdirAll(destino, 0o700)
	os.WriteFile(filepath.Join(destino, "20261201.tar.gz.age"), nil, 0o600)
	confiable := false
	r := Respaldo{Destino: destino, Destinatarios: []string{id.Recipient().String()}, Ahora: func() time.Time { return time.Date(2028, 1, 1, 3, 0, 0, 0, time.UTC) },
		HoraBuena: func() (bool, error) { return confiable, nil },
		Preparar:  func(dir string) error { return os.WriteFile(filepath.Join(dir, "o.db"), []byte("base"), 0o600) }}
	if hizo, err := r.Correr(t.Context()); !hizo || err != nil {
		t.Fatal(hizo, err)
	}
	if _, err := os.Stat(filepath.Join(destino, "20261201.tar.gz.age")); err != nil {
		t.Fatal("pruned with a clock that isn't trusted")
	}
	confiable = true
	os.WriteFile(filepath.Join(destino, Pedir), nil, 0o600)
	r.Correr(t.Context())
	if _, err := os.Stat(filepath.Join(destino, "20261201.tar.gz.age")); err == nil {
		t.Fatal("with a trusted clock, it is pruned")
	}
}
