package agents

import (
	"os"
	"path/filepath"
	"testing"
)

// 0.1: with no units on the host, the core leaves mosquitto's passwd and ACL in the shared folder; mosquitto watches and reloads them.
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
	if string(acl) != "user "+a.User+"\ntopic write tonatiuh/agent/"+a.User+"/state\ntopic write tonatiuh/agente/"+a.User+"/estado\n" { // v2, and v1 until 1.0
		t.Fatalf("%q", acl)
	}
	for _, n := range []string{Passwd, ACL, File} {
		if i, _ := os.Stat(filepath.Join(folder, n)); i.Mode().Perm() != 0o640 {
			t.Fatal(n, "read by group; nobody else", i.Mode())
		}
	}
	if err := s.Revoke(t.Context(), device, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if p, _ := os.ReadFile(filepath.Join(folder, Passwd)); len(p) != 0 {
		t.Fatalf("revoked: out of passwd %q", p)
	}
}
