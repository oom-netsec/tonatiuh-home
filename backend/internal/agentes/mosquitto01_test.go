package agentes

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.1: sin unidades en el host, el núcleo deja el passwd y la ACL de mosquitto en la carpeta compartida; mosquitto los vigila y recarga.
func TestPasswdYACLParaMosquitto(t *testing.T) {
	s, carpeta, _ := nuevo(t)
	a, _, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	x, _ := s.De(equipo)
	p, err := os.ReadFile(filepath.Join(carpeta, Passwd))
	if err != nil || string(p) != a.Usuario+":"+x.hash+"\n" {
		t.Fatalf("%q %v", p, err)
	}
	acl, _ := os.ReadFile(filepath.Join(carpeta, ACL))
	if string(acl) != "user "+a.Usuario+"\ntopic write tonatiuh/agente/"+a.Usuario+"/estado\n" {
		t.Fatalf("%q", acl)
	}
	for _, n := range []string{Passwd, ACL, Archivo} {
		if i, _ := os.Stat(filepath.Join(carpeta, n)); i.Mode().Perm() != 0o640 {
			t.Fatal(n, "lo leen por grupo; nadie más", i.Mode())
		}
	}
	if err := s.Revocar(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if p, _ := os.ReadFile(filepath.Join(carpeta, Passwd)); len(p) != 0 {
		t.Fatalf("revocado: fuera del passwd %q", p)
	}
}
