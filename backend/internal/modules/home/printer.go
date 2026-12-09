package home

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

	"tonatiuh/backend/internal/reading"
)

// Impresora por IPP (RFC 8011): una sola petición, Get-Printer-Attributes. No imprime ni cambia nada.
type Printer struct {
	URL string // http://<ip>:631/ipp/print
	IP  string
	H   *http.Client
}

var requests = []string{"printer-state", "marker-names", "marker-colors", "marker-levels", "printer-firmware-string-version", "printer-make-and-model"}

var colors = map[string]string{"black": "negro", "cyan": "cian", "magenta": "magenta", "yellow": "amarillo", "#000000": "negro", "#00ffff": "cian", "#ff00ff": "magenta", "#ffff00": "amarillo",
	"pgk": "negro", "k": "negro", "c": "cian", "m": "magenta", "y": "amarillo", "bk": "negro"}

// Leer estado y tintas.
func (i Printer) Read(ctx context.Context, _ reading.Orders) (any, error) {
	p, err := http.NewRequestWithContext(ctx, http.MethodPost, i.URL, bytes.NewReader(ippRequest(i.URL)))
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
	a, err := readIPP(d)
	if err != nil {
		return nil, err
	}
	return i.build(a), nil
}

func ippRequest(url string) []byte {
	b := []byte{1, 1, 0, 0x0B, 0, 0, 0, 1, 1} // versión 1.1, Get-Printer-Attributes, petición 1, atributos de operación
	at := func(typ byte, name, value string) {
		b = append(b, typ)
		b = binary.BigEndian.AppendUint16(b, uint16(len(name)))
		b = append(b, name...)
		b = binary.BigEndian.AppendUint16(b, uint16(len(value)))
		b = append(b, value...)
	}
	at(0x47, "attributes-charset", "utf-8")
	at(0x48, "attributes-natural-language", "en")
	at(0x45, "printer-uri", "ipp"+strings.TrimPrefix(url, "http"))
	for n, x := range requests {
		name := ""
		if n == 0 {
			name = "requested-attributes"
		}
		at(0x44, name, x)
	}
	return append(b, 3)
}

type ippValue struct {
	num  int
	text string
}

func readIPP(d []byte) (map[string][]ippValue, error) {
	bad := errors.New("impresora: respuesta ilegible")
	if len(d) < 9 || binary.BigEndian.Uint16(d[2:]) > 0x00ff { // 0x0000–0x00ff: bien
		return nil, bad
	}
	r, name := map[string][]ippValue{}, ""
	d = d[8:]
	take := func() ([]byte, bool) {
		if len(d) < 2 || len(d) < 2+int(binary.BigEndian.Uint16(d)) {
			return nil, false
		}
		n := int(binary.BigEndian.Uint16(d))
		x := d[2 : 2+n]
		d = d[2+n:]
		return x, true
	}
	for len(d) > 0 {
		typ := d[0]
		d = d[1:]
		if typ == 3 {
			return r, nil
		}
		if typ < 0x10 { // empieza otro grupo
			continue
		}
		k, ok1 := take()
		v, ok2 := take()
		if !ok1 || !ok2 {
			return nil, bad
		}
		if len(k) > 0 {
			name = string(k)
		}
		x := ippValue{text: string(v), num: -1}
		if (typ == 0x21 || typ == 0x23) && len(v) == 4 { // entero o enumeración
			x.num = int(int32(binary.BigEndian.Uint32(v)))
		}
		r[name] = append(r[name], x)
	}
	return nil, bad
}

func (i Printer) build(a map[string][]ippValue) reading.PrinterData {
	d := reading.PrinterData{IP: i.IP, State: "desconocido", Inks: []reading.Ink{}}
	if s := a["printer-state"]; len(s) > 0 {
		if t := map[int]string{3: "lista", 4: "imprimiendo", 5: "detenida"}[s[0].num]; t != "" {
			d.State = t
		}
	}
	one := func(k string) string {
		if l := a[k]; len(l) == 1 {
			return reading.FromDevice(l[0].text)
		}
		return ""
	}
	if v := (reading.Version{IP: i.IP, Version: one("printer-firmware-string-version"), Model: one("printer-make-and-model"), Source: reading.ByIPP, Read: time.Now().UTC()}); !v.Empty() {
		d.Versions = []reading.Version{v}
	}
	for n, x := range a["marker-levels"] {
		t := reading.Ink{Color: fmt.Sprintf("tinta %d", n+1)}
		for _, k := range []string{"marker-colors", "marker-names"} {
			if l := a[k]; n < len(l) {
				if c := color(l[n].text); c != "" {
					t.Color = c
					break
				}
			}
		}
		if x.num >= 0 && x.num <= 100 {
			p := x.num
			t.Percentage = &p
		}
		d.Inks = append(d.Inks, t)
	}
	return d
}

func color(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	if c := colors[t]; c != "" {
		return c
	}
	for _, in := range []string{"black", "cyan", "magenta", "yellow"} {
		if strings.Contains(t, in) {
			return colors[in]
		}
	}
	return ""
}
