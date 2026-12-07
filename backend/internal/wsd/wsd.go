// Package wsd pregunta en la LAN qué cámaras ONVIF hay (WS-Discovery): un Probe NetworkVideoTransmitter, espera unos segundos y
// anota lo que contesta desde la red de la casa. Solo propone: no da de alta nada ni le escribe a ninguna cámara. Corre en la red de
// el servidor (recolector -wsd), donde el multicast sale y las respuestas llegan a un puerto fijo; el recolector lee el archivo.
package wsd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Archivo que se escribe en la carpeta, y el que pide una pregunta.
const (
	Archivo = "wsd.json"
	Pedir   = "pedir"
	maxCam  = 64
)

// Multicast de WS-Discovery.
var Multicast = netip.MustParseAddrPort("239.255.255.250:3702")

// Camara que contestó.
type Camara struct {
	IP       string    `json:"ip"`
	Puerto   int       `json:"puerto"`
	Nombre   string    `json:"nombre"`
	Hardware string    `json:"hardware"`
	Visto    time.Time `json:"visto"`
}

// Resultado de una pregunta. Preguntado: cuándo salió el Probe (aunque nadie conteste).
type Resultado struct {
	Preguntado time.Time `json:"preguntado"`
	Camaras    []Camara  `json:"camaras"`
}

// Opciones de una pregunta.
type Opciones struct {
	LAN     []netip.Prefix   // solo cuenta lo que contesta desde aquí
	Puerto  int              // de donde sale el Probe y adonde llegan las respuestas (fijo, para el cortafuegos); 0 = cualquiera
	Destino []netip.AddrPort // nulo = el multicast; en pruebas, cámaras de mentira
	Espera  time.Duration    // 0 = 3 s
}

// Preguntar una vez. Un error es de red (no se pudo enlazar ni mandar): entonces no hay resultado.
func Preguntar(ctx context.Context, o Opciones) (Resultado, error) {
	if len(o.LAN) == 0 {
		return Resultado{}, errors.New("falta la red de la casa")
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: o.Puerto})
	if err != nil {
		return Resultado{}, err
	}
	defer c.Close()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	probe := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl"><s:Header><a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action><a:MessageID>urn:uuid:` +
		hex.EncodeToString(id) + `</a:MessageID><a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To></s:Header><s:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></s:Body></s:Envelope>`
	destinos := o.Destino
	if destinos == nil {
		destinos = []netip.AddrPort{Multicast}
	}
	for _, d := range destinos {
		if _, err := c.WriteToUDPAddrPort([]byte(probe), d); err != nil {
			return Resultado{}, err
		}
	}
	r := Resultado{Preguntado: time.Now().UTC(), Camaras: []Camara{}}
	espera := o.Espera
	if espera == 0 {
		espera = 3 * time.Second
	}
	fin := time.Now().Add(espera)
	if t, ok := ctx.Deadline(); ok && t.Before(fin) {
		fin = t
	}
	_ = c.SetReadDeadline(fin)
	b := make([]byte, 64<<10)
	vistas := map[netip.Addr]bool{}
	for len(r.Camaras) < maxCam {
		n, de, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			break // se acabó la espera
		}
		ip := de.Addr().Unmap()
		if vistas[ip] || !enLAN(ip, o.LAN) {
			continue
		}
		if m, ok := entender(b[:n], ip); ok {
			vistas[ip] = true
			m.Visto = time.Now().UTC()
			r.Camaras = append(r.Camaras, m)
		}
	}
	return r, nil
}

func enLAN(ip netip.Addr, lan []netip.Prefix) bool {
	for _, p := range lan {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// entender un ProbeMatch. La IP es de donde contestó; el puerto, el de su XAddr si es esa IP (si no, 80).
func entender(d []byte, ip netip.Addr) (Camara, bool) {
	var m struct {
		Scopes string `xml:"Body>ProbeMatches>ProbeMatch>Scopes"`
		XAddrs string `xml:"Body>ProbeMatches>ProbeMatch>XAddrs"`
	}
	if xml.Unmarshal(d, &m) != nil || strings.TrimSpace(m.XAddrs) == "" {
		return Camara{}, false
	}
	c := Camara{IP: ip.String(), Puerto: 80}
	for _, x := range strings.Fields(m.XAddrs) {
		if u, err := url.Parse(x); err == nil && u.Hostname() == ip.String() && u.Scheme == "http" {
			if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 && p < 65536 {
				c.Puerto = p
			}
			break
		}
	}
	for _, s := range strings.Fields(m.Scopes) {
		for k, destino := range map[string]*string{"onvif://www.onvif.org/name/": &c.Nombre, "onvif://www.onvif.org/hardware/": &c.Hardware} {
			if v, ok := strings.CutPrefix(s, k); ok {
				if x, err := url.PathUnescape(v); err == nil {
					*destino = limpio(x)
				}
			}
		}
	}
	return c, true
}

func limpio(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 64 { // por runas: nunca se parte un carácter
		s = string(r[:64])
	}
	return s
}

// Escribir el resultado en la carpeta, entero o nada (temporal y rename). 0640: lo escribe el descubridor y lo lee el recolector, otro
// usuario del mismo grupo (CreateTemp lo deja en 0600).
func Escribir(carpeta string, r Resultado) error {
	d, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(carpeta, ".wsd-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(0o640), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(carpeta, Archivo))
}

// Leer el último resultado. Sin archivo, os.ErrNotExist.
func Leer(carpeta string) (Resultado, error) {
	var r Resultado
	d, err := os.ReadFile(filepath.Join(carpeta, Archivo))
	if err != nil {
		return r, err
	}
	if len(d) > 1<<20 || json.Unmarshal(d, &r) != nil {
		return Resultado{}, errors.New("wsd.json ilegible")
	}
	return r, nil
}
