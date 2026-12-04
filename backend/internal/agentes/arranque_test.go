package agentes

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/migraciones"
)

// Revisión de 1.16: al reiniciar el núcleo, el acuse que hay es el de antes (el archivo se reescribe al arrancar y queda pendiente).
// Los agentes que ya existían siguen contando desde su alta; sin esto, cada reinicio deja a todos sin datos hasta otro acuse.
func TestReinicioConElAcuseViejo(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	b, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	ahora := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	reloj := func() time.Time { return ahora }
	carpeta := filepath.Join(d, "agentes")
	os.MkdirAll(carpeta, 0o700)
	bit := bitacora.Nueva(b, "", reloj)
	s, err := Nuevo(ctx, b, bit, carpeta, reloj)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Crear(ctx, "0197a000-0000-7000-8000-00000000a1b2", "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	var x struct{ Cambiado string }
	j, _ := os.ReadFile(filepath.Join(carpeta, Archivo))
	json.Unmarshal(j, &x)
	acuse, _ := json.Marshal(map[string]string{"cambiado": x.Cambiado, "aplicado": "2026-12-02T12:00:00Z"})
	os.WriteFile(filepath.Join(carpeta, Aplicado), acuse, 0o600)
	if o := s.Ordenes(); len(o) != 1 || o[0].Pendiente {
		t.Fatal("acusada:", o)
	}
	ahora = ahora.Add(time.Hour)
	s, err = Nuevo(ctx, b, bit, carpeta, reloj) // el núcleo arranca de nuevo: reescribe agentes.json, el acuse es el de antes
	if err != nil {
		t.Fatal(err)
	}
	if o := s.Ordenes(); len(o) != 1 || o[0].Pendiente || !o[0].Desde.Equal(a.Creado) {
		t.Fatal("tras reiniciar se quedó sin datos:", o)
	}
}
