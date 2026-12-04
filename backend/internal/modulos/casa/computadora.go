// Package casa lee lo que no es red: computadora, impresora, GitHub, salud de la Pi y cámaras.
package casa

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/mqtt"
)

// Computadora recibe por MQTT el estado que publica la PC. El anuncio de Home Assistant se ignora; la PC no cambia nada.
type Computadora struct {
	MQTT   mqtt.Opciones
	Tema   string            // laptop-1/windows/estado
	MAC    string            // del equipo en el inventario: renombrarlo no rompe nada
	Campos map[string]string // dato (cpu, ram, disco, encendidoH, ssh) → clave en su JSON, si no es la de siempre
	Cada   time.Duration     // a lo más una entrega en este tiempo
	Ahora  func() time.Time
}

// Correr hasta que se corte.
func (c Computadora) Correr(ctx context.Context, _ func() lectura.Ordenes, entregar func(any, error)) error {
	x, err := mqtt.Conectar(ctx, c.MQTT)
	if err != nil {
		return err
	}
	defer x.Cerrar()
	if err := x.Suscribir(c.Tema); err != nil {
		return err
	}
	var mu sync.Mutex
	var ultima time.Time
	fin := make(chan struct{})
	defer close(fin)
	go func() { // conectado y sin noticias de la PC: eso también se dice
		t := time.NewTicker(2 * c.Cada)
		defer t.Stop()
		for {
			select {
			case <-fin:
				return
			case <-t.C:
				mu.Lock()
				if c.Ahora().Sub(ultima) >= 2*c.Cada {
					entregar(lectura.DatosPC{MAC: c.MAC}, nil)
				}
				mu.Unlock()
			}
		}
	}()
	return x.Leer(func(tema string, d []byte) {
		mu.Lock()
		defer mu.Unlock()
		if tema != c.Tema || c.Ahora().Sub(ultima) < c.Cada {
			return
		}
		r, err := c.leer(d) // ilegible también es noticia: está viva y habla
		ultima = c.Ahora()
		entregar(r, err)
	})
}

func (c Computadora) leer(d []byte) (lectura.DatosPC, error) {
	r := lectura.DatosPC{MAC: c.MAC, Leido: c.Ahora().UTC()}
	var m map[string]any
	if json.Unmarshal(d, &m) != nil || len(m) == 0 {
		return r, errors.New("estado ilegible")
	}
	campo := func(dato, siempre string) any {
		if k := c.Campos[dato]; k != "" {
			return m[k]
		}
		return m[siempre]
	}
	r.CPU, r.RAM, r.EncendidoH = numeroDe(campo("cpu", "cpu"), 0, 100), numeroDe(campo("ram", "ram"), 0, 100), numeroDe(campo("encendidoH", "encendido_h"), 0, 1e6)
	r.Disco = numeroDe(campo("disco", "disco_c"), 0, 100)
	for _, d := range []struct{ clave, nombre string }{{"disco_c", "C:"}, {"disco_e", "E:"}} {
		if v, hay := m[d.clave]; hay {
			x := lectura.Disco{Nombre: d.nombre, Pct: numeroDe(v, 0, 100)}
			r.Discos = append(r.Discos, x)
			if d.nombre == "C:" {
				r.Disco = x.Pct
			}
		}
	}
	if v := campo("ssh", "sshd"); v != nil {
		b := false
		switch t := v.(type) {
		case bool:
			b = t
		case string:
			s := strings.ToLower(t)
			b = s == "on" || s == "running" || s == "true" || s == "activo"
		case float64:
			b = t != 0
		}
		r.SSH = &b
	}
	return r, nil
}

func numeroDe(v any, min, max float64) *float64 {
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
