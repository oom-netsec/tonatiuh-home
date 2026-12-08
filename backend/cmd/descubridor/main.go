// descubridor: el único contenedor en la red del host (network_mode: host, sin capacidades extra, sistema de solo lectura): lee la tabla
// ARP del kernel y manda datagramas comunes, nada en crudo. Ve la red de la casa
// sin switch ni controlador (ARP, mDNS, SSDP y WS-Discovery) y la entrega al recolector por un socket Unix. Solo mira; nunca escribe en
// un aparato. Si el host no tiene avahi, anuncia tonatiuh.local por mDNS.
//
//	descubridor -config /etc/tonatiuh/descubridor.json
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/descubre"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/registro"
	"tonatiuh/backend/internal/wsd"
)

type config struct {
	Socket   string `json:"socket"`   // /run/descubridor/descubridor.sock; lo lee el recolector
	WSD      string `json:"wsd"`      // carpeta compartida con el recolector: wsd.json y el pedido «pedir»
	Anunciar string `json:"anunciar"` // «tonatiuh.local» si el host no tiene avahi (lo decide el instalador); vacío, no se anuncia
	CadaS    int    `json:"cadaS"`    // cada cuánto una vuelta; 0, 60
}

var (
	mdns = netip.MustParseAddrPort("224.0.0.251:5353")
	ssdp = netip.MustParseAddrPort("239.255.255.250:1900")
)

func main() {
	log := registro.Nuevo(os.Stderr, slog.LevelInfo, "descubridor")
	slog.SetDefault(log)
	ruta := flag.String("config", "/etc/tonatiuh/descubridor.json", "configuración")
	flag.Parse()
	if err := correr(*ruta, log); err != nil {
		log.Error("el descubridor terminó", "error", err)
		os.Exit(1)
	}
}

func correr(ruta string, log *slog.Logger) error {
	var c config
	if err := arranque.LeerConfig(ruta, &c); err != nil {
		return err
	}
	if c.Socket == "" {
		return errors.New("configuración incompleta: socket es obligatorio")
	}
	cada := time.Duration(max(c.CadaS, 60)) * time.Second
	ctx, fin := arranque.Contexto()
	defer fin()
	l, err := escuchar(c.Socket)
	if err != nil {
		return err
	}
	e := &estado{}
	var wg sync.WaitGroup
	wg.Go(func() {
		arranque.Cada(ctx, log, "vuelta", cada, func(ctx context.Context) error {
			l, red, err := vuelta(ctx)
			if err == nil {
				e.poner(l, red, puerta())
			}
			return err
		})
	})
	if c.WSD != "" {
		ultima := time.Time{}
		wg.Go(func() {
			arranque.Cada(ctx, log, "ws-discovery", time.Second, func(ctx context.Context) error {
				if time.Since(ultima) >= 5*time.Minute { // cada 5 min, además de cuando alguien lo pide
					os.WriteFile(filepath.Join(c.WSD, wsd.Pedir), nil, 0o660)
					ultima = time.Now()
				}
				return atenderPedido(ctx, c.WSD, preguntarWSD)
			})
		})
	}
	if c.Anunciar != "" {
		wg.Go(func() {
			if err := anunciar(ctx, c.Anunciar); err != nil && ctx.Err() == nil {
				log.Error("anunciar", "nombre", c.Anunciar, "error", err)
			}
		})
	}
	log.Info("escuchando", "socket", c.Socket, "anunciar", c.Anunciar, "version", arranque.Version)
	err = arranque.Servir(ctx, l, e, 10*time.Second)
	fin()
	wg.Wait()
	return err
}

// estado: la última vuelta.
type estado struct {
	mu     sync.Mutex
	l      []descubre.Equipo
	red    netip.Prefix // la subred real de la ruta por defecto
	puerta netip.Addr   // su puerta de enlace
}

func (e *estado) poner(l []descubre.Equipo, red netip.Prefix, puerta netip.Addr) {
	e.mu.Lock()
	e.l, e.red, e.puerta = l, red, puerta
	e.mu.Unlock()
}

// ServeHTTP: GET /observados, lo último que se vio.
func (e *estado) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/observados" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	e.mu.Lock()
	x := lectura.DatosObservados{Equipos: []lectura.Observado{}}
	if e.red.IsValid() {
		x.Red = e.red.String()
	}
	if e.puerta.IsValid() {
		x.Puerta = e.puerta.String()
	}
	for _, q := range e.l {
		x.Equipos = append(x.Equipos, lectura.Observado{IP: q.IP, MAC: q.MAC, Nombre: q.Nombre})
	}
	e.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(x)
}

// escuchar en el socket, 0660: lo lee el recolector por su grupo.
func escuchar(ruta string) (net.Listener, error) {
	_ = os.Remove(ruta)
	l, err := net.Listen("unix", ruta)
	if err != nil {
		return nil, err
	}
	return l, os.Chmod(ruta, 0o660)
}

// subred de la casa: lo que se barre, la subred real y la IP propia en ella.
func subred() (barrer, real netip.Prefix, propia netip.Addr, err error) {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return
	}
	defer f.Close()
	is, err := net.Interfaces()
	if err != nil {
		return
	}
	var l []descubre.Interfaz
	for _, i := range is {
		as, _ := i.Addrs()
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() {
				l = append(l, descubre.Interfaz{Nombre: i.Name, Red: p})
			}
		}
	}
	if barrer, real, err = descubre.Subred(f, l); err != nil {
		return
	}
	for _, x := range l {
		if real.Contains(x.Red.Addr()) {
			return barrer, real, x.Red.Addr(), nil
		}
	}
	return barrer, real, propia, errors.New("sin IP propia en la subred")
}

// vuelta: barrer (un datagrama a cada dirección hace que el kernel pregunte por ARP), preguntar por mDNS y SSDP, y leer la tabla ARP.
func vuelta(ctx context.Context) ([]descubre.Equipo, netip.Prefix, error) {
	p, real, propia, err := subred()
	if err != nil {
		return nil, real, err
	}
	for _, a := range descubre.Direcciones(p, real, propia) {
		if c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, 9))); err == nil { // discard: nadie contesta
			_, _ = c.Write([]byte{0})
			c.Close()
		}
		if ctx.Err() != nil {
			return nil, real, ctx.Err()
		}
	}
	nombres := map[string]string{}
	preguntar(ctx, mdns, descubre.Pregunta(), func(b []byte, de netip.Addr) { descubre.NombresMDNS(b, de, nombres) })
	preguntar(ctx, ssdp, descubre.MSearch, func([]byte, netip.Addr) {}) // quien contesta queda en la tabla ARP
	f, err := os.Open("/proc/net/arp")
	if err != nil {
		return nil, real, err
	}
	defer f.Close()
	var r []descubre.Equipo
	for _, e := range descubre.LeerARP(f) {
		if a, err := netip.ParseAddr(e.IP); err == nil && real.Contains(a) {
			e.Nombre = nombres[e.IP]
			r = append(r, e)
		}
	}
	return r, real, nil
}

// preguntar por multicast y oír 2 s las respuestas que lleguen a este puerto.
func preguntar(ctx context.Context, a netip.AddrPort, m []byte, oir func([]byte, netip.Addr)) {
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return
	}
	defer c.Close()
	if _, err := c.WriteToUDPAddrPort(m, a); err != nil {
		return
	}
	fin := time.Now().Add(2 * time.Second)
	if t, ok := ctx.Deadline(); ok && t.Before(fin) {
		fin = t
	}
	_ = c.SetReadDeadline(fin)
	b := make([]byte, 9000)
	for {
		n, de, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			return
		}
		oir(b[:n], de.Addr().Unmap())
	}
}

// preguntarWSD en la subred de la casa.
func preguntarWSD(ctx context.Context) (wsd.Resultado, error) {
	_, real, _, err := subred()
	if err != nil {
		return wsd.Resultado{}, err
	}
	return wsd.Preguntar(ctx, wsd.Opciones{LAN: []netip.Prefix{real}})
}

// atenderPedido: si el recolector dejó «pedir», se pregunta y se deja wsd.json (lo que lee /camaras/descubiertas).
func atenderPedido(ctx context.Context, carpeta string, preguntar func(context.Context) (wsd.Resultado, error)) error {
	pedido := filepath.Join(carpeta, wsd.Pedir)
	if _, err := os.Stat(pedido); err != nil {
		return nil
	}
	r, err := preguntar(ctx)
	if err != nil {
		return err
	}
	return errors.Join(wsd.Escribir(carpeta, r), os.Remove(pedido))
}

// anunciar el nombre por mDNS: contesta a quien pregunte por él con la IP propia en la red de la casa.
func anunciar(ctx context.Context, nombre string) error {
	c, err := net.ListenMulticastUDP("udp4", nil, net.UDPAddrFromAddrPort(mdns))
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); c.Close() }()
	b := make([]byte, 9000)
	x := &descubre.Contestador{Nombre: nombre, Ahora: time.Now, IP: func() (netip.Addr, error) { _, _, ip, err := subred(); return ip, err }}
	for {
		n, _, err := c.ReadFromUDPAddrPort(b)
		if err != nil {
			return err
		}
		if r, ok := x.Contestar(b[:n]); ok {
			_, _ = c.WriteToUDPAddrPort(r, mdns)
		}
	}
}

// puerta de enlace de la ruta por defecto; sin ella, la vacía.
func puerta() netip.Addr {
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}
	}
	defer f.Close()
	p, _ := descubre.Puerta(f)
	return p
}
