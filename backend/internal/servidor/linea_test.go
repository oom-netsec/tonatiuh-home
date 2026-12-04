package servidor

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
	"tonatiuh/backend/internal/base"
)

func (b *banco) syslog(t time.Time, texto string) {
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
	fmt.Fprintf(f, `{"recibido":%q,"equipo":"switch","ip":"192.0.2.2","facilidad":"local7","severidad":5,"nivel":"notice","cisco":"SYS-5-CONFIG_I","texto":%q,"crudo":"x"}`+"\n", t.Format(time.RFC3339Nano), texto)
	if err := f.Close(); err != nil {
		b.t.Fatal(err)
	}
}

func (b *banco) linea(q string) (r api.LineaTiempo200JSONResponse) {
	b.t.Helper()
	b.pasa(16 * time.Second) // lo recordado
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/operacion/linea-tiempo?" + q, rol: "lector"}, &r)
	return r
}

func dicen(r api.LineaTiempo200JSONResponse) string {
	var l []string
	for _, c := range r.Datos {
		l = append(l, string(c.Tipo)+":"+c.Que)
	}
	return strings.Join(l, " | ")
}

func TestLineaTiempo(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	if r := b.linea(""); len(r.Datos) != 0 || r.Siguiente != nil {
		t.Fatalf("%+v", r)
	}
	b.respaldar()
	b.pasa(time.Hour)
	b.syslog(b.ahora(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV\n ip secreto password 7 muysecreta", 1)
	b.pasa(time.Hour)
	b.respaldar()
	r := b.linea("")
	if len(r.Datos) != 2 || dicen(r) != "renglones:Cambió Gi0/8; hay un candidato, sin probar | sesion:Alguien tocó la configuración" || r.Datos[0].Quien != nil || *r.Datos[0].Candidatos[0].Quien != "ana" || *r.Datos[0].Candidatos[0].Desde != "192.0.2.60" || *r.Datos[0].Puerto != "Gi0/8" || r.Datos[0].RespaldoB == nil || len(r.Opciones.Quienes) != 1 {
		t.Fatalf("%+v", r)
	}
	if r.Datos[0].SinComprobar != nil && *r.Datos[0].SinComprobar || r.Datos[1].SinComprobar == nil || !*r.Datos[1].SinComprobar {
		t.Error("solo la sesión es solo del syslog (1.16)", r.Datos[0].SinComprobar, r.Datos[1].SinComprobar)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/linea-tiempo", rol: "lector"}); strings.Contains(w.Body.String(), "muysecreta") {
		t.Error("salió un secreto")
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/linea-tiempo", rol: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
	// la misma configuración después de tocarla: quedó igual
	b.pasa(time.Hour)
	b.syslog(b.ahora(), "Configured from console by ana on vty0 (192.0.2.60)")
	b.pasa(time.Hour)
	b.respaldar()
	if r = b.linea(""); len(r.Datos) != 3 || !r.Datos[0].QuedoIgual {
		t.Fatal(dicen(r))
	}
	// un plan es un solo cambio, con su plantilla
	b.ej.acaba = quedaTodo
	b.vivo("libre", 1, true, 0)
	b.pasa(3 * time.Minute)
	b.vivo("libre", 1, true, 0)
	m := b.simulacro("Gi0/9", "plantilla=pc&descripcion=PC&vlan=10&leer=true")
	var e api.PlanEstado
	b.bien(b.conPIN("POST", "/red/switch/puertos/Gi0%2F9/plan", map[string]any{"plantilla": "pc", "descripcion": "PC", "vlan": 10, "huella": *m.Huella}), &e)
	b.plan(e.Id.String())
	b.s.Acciones.Esperar()
	r = b.linea("tipo=plan")
	if dicen(r) != "plan:Para PC en Gi0/9" || len(r.Datos[0].Bloques[0].Filas) != 3 {
		t.Fatalf("%s %+v", dicen(r), r.Datos)
	}
	for q, n := range map[string]int{"equipo=ewc": 0, "quien=ana": 3, "quien=nadie": 0, "q=PARA+pc": 1, "q=TV": 0, "q=secreto": 1, "tipo=efecto": 0, "tipo=sesion": 2} {
		if r := b.linea(q); len(r.Datos) != n {
			t.Error(q, dicen(r))
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/linea-tiempo?cursor=zz", rol: "lector"}); w.Code != http.StatusBadRequest {
		t.Error(w.Code)
	}
}

// De uno en uno no se pierde ni se repite ninguno, tampoco los del mismo instante ni los de meses atrás.
func TestLineaTiempoPorPaginas(t *testing.T) {
	b := nuevoBanco(t)
	ahora := b.ahora()
	quiero := map[string]bool{}
	ins := func(hace time.Duration, i int) {
		id := fmt.Sprintf("0197a000-0000-7000-8000-0000000000%02d", i)
		x := ahora.Add(-hace).Unix()
		if err := b.op.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,'apagar','Gi0/9','hecha','arriba','apagado','',?,?,'jefe','192.0.2.9')", id, x, x)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		quiero["a-"+id] = true
	}
	for i, d := range []time.Duration{time.Hour, time.Hour, time.Hour, 20 * 24 * time.Hour, 100 * 24 * time.Hour, 100 * 24 * time.Hour, 182 * 24 * time.Hour} {
		ins(d, i)
	}
	for _, limite := range []int{1, 2, 100} {
		visto, cursor, n := map[string]bool{}, "", 0
		for {
			r := b.linea(fmt.Sprintf("limite=%d&cursor=%s", limite, cursor))
			for _, c := range r.Datos {
				if visto[c.Id] {
					t.Error("repetido", c.Id)
				}
				visto[c.Id] = true
			}
			if n++; r.Siguiente == nil || n > 30 {
				break
			}
			cursor = *r.Siguiente
		}
		if len(visto) != len(quiero) {
			t.Errorf("límite %d: %d de %d en %d páginas", limite, len(visto), len(quiero), n)
		}
	}
}

// B14 (1.16), el caso de la auditoría: respaldo A, CONFIG_I que cambia algo, respaldo B, y la ventana pedida desde entre A y el
// CONFIG_I. Lo que cambió no puede salir «se tocó y quedó igual». No se reprodujo (tramo carga el respaldo B y Unir lo atribuye):
// queda como guardia.
func TestLineaOrillaEntreRespaldoYConfig(t *testing.T) {
	b := nuevoBanco(t)
	c := b.conPuertos(true)
	b.respaldar()
	b.pasa(time.Hour)
	b.respaldar() // A: sin cambios, un «visto» antes del CONFIG_I
	a := b.ahora()
	b.pasa(15 * time.Minute)
	b.syslog(b.ahora(), "Configured from console by ana on vty0 (192.0.2.60)")
	*c = strings.Replace(*c, " description TV", " description TV2", 1)
	b.pasa(5 * time.Minute)
	b.respaldar() // B, con el cambio
	b.pasa(time.Hour)
	b.respaldar() // sin cambios: un «visto» después
	r := b.linea("desde=" + url.QueryEscape(a.Add(10*time.Minute).UTC().Format(time.RFC3339)))
	for _, x := range r.Datos {
		if x.QuedoIgual {
			t.Fatalf("salió igual: %s", dicen(r))
		}
	}
	if !strings.Contains(dicen(r), "Cambió Gi0/8") {
		t.Fatalf("no salió el cambio: %s", dicen(r))
	}
}
