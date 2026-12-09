package server

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/db"
)

func (b *bench) syslog(t time.Time, text string) {
	b.t.Helper()
	t = t.UTC()
	d := filepath.Join(b.s.c.Syslog, "switch", t.Format("2006-01"))
	if err := os.MkdirAll(d, 0o700); err != nil {
		b.t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(d, t.Format("2006-01-02")+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		b.t.Fatal(err)
	}
	fmt.Fprintf(f, `{"recibido":%q,"equipo":"switch","ip":"192.0.2.2","facilidad":"local7","severidad":5,"nivel":"notice","cisco":"SYS-5-CONFIG_I","texto":%q,"crudo":"x"}`+"\n", t.Format(time.RFC3339Nano), text)
	if err := f.Close(); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) timeline(q string) (r api.Timeline200JSONResponse) {
	b.t.Helper()
	b.passes(16 * time.Second) // lo recordado
	b.good(req{method: "GET", rpath: "/api/v1/operacion/linea-tiempo?" + q, role: "lector"}, &r)
	return r
}

func say(r api.Timeline200JSONResponse) string {
	var l []string
	for _, c := range r.Data {
		l = append(l, string(c.Type)+":"+c.What)
	}
	return strings.Join(l, " | ")
}

func TestTimelineTime(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	if r := b.timeline(""); len(r.Data) != 0 || r.Next != nil {
		t.Fatalf("%+v", r)
	}
	b.backup()
	b.passes(time.Hour)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV\n ip secreto password 7 muysecreta", 1)
	b.passes(time.Hour)
	b.backup()
	r := b.timeline("")
	if len(r.Data) != 2 || say(r) != "renglones:Cambió Gi0/8; hay un candidato, sin probar | sesion:Alguien tocó la configuración" || r.Data[0].Who != nil || *r.Data[0].Candidates[0].Who != "ana" || *r.Data[0].Candidates[0].Since != "192.0.2.60" || *r.Data[0].Port != "Gi0/8" || r.Data[0].BackupB == nil || len(r.Options.Who) != 1 {
		t.Fatalf("%+v", r)
	}
	if r.Data[0].Unchecked != nil && *r.Data[0].Unchecked || r.Data[1].Unchecked == nil || !*r.Data[1].Unchecked {
		t.Error("solo la sesión es solo del syslog", r.Data[0].Unchecked, r.Data[1].Unchecked)
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/linea-tiempo", role: "lector"}); strings.Contains(w.Body.String(), "muysecreta") {
		t.Error("salió un secreto")
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/linea-tiempo", role: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
	// la misma configuración después de tocarla: quedó igual
	b.passes(time.Hour)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	b.passes(time.Hour)
	b.backup()
	if r = b.timeline(""); len(r.Data) != 3 || !r.Data[0].Unchanged {
		t.Fatal(say(r))
	}
	// un plan es un solo cambio, con su plantilla
	b.eg.ends = allRemains
	b.live("libre", 1, true, 0)
	b.passes(3 * time.Minute)
	b.live("libre", 1, true, 0)
	m := b.dryRun("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanState
	b.good(b.withPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Fingerprint}), &e)
	b.plan(e.Id.String())
	b.s.Actions.Wait()
	r = b.timeline("tipo=plan")
	if say(r) != "plan:Para PC en Gi0/9" || len(r.Data[0].Blocks[0].Rows) != 3 {
		t.Fatalf("%s %+v", say(r), r.Data)
	}
	for q, n := range map[string]int{"equipo=ewc": 0, "quien=ana": 3, "quien=nadie": 0, "q=PARA+pc": 1, "q=TV": 0, "q=secreto": 1, "tipo=efecto": 0, "tipo=sesion": 2} {
		if r := b.timeline(q); len(r.Data) != n {
			t.Error(q, say(r))
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/operacion/linea-tiempo?cursor=zz", role: "lector"}); w.Code != http.StatusBadRequest {
		t.Error(w.Code)
	}
}

// De uno en uno no se pierde ni se repite ninguno, tampoco los del mismo instante ni los de meses atrás.
func TestTimelineTimeByPages(t *testing.T) {
	b := newBench(t)
	now := b.now()
	want := map[string]bool{}
	ins := func(ago time.Duration, i int) {
		id := fmt.Sprintf("0197a000-0000-7000-8000-0000000000%02d", i)
		x := now.Add(-ago).Unix()
		if err := b.op.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,'apagar','Gi0/9','hecha','arriba','apagado','',?,?,'jefe','192.0.2.9')", id, x, x)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		want["a-"+id] = true
	}
	for i, d := range []time.Duration{time.Hour, time.Hour, time.Hour, 20 * 24 * time.Hour, 100 * 24 * time.Hour, 100 * 24 * time.Hour, 182 * 24 * time.Hour} {
		ins(d, i)
	}
	for _, bound := range []int{1, 2, 100} {
		seen, cursor, n := map[string]bool{}, "", 0
		for {
			r := b.timeline(fmt.Sprintf("limite=%d&cursor=%s", bound, cursor))
			for _, c := range r.Data {
				if seen[c.Id] {
					t.Error("repetido", c.Id)
				}
				seen[c.Id] = true
			}
			if n++; r.Next == nil || n > 30 {
				break
			}
			cursor = *r.Next
		}
		if len(seen) != len(want) {
			t.Errorf("límite %d: %d de %d en %d páginas", bound, len(seen), len(want), n)
		}
	}
}

// B14, el caso de la auditoría: respaldo A, CONFIG_I que cambia algo, respaldo B, y la ventana pedida desde entre A y el
// CONFIG_I. Lo que cambió no puede salir «se tocó y quedó igual». No se reprodujo (tramo carga el respaldo B y Unir lo atribuye):
// queda como guardia.
func TestTimelineEdgeBetweenBackupAndConfig(t *testing.T) {
	b := newBench(t)
	c := b.withPorts(true)
	b.backup()
	b.passes(time.Hour)
	b.backup() // A: sin cambios, un «visto» antes del CONFIG_I
	a := b.now()
	b.passes(15 * time.Minute)
	b.syslog(b.now(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV2", 1)
	b.passes(5 * time.Minute)
	b.backup() // B, con el cambio
	b.passes(time.Hour)
	b.backup() // sin cambios: un «visto» después
	r := b.timeline("desde=" + url.QueryEscape(a.Add(10*time.Minute).UTC().Format(time.RFC3339)))
	for _, x := range r.Data {
		if x.Unchanged {
			t.Fatalf("salió igual: %s", say(r))
		}
	}
	if !strings.Contains(say(r), "Cambió Gi0/8") {
		t.Fatalf("no salió el cambio: %s", say(r))
	}
}
