// Package paridad corre la app anterior (legado/app, Python) sobre los mismos datos, para comparar en las pruebas.
// No copia ningún dato de la casa: lee los que ya están en el repo.
package paridad

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Legado es la carpeta de la app anterior. Que no esté es una falla, no un salto: sin ella la prueba no compara nada.
func Legado(t testing.TB) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for ; d != "/"; d = filepath.Dir(d) {
		if l := filepath.Join(d, "legado/app"); existe(l) {
			return l
		}
	}
	t.Fatal("no está legado/app: no hay con qué comparar")
	return ""
}

func existe(ruta string) bool { _, err := os.Stat(ruta); return err == nil }

// Python ejecuta codigo en legado/app (con el paquete catalyst a la mano y `entra` con los datos) y deja en destino lo que imprima como JSON.
func Python(t testing.TB, codigo string, entra, destino any) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("sin python3 no hay con qué comparar")
	}
	j, err := json.Marshal(entra)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("python3", "-c", "import json, sys\nentra = json.load(sys.stdin)\n"+codigo)
	c.Dir, c.Stdin = Legado(t), bytes.NewReader(j)
	c.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "TZ=Etc/GMT+6")
	var sale, mal bytes.Buffer
	c.Stdout, c.Stderr = &sale, &mal
	if err := c.Run(); err != nil {
		t.Fatalf("%v: %s", err, mal.String())
	}
	if err := json.Unmarshal(sale.Bytes(), destino); err != nil {
		t.Fatalf("%v: %.300s", err, sale.String())
	}
}

// Datos lee un archivo de legado/app/tests/datos.
func Datos(t testing.TB, nombre string, destino any) {
	t.Helper()
	d, err := os.ReadFile(filepath.Join(Legado(t), "tests/datos", nombre))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(d, destino); err != nil {
		t.Fatal(err)
	}
}
