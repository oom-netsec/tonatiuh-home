// Package casa lee lo que no es red: computadora, impresora, salud del host y cámaras.
package home

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
)

// Computadora recibe por MQTT el estado que publica la PC. El anuncio de Home Assistant se ignora; la PC no cambia nada.
type Computer struct {
	MQTT   mqtt.Options
	Topic  string            // p. ej. pc/estado
	MAC    string            // del equipo en el inventario: renombrarlo no rompe nada
	Fields map[string]string // dato (cpu, ram, disco, encendidoH, ssh) → clave en su JSON, si no es la de siempre
	Every  time.Duration     // a lo más una entrega en este tiempo
	Now    func() time.Time
}

// Correr hasta que se corte.
func (c Computer) Run(ctx context.Context, _ func() reading.Orders, deliver func(any, error)) error {
	x, err := mqtt.Connect(ctx, c.MQTT)
	if err != nil {
		return err
	}
	defer x.Close()
	if err := x.Subscribe(c.Topic); err != nil {
		return err
	}
	var mu sync.Mutex
	var last time.Time
	end := make(chan struct{})
	defer close(end)
	go func() { // conectado y sin noticias de la PC: eso también se dice
		t := time.NewTicker(2 * c.Every)
		defer t.Stop()
		for {
			select {
			case <-end:
				return
			case <-t.C:
				mu.Lock()
				if c.Now().Sub(last) >= 2*c.Every {
					deliver(reading.PCData{MAC: c.MAC}, nil)
				}
				mu.Unlock()
			}
		}
	}()
	return x.Read(func(topic string, d []byte) {
		mu.Lock()
		defer mu.Unlock()
		if topic != c.Topic || c.Now().Sub(last) < c.Every {
			return
		}
		r, err := c.read(d) // ilegible también es noticia: está viva y habla
		last = c.Now()
		deliver(r, err)
	})
}

func (c Computer) read(d []byte) (reading.PCData, error) {
	r := reading.PCData{MAC: c.MAC, Read: c.Now().UTC()}
	var m map[string]any
	if json.Unmarshal(d, &m) != nil || len(m) == 0 {
		return r, errors.New("estado ilegible")
	}
	field := func(datum, always string) any {
		if k := c.Fields[datum]; k != "" {
			return m[k]
		}
		return m[always]
	}
	r.CPU, r.RAM, r.OnH = numberOf(field("cpu", "cpu"), 0, 100), numberOf(field("ram", "ram"), 0, 100), numberOf(field("uptimeH", "uptime_h"), 0, 1e6)
	r.Disk = numberOf(field("disk", "disk_c"), 0, 100)
	for _, d := range []struct{ keyName, name string }{{keyName: "disk_c", name: "C:"}, {keyName: "disk_e", name: "E:"}} {
		if v, there := m[d.keyName]; there {
			x := reading.Disk{Name: d.name, Pct: numberOf(v, 0, 100)}
			r.Disks = append(r.Disks, x)
			if d.name == "C:" {
				r.Disk = x.Pct
			}
		}
	}
	if v := field("ssh", "sshd"); v != nil {
		b := false
		switch t := v.(type) {
		case bool:
			b = t
		case string:
			s := strings.ToLower(t)
			b = s == "on" || s == "running" || s == "true" || s == "active"
		case float64:
			b = t != 0
		}
		r.SSH = &b
	}
	return r, nil
}

func numberOf(v any, min, max float64) *float64 {
	var n float64
	switch t := v.(type) {
	case float64:
		n = t
	case string:
		x, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return nil
		}
		n = x
	default:
		return nil
	}
	if math.IsNaN(n) || n < min || n > max {
		return nil
	}
	return &n
}
