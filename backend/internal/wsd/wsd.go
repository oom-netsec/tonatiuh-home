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
	File    = "wsd.json"
	Request = "pedir"
	maxCam  = 64
)

// Multicast de WS-Discovery.
var Multicast = netip.MustParseAddrPort("239.255.255.250:3702")

// Camara que contestó.
type Camera struct {
	IP       string    `json:"ip"`
	Port     int       `json:"puerto"`
	Name     string    `json:"nombre"`
	Hardware string    `json:"hardware"`
	Seen     time.Time `json:"visto"`
}

// Resultado de una pregunta. Preguntado: cuándo salió el Probe (aunque nadie conteste).
type Result struct {
	Asked   time.Time `json:"preguntado"`
	Cameras []Camera  `json:"camaras"`
}

// Opciones de una pregunta.
type Options struct {
	LAN         []netip.Prefix   // solo cuenta lo que contesta desde aquí
	Port        int              // de donde sale el Probe y adonde llegan las respuestas (fijo, para el cortafuegos); 0 = cualquiera
	Destination []netip.AddrPort // nulo = el multicast; en pruebas, cámaras de mentira
	Wait        time.Duration    // 0 = 3 s
}

// Preguntar una vez. Un error es de red (no se pudo enlazar ni mandar): entonces no hay resultado.
func Ask(ctx context.Context, or Options) (Result, error) {
	if len(or.LAN) == 0 {
		return Result{}, errors.New("falta la red de la casa")
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{Port: or.Port})
	if err != nil {
		return Result{}, err
	}
	defer c.Close()
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	probe := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery" xmlns:dn="http://www.onvif.org/ver10/network/wsdl"><s:Header><a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action><a:MessageID>urn:uuid:` +
		hex.EncodeToString(id) + `</a:MessageID><a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To></s:Header><s:Body><d:Probe><d:Types>dn:NetworkVideoTransmitter</d:Types></d:Probe></s:Body></s:Envelope>`
	destinations := or.Destination
	if destinations == nil {
		destinations = []netip.AddrPort{Multicast}
	}
	for _, d := range destinations {
		if _, err := c.WriteToUDPAddrPort([]byte(probe), d); err != nil {
			return Result{}, err
		}
	}
	r := Result{Asked: time.Now().UTC(), Cameras: []Camera{}}
	waitTime := or.Wait
	if waitTime == 0 {
		waitTime = 3 * time.Second
	}
	end := time.Now().Add(waitTime)
	if t, ok := ctx.Deadline(); ok && t.Before(end) {
		end = t
	}
	_ = c.SetReadDeadline(end)
	b := make([]byte, 64<<10)
	views := map[netip.Addr]bool{}
	for len(r.Cameras) < maxCam {
		n, de, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			break // se acabó la espera
		}
		ip := de.Addr().Unmap()
		if views[ip] || !inLAN(ip, or.LAN) {
			continue
		}
		if m, ok := understand(b[:n], ip); ok {
			views[ip] = true
			m.Seen = time.Now().UTC()
			r.Cameras = append(r.Cameras, m)
		}
	}
	return r, nil
}

func inLAN(ip netip.Addr, lan []netip.Prefix) bool {
	for _, p := range lan {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// entender un ProbeMatch. La IP es de donde contestó; el puerto, el de su XAddr si es esa IP (si no, 80).
func understand(d []byte, ip netip.Addr) (Camera, bool) {
	var m struct {
		Scopes string `xml:"Body>ProbeMatches>ProbeMatch>Scopes"`
		XAddrs string `xml:"Body>ProbeMatches>ProbeMatch>XAddrs"`
	}
	if xml.Unmarshal(d, &m) != nil || strings.TrimSpace(m.XAddrs) == "" {
		return Camera{}, false
	}
	c := Camera{IP: ip.String(), Port: 80}
	for _, x := range strings.Fields(m.XAddrs) {
		if u, err := url.Parse(x); err == nil && u.Hostname() == ip.String() && u.Scheme == "http" {
			if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 && p < 65536 {
				c.Port = p
			}
			break
		}
	}
	for _, s := range strings.Fields(m.Scopes) {
		for k, destination := range map[string]*string{"onvif://www.onvif.org/name/": &c.Name, "onvif://www.onvif.org/hardware/": &c.Hardware} {
			if v, ok := strings.CutPrefix(s, k); ok {
				if x, err := url.PathUnescape(v); err == nil {
					*destination = clean(x)
				}
			}
		}
	}
	return c, true
}

func clean(s string) string {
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
func Write(folder string, r Result) error {
	d, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(folder, ".wsd-")
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Chmod(0o640), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(folder, File))
}

// Leer el último resultado. Sin archivo, os.ErrNotExist.
func Read(folder string) (Result, error) {
	var r Result
	d, err := os.ReadFile(filepath.Join(folder, File))
	if err != nil {
		return r, err
	}
	if len(d) > 1<<20 || json.Unmarshal(d, &r) != nil {
		return Result{}, errors.New("wsd.json ilegible")
	}
	return r, nil
}
