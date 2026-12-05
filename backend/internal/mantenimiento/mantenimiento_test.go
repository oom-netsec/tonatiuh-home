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
