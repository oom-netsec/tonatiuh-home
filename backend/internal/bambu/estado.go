package bambu

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const (
	callada    = 5 * time.Minute // sin mensajes: está apagada o sin red
	maxErrores = 20
	maxPiezas  = 8 // AMS y bandejas que se recuerdan
)

var estados = map[string]string{"IDLE": "en espera", "PREPARE": "preparando", "SLICING": "laminando", "INIT": "iniciando", "RUNNING": "imprimiendo", "PAUSE": "en pausa", "FINISH": "terminada", "FAILED": "falló"}

type bandeja struct{ material, color string }

// estado acumulado: los mensajes traen solo lo que cambió.
type estado struct {
	leido         time.Time
	desconectada  bool // lo dijo la nube
	crudo, tarea  string
	tareaID       string
	avance        *float64
	capa, capas   *int
	restante      *int // segundos, contados desde termina
	termina       time.Time
	temp          [4]*float64 // boquilla, su objetivo, cama, su objetivo
	luz           *bool
	humedad       map[int]int
	ams           map[int]map[int]bandeja
	activa        int
	errorImpresor int64
	avisos        []string
}

func nuevoEstado() *estado {
	return &estado{humedad: map[int]int{}, ams: map[int]map[int]bandeja{}, activa: -1}
}

type objeto = map[string]any

// aplicar un mensaje. Un campo con forma rara se ignora; los demás valen. reconecto: la impresora volvió a la nube.
func (e *estado) aplicar(d []byte, ahora time.Time) (reconecto, ok bool) {
	var m objeto
	if json.Unmarshal(d, &m) != nil {
		return false, false
	}
	if ev, es := m["event"].(objeto); es {
		switch ev["event"] {
		case "client.disconnected":
			e.desconectada = true
		case "client.connected":
			reconecto = true
			e.desconectada = false
		}
		return reconecto, true
	}
	p, es := m["print"].(objeto)
	if !es {
		return false, true // p. ej. la respuesta a la luz
	}
	e.leido, e.desconectada = ahora, false
	texto(p["gcode_state"], &e.crudo)
	texto(p["subtask_name"], &e.tarea)
	texto(p["task_id"], &e.tareaID)
	decimal(p["mc_percent"], 0, 100, &e.avance)
	entero(p["layer_num"], &e.capa)
	entero(p["total_layer_num"], &e.capas)
	var min *int
	if entero(p["mc_remaining_time"], &min); min != nil && *min <= 60*24*60 {
		s := *min * 60
		e.restante, e.termina = &s, ahora.Add(time.Duration(s)*time.Second).UTC().Truncate(time.Second)
	}
	for i, k := range []string{"nozzle_temper", "nozzle_target_temper", "bed_temper", "bed_target_temper"} {
		decimal(p[k], -50, 500, &e.temp[i])
	}
	for _, l := range lista(p["lights_report"]) {
		if l["node"] == "chamber_light" {
			if s, es := l["mode"].(string); es {
				si := s != "off"
				e.luz = &si
			}
		}
	}
	if x := numero(p["print_error"]); x != nil && *x >= 0 && *x <= math.MaxUint32 {
		e.errorImpresor = int64(*x)
	}
	if _, hay := p["hms"]; hay {
		e.avisos = nil
		for _, h := range lista(p["hms"]) {
			a, c := numero(h["attr"]), numero(h["code"])
			if a != nil && c != nil && *a >= 0 && *c >= 0 && *a <= math.MaxUint32 && *c <= math.MaxUint32 {
				x, y := uint32(*a), uint32(*c)
				e.avisos = append(e.avisos, fmt.Sprintf("Aviso HMS_%04X_%04X_%04X_%04X", x>>16, x&0xffff, y>>16, y&0xffff))
			}
		}
	}
	if a, es := p["ams"].(objeto); es {
		e.aplicarAMS(a)
	}
	return false, true
}

func (e *estado) aplicarAMS(a objeto) {
	var n *int
	if entero(a["tray_now"], &n); n != nil {
		e.activa = *n
	}
	for _, u := range lista(a["ams"]) {
		i := indice(u["id"])
		if i < 0 {
			continue
		}
		var h *int
		if entero(u["humidity"], &h); h != nil {
			e.humedad[i] = *h
		}
		if e.ams[i] == nil {
			e.ams[i] = map[int]bandeja{}
		}
		for _, t := range lista(u["tray"]) {
			j := indice(t["id"])
			if j < 0 {
				continue
			}
			if tipo, hay := t["tray_type"]; tipo == "" || !hay && sinNada(t) { // vacía: la nube manda solo su número
				delete(e.ams[i], j)
				continue
			}
			b := e.ams[i][j]
			texto(t["tray_type"], &b.material)
			var c string
			if texto(t["tray_color"], &c); len(c) >= 6 { // RRGGBBAA
				if _, err := strconv.ParseUint(c[:6], 16, 32); err == nil {
					b.color = "#" + strings.ToLower(c[:6])
				}
			}
			e.ams[i][j] = b
		}
	}
}

func sinNada(t objeto) bool {
	for k := range t {
		if k != "id" && k != "state" {
			return false
		}
	}
	return true
}

func (e *estado) datos(ahora time.Time) lectura.DatosBambu {
	d := lectura.DatosBambu{EnLinea: !e.desconectada && !e.leido.IsZero() && ahora.Sub(e.leido) < callada, Estado: "desconocido", AMS: []lectura.Bandeja{}, Errores: []string{},
		Avance: e.avance, Capa: e.capa, Capas: e.capas, Luz: e.luz, Boquilla: temperatura(e.temp[0], e.temp[1]), Cama: temperatura(e.temp[2], e.temp[3])}
	if n, hay := estados[strings.ToUpper(e.crudo)]; hay {
		d.Estado = n
	}
	if !e.leido.IsZero() {
		t := e.leido.UTC()
		d.Leido = &t
	}
	if e.restante != nil && slices.Contains([]string{"PREPARE", "RUNNING", "PAUSE"}, strings.ToUpper(e.crudo)) {
		t := e.termina
		d.RestanteS, d.Termina = e.restante, &t
	}
	if e.tarea != "" {
		t := e.tarea
		d.Tarea = &t
	}
	d.Portada = e.conPortada()
	for _, i := range slices.Sorted(maps.Keys(e.ams)) {
		for _, j := range slices.Sorted(maps.Keys(e.ams[i])) {
			b := e.ams[i][j]
			if b.material == "" {
				continue
			}
			d.AMS = append(d.AMS, lectura.Bandeja{Bandeja: 4*i + j + 1, Material: b.material, Color: b.color, Activa: e.activa == 4*i+j})
		}
	}
	for _, i := range slices.Sorted(maps.Keys(e.humedad)) { // con varios AMS se muestra el primero
		h := e.humedad[i]
		d.HumedadAMS = &h
		break
	}
	if e.errorImpresor != 0 {
		d.Errores = append(d.Errores, fmt.Sprintf("Error %04X-%04X", e.errorImpresor>>16, e.errorImpresor&0xffff))
	}
	for _, a := range e.avisos {
		if !slices.Contains(d.Errores, a) && len(d.Errores) < maxErrores {
			d.Errores = append(d.Errores, a)
		}
	}
	return d
}

// conPortada: lo impreso desde la nube tiene número de tarea; lo local trae 0.
func (e *estado) conPortada() bool { return e.tareaID != "" && e.tareaID != "0" }

func temperatura(actual, objetivo *float64) *lectura.Temperatura {
	if actual == nil || objetivo == nil {
		return nil
	}
	return &lectura.Temperatura{Actual: *actual, Objetivo: *objetivo}
}

func lista(v any) (r []objeto) {
	l, _ := v.([]any)
	for _, x := range l {
		if o, es := x.(objeto); es {
			r = append(r, o)
		}
	}
	return r
}

// numero lee lo que unas veces llega como número y otras como texto.
func numero(v any) *float64 {
	switch t := v.(type) {
	case float64:
		return &t
	case string:
		if x, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil && !math.IsNaN(x) {
			return &x
		}
	}
	return nil
}

func decimal(v any, min, max float64, a **float64) {
	if x := numero(v); x != nil && *x >= min && *x <= max {
		*a = x
	}
}

func entero(v any, a **int) {
	if x := numero(v); x != nil && *x >= 0 && *x <= 1e6 {
		n := int(*x)
		*a = &n
	}
}

func indice(v any) int {
	var n *int
	if entero(v, &n); n == nil || *n >= maxPiezas {
		return -1
	}
	return *n
}

func texto(v any, a *string) {
	var s string
	switch t := v.(type) {
	case string:
		s = t
	case float64:
		s = strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return
	}
	r := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '�' {
			return -1
		}
		return r
	}, s))
	*a = string(r[:min(len(r), 120)])
}
