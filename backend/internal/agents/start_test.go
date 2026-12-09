package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
)

// Al reiniciar el núcleo, el acuse que hay es el de antes (el archivo se reescribe al arrancar y queda pendiente).
// Los agentes que ya existían siguen contando desde su alta; sin esto, cada reinicio deja a todos sin datos hasta otro acuse.
func TestRestartWithOldAck(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	b, err := db.Open(ctx, filepath.Join(d, "o.db"), migrations.Operations, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	folder := filepath.Join(d, "agentes")
	os.MkdirAll(folder, 0o700)
	bit := auditlog.New(b, "", clock)
	s, err := New(ctx, b, bit, folder, clock)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Create(ctx, "0197a000-0000-7000-8000-00000000a1b2", "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	var x struct{ Changed string }
	j, _ := os.ReadFile(filepath.Join(folder, File))
	json.Unmarshal(j, &x)
	ack, _ := json.Marshal(map[string]string{"cambiado": x.Changed, "aplicado": "2026-12-02T12:00:00Z"})
	os.WriteFile(filepath.Join(folder, Applied), ack, 0o600)
	if or := s.Orders(); len(or) != 1 || or[0].Pending {
		t.Fatal("acusada:", or)
	}
	now = now.Add(time.Hour)
	s, err = New(ctx, b, bit, folder, clock) // el núcleo arranca de nuevo: reescribe agentes.json, el acuse es el de antes
	if err != nil {
		t.Fatal(err)
	}
	if or := s.Orders(); len(or) != 1 || or[0].Pending || !or[0].Since.Equal(a.Created) {
		t.Fatal("tras reiniciar se quedó sin datos:", or)
	}
}
