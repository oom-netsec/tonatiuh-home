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

	"tonatiuh/backend/internal/reading"
)

const (
	quiet     = 5 * time.Minute // sin mensajes: está apagada o sin red
	maxErrors = 20
	maxPieces = 8 // AMS y bandejas que se recuerdan
)

var states = map[string]string{"IDLE": "en espera", "PREPARE": "preparando", "SLICING": "laminando", "INIT": "iniciando", "RUNNING": "imprimiendo", "PAUSE": "en pausa", "FINISH": "terminada", "FAILED": "falló"}

type tray struct{ material, color string }

// estado acumulado: los mensajes traen solo lo que cambió.
type state struct {
	wasRead       time.Time
	disconnected  bool // lo dijo la nube
	raw, task     string
	taskID        string
	progress      *float64
	layer, layers *int
	remaining     *int // segundos, contados desde termina
	ends          time.Time
	temp          [4]*float64 // boquilla, su objetivo, cama, su objetivo
	light         *bool
	humidity      map[int]int
	ams           map[int]map[int]tray
	active        int
	printerError  int64
	notices       []string
}

func newState() *state {
	return &state{humidity: map[int]int{}, ams: map[int]map[int]tray{}, active: -1}
}

type object = map[string]any

// aplicar un mensaje. Un campo con forma rara se ignora; los demás valen. reconecto: la impresora volvió a la nube.
func (e *state) apply(d []byte, now time.Time) (reconnected, ok bool) {
	var m object
	if json.Unmarshal(d, &m) != nil {
		return false, false
	}
	if ev, is := m["event"].(object); is {
		switch ev["event"] {
		case "client.disconnected":
			e.disconnected = true
		case "client.connected":
			reconnected = true
			e.disconnected = false
		}
		return reconnected, true
	}
	p, is := m["print"].(object)
	if !is {
		return false, true // p. ej. la respuesta a la luz
	}
	e.wasRead, e.disconnected = now, false
	text(p["gcode_state"], &e.raw)
	text(p["subtask_name"], &e.task)
	text(p["task_id"], &e.taskID)
	decimal(p["mc_percent"], 0, 100, &e.progress)
	integer(p["layer_num"], &e.layer)
	integer(p["total_layer_num"], &e.layers)
	var min *int
	if integer(p["mc_remaining_time"], &min); min != nil && *min <= 60*24*60 {
		s := *min * 60
		e.remaining, e.ends = &s, now.Add(time.Duration(s)*time.Second).UTC().Truncate(time.Second)
	}
	for i, k := range []string{"nozzle_temper", "nozzle_target_temper", "bed_temper", "bed_target_temper"} {
		decimal(p[k], -50, 500, &e.temp[i])
	}
	for _, l := range list(p["lights_report"]) {
		if l["node"] == "chamber_light" {
			if s, is := l["mode"].(string); is {
				yes := s != "off"
				e.light = &yes
			}
		}
	}
	if x := number(p["print_error"]); x != nil && *x >= 0 && *x <= math.MaxUint32 {
		e.printerError = int64(*x)
	}
	if _, there := p["hms"]; there {
		e.notices = nil
		for _, h := range list(p["hms"]) {
			a, c := number(h["attr"]), number(h["code"])
			if a != nil && c != nil && *a >= 0 && *c >= 0 && *a <= math.MaxUint32 && *c <= math.MaxUint32 {
				x, and := uint32(*a), uint32(*c)
				e.notices = append(e.notices, fmt.Sprintf("Aviso HMS_%04X_%04X_%04X_%04X", x>>16, x&0xffff, and>>16, and&0xffff))
			}
		}
	}
	if a, is := p["ams"].(object); is {
		e.applyAMS(a)
	}
	return false, true
}

func (e *state) applyAMS(a object) {
	var n *int
	if integer(a["tray_now"], &n); n != nil {
		e.active = *n
	}
	for _, u := range list(a["ams"]) {
		i := index(u["id"])
		if i < 0 {
			continue
		}
		var h *int
		if integer(u["humidity"], &h); h != nil {
			e.humidity[i] = *h
		}
		if e.ams[i] == nil {
			e.ams[i] = map[int]tray{}
		}
		for _, t := range list(u["tray"]) {
			j := index(t["id"])
			if j < 0 {
				continue
			}
			if typ, there := t["tray_type"]; typ == "" || !there && noNothing(t) { // vacía: la nube manda solo su número
				delete(e.ams[i], j)
				continue
			}
			b := e.ams[i][j]
			text(t["tray_type"], &b.material)
			var c string
			if text(t["tray_color"], &c); len(c) >= 6 { // RRGGBBAA
				if _, err := strconv.ParseUint(c[:6], 16, 32); err == nil {
					b.color = "#" + strings.ToLower(c[:6])
				}
			}
			e.ams[i][j] = b
		}
	}
}

func noNothing(t object) bool {
	for k := range t {
		if k != "id" && k != "state" {
			return false
		}
	}
	return true
}

func (e *state) data(now time.Time) reading.BambuData {
	d := reading.BambuData{Online: !e.disconnected && !e.wasRead.IsZero() && now.Sub(e.wasRead) < quiet, State: "desconocido", AMS: []reading.Tray{}, Errors: []string{},
		Progress: e.progress, Layer: e.layer, Layers: e.layers, Light: e.light, Nozzle: temperature(e.temp[0], e.temp[1]), Bed: temperature(e.temp[2], e.temp[3])}
	if n, there := states[strings.ToUpper(e.raw)]; there {
		d.State = n
	}
	if !e.wasRead.IsZero() {
		t := e.wasRead.UTC()
		d.Read = &t
	}
	if e.remaining != nil && slices.Contains([]string{"PREPARE", "RUNNING", "PAUSE"}, strings.ToUpper(e.raw)) {
		t := e.ends
		d.RemainingS, d.Ends = e.remaining, &t
	}
	if e.task != "" {
		t := e.task
		d.Task = &t
	}
	d.Cover = e.withCover()
	for _, i := range slices.Sorted(maps.Keys(e.ams)) {
		for _, j := range slices.Sorted(maps.Keys(e.ams[i])) {
			b := e.ams[i][j]
			if b.material == "" {
				continue
			}
			d.AMS = append(d.AMS, reading.Tray{Tray: 4*i + j + 1, Material: b.material, Color: b.color, Active: e.active == 4*i+j})
		}
	}
	for _, i := range slices.Sorted(maps.Keys(e.humidity)) { // con varios AMS se muestra el primero
		h := e.humidity[i]
		d.AMSHumidity = &h
		break
	}
	if e.printerError != 0 {
		d.Errors = append(d.Errors, fmt.Sprintf("Error %04X-%04X", e.printerError>>16, e.printerError&0xffff))
	}
	for _, a := range e.notices {
		if !slices.Contains(d.Errors, a) && len(d.Errors) < maxErrors {
			d.Errors = append(d.Errors, a)
		}
	}
	return d
}

// conPortada: lo impreso desde la nube tiene número de tarea; lo local trae 0.
func (e *state) withCover() bool { return e.taskID != "" && e.taskID != "0" }

func temperature(current, target *float64) *reading.Temperature {
	if current == nil || target == nil {
		return nil
	}
	return &reading.Temperature{Current: *current, Target: *target}
}

func list(v any) (r []object) {
	l, _ := v.([]any)
	for _, x := range l {
		if or, is := x.(object); is {
			r = append(r, or)
		}
	}
	return r
}

// numero lee lo que unas veces llega como número y otras como texto.
func number(v any) *float64 {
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
	if x := number(v); x != nil && *x >= min && *x <= max {
		*a = x
	}
}

func integer(v any, a **int) {
	if x := number(v); x != nil && *x >= 0 && *x <= 1e6 {
		n := int(*x)
		*a = &n
	}
}

func index(v any) int {
	var n *int
	if integer(v, &n); n == nil || *n >= maxPieces {
		return -1
	}
	return *n
}

func text(v any, a *string) {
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
