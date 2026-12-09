package home

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
)

// Topes de agentes.yaml.
const (
	maxBytesAgent = 16 << 10
	minAgent      = 30 * time.Second
	disksAgent    = 16
	servAgent     = 32
	hourAgent     = 10 * time.Minute
)

// TemaAgentes: el de todos; cada uno publica en el suyo.
const AgentsTopic = "tonatiuh/agente/+/estado"

var agentTopic = regexp.MustCompile(`^tonatiuh/agente/(agente-[0-9a-f]{32})/estado$`)

// Agentes recibe por MQTT lo que publican los agentes. Solo se suscribe y lee: a un agente no se le manda nada.
type Agents struct {
	MQTT mqtt.Options
	Now  func() time.Time
}

// Correr hasta que se corte. Entrega lo último de cada agente conocido; sin noticias, cada minuto lo mismo (así se sabe que se escucha).
func (a Agents) Run(ctx context.Context, orders func() reading.Orders, deliver func(any, error)) error {
	x, err := mqtt.Connect(ctx, a.MQTT)
	if err != nil {
		return err
	}
	defer x.Close()
	if err := x.Subscribe(AgentsTopic); err != nil {
		return err
	}
	var mu sync.Mutex
	last, taken, dropped := map[string]reading.AgentData{}, map[string]time.Time{}, map[string]int{}
	snapshot := func() []reading.AgentData {
		r := []reading.AgentData{}
		for _, or := range orders().Agents {
			d := last[or.User]
			if or.Pending || d.Read.Before(or.Since) { // llegó antes del acuse de la credencial vigente: del revocado
				d = reading.AgentData{}
			}
			d.User, d.Device, d.Dropped = or.User, or.Device, dropped[or.User]
			r = append(r, d)
		}
		slices.SortFunc(r, func(p, q reading.AgentData) int { return strings.Compare(p.User, q.User) })
		return r
	}
	end := make(chan struct{})
	defer close(end)
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-end:
				return
			case <-t.C:
				mu.Lock()
				deliver(snapshot(), nil)
				mu.Unlock()
			}
		}
	}()
	return x.ReadWithBrand(func(topic string, d []byte, retained bool) {
		m := agentTopic.FindStringSubmatch(topic)
		ords := orders().Agents
		i := slices.IndexFunc(ords, func(or reading.OrderAgent) bool { return m != nil && or.User == m[1] })
		if i < 0 {
			return // de nadie (o revocado): ni se cuenta
		}
		u, now := m[1], a.Now()
		mu.Lock()
		defer mu.Unlock()
		// pendiente: mosquitto aún no aplica la credencial vigente; lo que llegue puede ser del revocado (o su retenido sin marca)
		if ords[i].Pending || retained || len(d) > maxBytesAgent || now.Sub(taken[u]) < minAgent { // retenido: un estado viejo (agentes.yaml: retener false)
			dropped[u]++
		} else if r, err := readAgent(d, now); err != nil {
			dropped[u]++
		} else {
			last[u], taken[u] = r, now
		}
		deliver(snapshot(), nil)
	})
}

// leerAgente: lo de agentes.yaml (v 1); lo demás se ignora, lo fuera de rango no se sabe.
func readAgent(d []byte, now time.Time) (reading.AgentData, error) {
	var x struct {
		V     int    `json:"v"`
		Sent  string `json:"enviado"`
		Cpu   any    `json:"cpu"`
		Ram   any    `json:"ram"`
		OnH   any    `json:"encendido_h"`
		Disks []struct {
			Name string `json:"nombre"`
			Pct  any    `json:"pct"`
		} `json:"discos"`
		Services []struct {
			Name   string `json:"nombre"`
			Active bool   `json:"activo"`
		} `json:"servicios"`
		Os *struct {
			Name, Version string
		} `json:"so"`
		Patches *struct {
			Pending  *int   `json:"pendientes"`
			Reviewed string `json:"revisado"`
		} `json:"parches"`
	}
	r := reading.AgentData{Read: now.UTC()}
	if json.Unmarshal(d, &x) != nil || x.V != 1 {
		return r, errors.New("ilegible")
	}
	if _, is := x.Cpu.(string); is {
		return r, errors.New("ilegible")
	}
	r.CPU, r.RAM, r.OnH = numberOf(x.Cpu, 0, 100), numberOf(x.Ram, 0, 100), numberOf(x.OnH, 0, 1e6)
	if t, err := time.Parse(time.RFC3339, x.Sent); err == nil && (t.Sub(now) > hourAgent || now.Sub(t) > hourAgent) {
		r.ClockSuspect = true
	}
	for _, k := range x.Disks[:min(len(x.Disks), disksAgent)] {
		if n := reading.FromDevice(k.Name); n != "" {
			r.Disks = append(r.Disks, reading.Disk{Name: n, Pct: numberOf(k.Pct, 0, 100)})
		}
	}
	for _, s := range x.Services[:min(len(x.Services), servAgent)] {
		if n := reading.FromDevice(s.Name); n != "" {
			r.Services = append(r.Services, reading.AgentService{Name: n, Active: s.Active})
		}
	}
	if x.Os != nil {
		r.OS = reading.FromDevice(strings.TrimSpace(x.Os.Name + " " + x.Os.Version))
	}
	if p := x.Patches; p != nil {
		if p.Pending != nil && *p.Pending >= 0 && *p.Pending < 100000 {
			r.Patches = p.Pending
		}
		if t, err := time.Parse(time.RFC3339, p.Reviewed); err == nil {
			t = t.UTC()
			r.ReviewedPatches = &t
		}
	}
	return r, nil
}
