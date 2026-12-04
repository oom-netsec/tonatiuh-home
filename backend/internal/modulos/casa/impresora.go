package casa

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tonatiuh/backend/internal/lectura"
)

// Impresora por IPP (RFC 8011): una sola petición, Get-Printer-Attributes. No imprime ni cambia nada.
type Impresora struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

var pedidos = []string{"printer-state", "marker-names", "marker-colors", "marker-levels", "printer-firmware-string-version", "printer-make-and-model"}

var colores = map[string]string{"black": "negro", "cyan": "cian", "magenta": "magenta", "yellow": "amarillo", "#000000": "negro", "#00ffff": "cian", "#ff00ff": "magenta", "#ffff00": "amarillo",
	"pgk": "negro", "k": "negro", "c": "cian", "m": "magenta", "y": "amarillo", "bk": "negro"}

// Leer estado y tintas.
func (i Impresora) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	p, err := http.NewRequestWithContext(ctx, http.MethodPost, i.URL, bytes.NewReader(peticionIPP(i.URL)))
	if err != nil {
		return nil, err
	}
	p.Header.Set("Content-Type", "application/ipp")
	r, err := i.H.Do(p)
	if err != nil {
		return nil, fmt.Errorf("impresora: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("impresora: respondió %d", r.StatusCode)
	}
	d, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		return nil, fmt.Errorf("impresora: %w", err)
	}
	a, err := leerIPP(d)
	if err != nil {
		return nil, err
	}
	return i.armar(a), nil
}

func peticionIPP(url string) []byte {
	b := []byte{1, 1, 0, 0x0B, 0, 0, 0, 1, 1} // versión 1.1, Get-Printer-Attributes, petición 1, atributos de operación
	at := func(tipo byte, nombre, valor string) {
		b = append(b, tipo)
		b = binary.BigEndian.AppendUint16(b, uint16(len(nombre)))
		b = append(b, nombre...)
		b = binary.BigEndian.AppendUint16(b, uint16(len(valor)))
		b = append(b, valor...)
	}
	at(0x47, "attributes-charset", "utf-8")
	at(0x48, "attributes-natural-language", "en")
	at(0x45, "printer-uri", "ipp"+strings.TrimPrefix(url, "http"))
	for n, x := range pedidos {
		nombre := ""
		if n == 0 {
			nombre = "requested-attributes"
		}
		at(0x44, nombre, x)
	}
	return append(b, 3)
}

type valorIPP struct {
	num   int
	texto string
}

func leerIPP(d []byte) (map[string][]valorIPP, error) {
	mal := errors.New("impresora: respuesta ilegible")
	if len(d) < 9 || binary.BigEndian.Uint16(d[2:]) > 0x00ff { // 0x0000–0x00ff: bien
		return nil, mal
	}
	r, nombre := map[string][]valorIPP{}, ""
	d = d[8:]
	tomar := func() ([]byte, bool) {
		if len(d) < 2 || len(d) < 2+int(binary.BigEndian.Uint16(d)) {
			return nil, false
		}
		n := int(binary.BigEndian.Uint16(d))
		x := d[2 : 2+n]
		d = d[2+n:]
		return x, true
	}
	for len(d) > 0 {
		tipo := d[0]
		d = d[1:]
		if tipo == 3 {
			return r, nil
		}
		if tipo < 0x10 { // empieza otro grupo
			continue
		}
		k, ok1 := tomar()
		v, ok2 := tomar()
		if !ok1 || !ok2 {
			return nil, mal
		}
		if len(k) > 0 {
			nombre = string(k)
		}
		x := valorIPP{texto: string(v), num: -1}
		if (tipo == 0x21 || tipo == 0x23) && len(v) == 4 { // entero o enumeración
			x.num = int(int32(binary.BigEndian.Uint32(v)))
		}
		r[nombre] = append(r[nombre], x)
	}
	return nil, mal
}

func (i Impresora) armar(a map[string][]valorIPP) lectura.DatosImpresora {
	d := lectura.DatosImpresora{IP: i.IP, Estado: "desconocido", Tintas: []lectura.Tinta{}}
	if s := a["printer-state"]; len(s) > 0 {
		if t := map[int]string{3: "lista", 4: "imprimiendo", 5: "detenida"}[s[0].num]; t != "" {
			d.Estado = t
		}
	}
	uno := func(k string) string {
		if l := a[k]; len(l) == 1 {
			return lectura.DeEquipo(l[0].texto)
		}
		return ""
	}
	if v := (lectura.Version{IP: i.IP, Version: uno("printer-firmware-string-version"), Modelo: uno("printer-make-and-model"), Fuente: lectura.PorIPP, Leido: time.Now().UTC()}); !v.Vacia() {
		d.Versiones = []lectura.Version{v}
	}
	for n, x := range a["marker-levels"] {
		t := lectura.Tinta{Color: fmt.Sprintf("tinta %d", n+1)}
		for _, k := range []string{"marker-colors", "marker-names"} {
			if l := a[k]; n < len(l) {
				if c := color(l[n].texto); c != "" {
					t.Color = c
					break
				}
			}
		}
		if x.num >= 0 && x.num <= 100 {
			p := x.num
			t.Porcentaje = &p
		}
		d.Tintas = append(d.Tintas, t)
	}
	return d
}

func color(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if c := colores[t]; c != "" {
		return c
	}
	for _, en := range []string{"black", "cyan", "magenta", "yellow"} {
		if strings.Contains(t, en) {
			return colores[en]
		}
	}
	return ""
}
