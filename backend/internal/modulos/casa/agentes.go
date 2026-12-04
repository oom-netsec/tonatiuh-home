package casa

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt"
)

// Topes de agentes.yaml (1.14).
const (
	agenteMaxBytes = 16 << 10
	agenteMinimo   = 30 * time.Second
	agenteDiscos   = 16
	agenteServ     = 32
	agenteHora     = 10 * time.Minute
)

// TemaAgentes: el de todos; cada uno publica en el suyo.
const TemaAgentes = "tonatiuh/agente/+/estado"

var temaAgente = regexp.MustCompile(`^tonatiuh/agente/(agente-[0-9a-f]{32})/estado$`)

// Agentes recibe por MQTT lo que publican los agentes. Solo se suscribe y lee: a un agente no se le manda nada.
type Agentes struct {
	MQTT  mqtt.Opciones
	Ahora func() time.Time
}

// Correr hasta que se corte. Entrega lo último de cada agente conocido; sin noticias, cada minuto lo mismo (así se sabe que se escucha).
func (a Agentes) Correr(ctx context.Context, ordenes func() lectura.Ordenes, entregar func(any, error)) error {
	x, err := mqtt.Conectar(ctx, a.MQTT)
	if err != nil {
		return err
	}
	defer x.Cerrar()
	if err := x.Suscribir(TemaAgentes); err != nil {
		return err
	}
	var mu sync.Mutex
	ultimo, tomado, tirados := map[string]lectura.DatosAgente{}, map[string]time.Time{}, map[string]int{}
	foto := func() []lectura.DatosAgente {
		r := []lectura.DatosAgente{}
		for _, o := range ordenes().Agentes {
			d := ultimo[o.Usuario]
			if o.Pendiente || d.Leido.Before(o.Desde) { // llegó antes del acuse de la credencial vigente: del revocado (1.16)
				d = lectura.DatosAgente{}
			}
			d.Usuario, d.Equipo, d.Descartados = o.Usuario, o.Equipo, tirados[o.Usuario]
			r = append(r, d)
		}
		slices.SortFunc(r, func(p, q lectura.DatosAgente) int { return strings.Compare(p.Usuario, q.Usuario) })
		return r
	}
	fin := make(chan struct{})
	defer close(fin)
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-fin:
				return
			case <-t.C:
				mu.Lock()
				entregar(foto(), nil)
				mu.Unlock()
			}
		}
	}()
	return x.LeerConMarca(func(tema string, d []byte, retenido bool) {
		m := temaAgente.FindStringSubmatch(tema)
		ords := ordenes().Agentes
		i := slices.IndexFunc(ords, func(o lectura.AgenteOrden) bool { return m != nil && o.Usuario == m[1] })
		if i < 0 {
			return // de nadie (o revocado): ni se cuenta
		}
		u, ahora := m[1], a.Ahora()
		mu.Lock()
		defer mu.Unlock()
		// pendiente: mosquitto aún no aplica la credencial vigente; lo que llegue puede ser del revocado (o su retenido sin marca) (1.16)
		if ords[i].Pendiente || retenido || len(d) > agenteMaxBytes || ahora.Sub(tomado[u]) < agenteMinimo { // retenido: un estado viejo (agentes.yaml: retener false)
			tirados[u]++
		} else if r, err := leerAgente(d, ahora); err != nil {
			tirados[u]++
		} else {
			ultimo[u], tomado[u] = r, ahora
		}
		entregar(foto(), nil)
	})
}

// leerAgente: lo de agentes.yaml (v 1); lo demás se ignora, lo fuera de rango no se sabe.
func leerAgente(d []byte, ahora time.Time) (lectura.DatosAgente, error) {
	var x struct {
		V          int    `json:"v"`
		Enviado    string `json:"enviado"`
		CPU        any    `json:"cpu"`
		RAM        any    `json:"ram"`
		EncendidoH any    `json:"encendido_h"`
		Discos     []struct {
			Nombre string `json:"nombre"`
			Pct    any    `json:"pct"`
		} `json:"discos"`
		Servicios []struct {
			Nombre string `json:"nombre"`
			Activo bool   `json:"activo"`
		} `json:"servicios"`
		SO *struct {
			Nombre, Version string
		} `json:"so"`
		Parches *struct {
			Pendientes *int   `json:"pendientes"`
			Revisado   string `json:"revisado"`
		} `json:"parches"`
	}
	r := lectura.DatosAgente{Leido: ahora.UTC()}
	if json.Unmarshal(d, &x) != nil || x.V != 1 {
		return r, errors.New("ilegible")
	}
	if _, es := x.CPU.(string); es {
		return r, errors.New("ilegible")
	}
	r.CPU, r.RAM, r.EncendidoH = numeroDe(x.CPU, 0, 100), numeroDe(x.RAM, 0, 100), numeroDe(x.EncendidoH, 0, 1e6)
	if t, err := time.Parse(time.RFC3339, x.Enviado); err == nil && (t.Sub(ahora) > agenteHora || ahora.Sub(t) > agenteHora) {
		r.HoraRara = true
	}
	for _, k := range x.Discos[:min(len(x.Discos), agenteDiscos)] {
		if n := lectura.DeEquipo(k.Nombre); n != "" {
			r.Discos = append(r.Discos, lectura.Disco{Nombre: n, Pct: numeroDe(k.Pct, 0, 100)})
		}
	}
	for _, s := range x.Servicios[:min(len(x.Servicios), agenteServ)] {
		if n := lectura.DeEquipo(s.Nombre); n != "" {
			r.Servicios = append(r.Servicios, lectura.ServicioAgente{Nombre: n, Activo: s.Activo})
		}
	}
	if x.SO != nil {
		r.SO = lectura.DeEquipo(strings.TrimSpace(x.SO.Nombre + " " + x.SO.Version))
	}
	if p := x.Parches; p != nil {
		if p.Pendientes != nil && *p.Pendientes >= 0 && *p.Pendientes < 100000 {
			r.Parches = p.Pendientes
		}
		if t, err := time.Parse(time.RFC3339, p.Revisado); err == nil {
			t = t.UTC()
			r.ParchesRevisado = &t
		}
	}
	return r, nil
}
