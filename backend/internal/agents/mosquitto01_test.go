package agents

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.1: sin unidades en el host, el núcleo deja el passwd y la ACL de mosquitto en la carpeta compartida; mosquitto los vigila y recarga.
func TestPasswdYaclForMosquitto(t *testing.T) {
	s, folder, _ := newer(t)
	a, _, err := s.Create(t.Context(), device, "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	x, _ := s.From(device)
	p, err := os.ReadFile(filepath.Join(folder, Passwd))
	if err != nil || string(p) != a.User+":"+x.hash+"\n" {
		t.Fatalf("%q %v", p, err)
	}
	acl, _ := os.ReadFile(filepath.Join(folder, ACL))
	if string(acl) != "user "+a.User+"\ntopic write tonatiuh/agente/"+a.User+"/estado\n" {
		t.Fatalf("%q", acl)
	}
	for _, n := range []string{Passwd, ACL, File} {
		if i, _ := os.Stat(filepath.Join(folder, n)); i.Mode().Perm() != 0o640 {
			t.Fatal(n, "lo leen por grupo; nadie más", i.Mode())
		}
	}
	if err := s.Revoke(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if p, _ := os.ReadFile(filepath.Join(folder, Passwd)); len(p) != 0 {
		t.Fatalf("revocado: fuera del passwd %q", p)
	}
}
