package agentes

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/migraciones"
)

// El hash es PBKDF2-SHA512 en el formato $7$ de mosquitto (valor de referencia sacado con Python hashlib).
func TestHashComoMosquitto(t *testing.T) {
	const quiero = "$7$10000$MDEyMzQ1Njc4OWFi$LVkQoV4Jwwyufd0M07FIqHQOg0xR6Wf6pvYTK2oUTxOVoIlay5i5/f88l66f2TKrfZoA78E7srci2oFgTjBxdQ=="
	if h := hash("contrasena-de-prueba", []byte("0123456789ab"), 10000); h != quiero {
		t.Fatal(h)
	}
}

func nuevo(t *testing.T) (*Servicio, string, *bitacora.Bitacora) {
	t.Helper()
	d := t.TempDir()
	op, err := base.Abrir(t.Context(), filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { op.Cerrar() })
	bit := bitacora.Nueva(op, filepath.Join(d, "ancla"), time.Now)
	carpeta := filepath.Join(d, "agentes")
	os.MkdirAll(carpeta, 0o700)
	s, err := Nuevo(t.Context(), op, bit, carpeta, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return s, carpeta, bit
}

type archivo struct {
	Cambiado time.Time
	Agentes  []struct{ Usuario, Hash string }
}

func leer(t *testing.T, carpeta string) archivo {
	t.Helper()
	var a archivo
	d, err := os.ReadFile(filepath.Join(carpeta, Archivo))
	if err != nil || json.Unmarshal(d, &a) != nil {
		t.Fatal(string(d), err)
	}
	return a
}

const equipo = "0197a000-0000-7000-8000-00000000a1b2"

func TestAltaRotarRevocar(t *testing.T) {
	s, carpeta, _ := nuevo(t)
	a, clave, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9")
	if err != nil || a.Usuario != "agente-0197a00000007000800000000000a1b2" || len(clave) < 32 || a.Tema != "tonatiuh/agente/agente-0197a00000007000800000000000a1b2/estado" {
		t.Fatal(a, err)
	}
	f := leer(t, carpeta)
	if len(f.Agentes) != 1 || f.Agentes[0].Usuario != a.Usuario || !regexp.MustCompile(`^\$7\$10000\$[A-Za-z0-9+/=]{16}\$[A-Za-z0-9+/=]{88}$`).MatchString(f.Agentes[0].Hash) {
		t.Fatalf("%+v", f)
	}
	d, _ := os.ReadFile(filepath.Join(carpeta, Archivo))
	if strings.Contains(string(d), clave) {
		t.Fatal("la contraseña en el archivo")
	}
	if _, _, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).HTTP != 409 {
		t.Fatal("dos veces:", err)
	}
	if x, ok := s.De(equipo); !ok || x.Rotado != nil || !Coincide(clave, x.hash) {
		t.Fatal(x)
	}
	if o := s.Ordenes(); len(o) != 1 || o[0].Usuario != a.Usuario || o[0].Equipo != equipo {
		t.Fatal("el recolector sabe de quién es:", o)
	}
	_, otra, err := s.Rotar(t.Context(), equipo, "jefe", "192.0.2.9")
	if err != nil || otra == clave {
		t.Fatal(err)
	}
	if x, _ := s.De(equipo); x.Rotado == nil || Coincide(clave, x.hash) || !Coincide(otra, x.hash) || leer(t, carpeta).Agentes[0].Hash != x.hash {
		t.Fatal("la anterior sigue sirviendo")
	}
	if err := s.Revocar(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.De(equipo); ok || len(leer(t, carpeta).Agentes) != 0 {
		t.Fatal("sigue")
	}
	if len(s.Ordenes()) != 0 {
		t.Fatal("revocado: fuera de las órdenes en el acto")
	}
	if err := s.Revocar(t.Context(), equipo, "jefe", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Fatal(err)
	}
	if _, _, err := s.Rotar(t.Context(), equipo, "jefe", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Fatal(err)
	}
}

func TestTopeYSinCarpeta(t *testing.T) {
	s, _, _ := nuevo(t)
	for i := range Maximo {
		if _, _, err := s.Crear(t.Context(), fmt.Sprintf("0197a000-0000-7000-8000-%012d", i), "jefe", "x"); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, _, err := s.Crear(t.Context(), equipo, "jefe", "x"); fallo.De(err) == nil || fallo.De(err).Texto.Clave != "error.agente.tope" {
		t.Fatal(err)
	}
	s.carpeta = filepath.Join(t.TempDir(), "no-existe")
	if err := s.Revocar(t.Context(), fmt.Sprintf("0197a000-0000-7000-8000-%012d", 0), "jefe", "x"); fallo.De(err) == nil || fallo.De(err).HTTP != 503 {
		t.Fatal("sin poder escribir el archivo no se cambia nada:", err)
	}
	if _, ok := s.De(fmt.Sprintf("0197a000-0000-7000-8000-%012d", 0)); !ok {
		t.Fatal("se revocó sin avisar al broker")
	}
}

// El host acusa en aplicado.json (Release): hasta que su «cambiado» sea el último que escribió el núcleo, el broker está pendiente.
func acusar(t *testing.T, carpeta, cambiado string) {
	t.Helper()
	d, _ := json.Marshal(map[string]string{"cambiado": cambiado, "aplicado": "2026-12-02T18:00:00Z"})
	if err := os.WriteFile(filepath.Join(carpeta, Aplicado), d, 0o600); err != nil {
		t.Fatal(err)
	}
}

func cambiado(t *testing.T, carpeta string) string {
	t.Helper()
	var x struct{ Cambiado string }
	d, _ := os.ReadFile(filepath.Join(carpeta, Archivo))
	if json.Unmarshal(d, &x) != nil || x.Cambiado == "" {
		t.Fatal(string(d))
	}
	return x.Cambiado
}

func TestAcuseDelHost(t *testing.T) {
	s, carpeta, _ := nuevo(t)
	if !s.Pendiente() {
		t.Fatal("sin acuse, pendiente")
	}
	acusar(t, carpeta, cambiado(t, carpeta))
	if s.Pendiente() {
		t.Fatal("acusado")
	}
	if _, _, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if !s.Pendiente() {
		t.Fatal("el alta, pendiente hasta su acuse")
	}
	acusar(t, carpeta, cambiado(t, carpeta))
	if err := s.Revocar(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if len(s.Ordenes()) != 0 {
		t.Fatal("el recolector lo deja en el acto")
	}
	r, hay := s.Revocado(equipo)
	if !hay || r.Revocado == nil || !s.Pendiente() {
		t.Fatal("revocado, pendiente en el broker:", r, hay)
	}
	os.WriteFile(filepath.Join(carpeta, Aplicado), []byte("{roto"), 0o600)
	if !s.Pendiente() {
		t.Fatal("un acuse que no se entiende no cuenta")
	}
	acusar(t, carpeta, cambiado(t, carpeta))
	if _, hay := s.Revocado(equipo); hay || s.Pendiente() {
		t.Fatal("con el acuse, ya no se dice")
	}
}

// Al retirar o borrar el equipo, su credencial se va en la misma transacción.
func TestQuitarEnLaMismaTransaccion(t *testing.T) {
	s, carpeta, _ := nuevo(t)
	if _, _, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	var despues func()
	err := s.b.Tx(t.Context(), func(tx base.Consultor) (err error) {
		despues, err = s.QuitarEn(t.Context(), tx, equipo, "jefe", "192.0.2.9")
		return err
	})
	if err != nil || despues == nil {
		t.Fatal(err)
	}
	despues()
	if _, hay := s.De(equipo); hay || len(leer(t, carpeta).Agentes) != 0 || len(s.Ordenes()) != 0 {
		t.Fatal("sigue")
	}
	if _, hay := s.Revocado(equipo); !hay {
		t.Fatal("se dice revocado hasta el acuse")
	}
	if d, err := s.QuitarEn(t.Context(), nil, "0197a000-0000-7000-8000-00000000ffff", "jefe", ""); err != nil || d != nil {
		t.Fatal("sin agente no hace nada", err)
	}
}

// Audit 0.3: rotating a credential didn't mark it pending, so the agent was shown as working while the broker still had the old one.
func TestRotarQuedaPendiente(t *testing.T) {
	s, carpeta, _ := nuevo(t)
	if _, _, err := s.Crear(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	acusar(t, carpeta, cambiado(t, carpeta))
	if o := s.Ordenes(); len(o) != 1 || o[0].Pendiente || s.Pendiente() {
		t.Fatal("acknowledged:", o)
	}
	if _, _, err := s.Rotar(t.Context(), equipo, "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if o := s.Ordenes(); len(o) != 1 || !o[0].Pendiente || !s.Pendiente() {
		t.Fatal("rotated: pending until the host acknowledges the new credential:", o)
	}
}
