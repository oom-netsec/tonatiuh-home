package red

import (
	"bufio"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const servicioWAN = "urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1"

// Consumo lee los contadores de bytes del módem por UPnP. Solo consulta: nunca abre puertos ni cambia nada.
type Consumo struct {
	Modem       string // IP: cualquier dirección que el módem anuncie fuera de ella se ignora
	Descripcion string // URL de su descripción; vacía o si falla, se pregunta por SSDP
	H           *http.Client
	ahora       func() time.Time

	descubrir       func(ctx context.Context, destino string) (string, error)
	control         string
	entrada, salida uint32
	cuando          time.Time
}

// NuevoConsumo del módem.
func NuevoConsumo(modem, descripcion string, h *http.Client, ahora func() time.Time) *Consumo {
	x := *h
	x.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // solo el módem, y solo lo que se le pidió
	return &Consumo{Modem: modem, Descripcion: descripcion, H: &x, ahora: ahora, descubrir: ssdp}
}

// Leer la tasa desde la lectura anterior. La primera solo toma el punto de partida.
func (c *Consumo) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	if c.control == "" {
		if err := c.hallar(ctx); err != nil {
			return nil, err
		}
	}
	e, err1 := c.contador(ctx, "GetTotalBytesReceived", "NewTotalBytesReceived")
	s, err2 := c.contador(ctx, "GetTotalBytesSent", "NewTotalBytesSent")
	if err := errors.Join(err1, err2); err != nil {
		c.control = "" // el módem pudo reiniciarse con otra dirección
		c.cuando = time.Time{}
		return nil, err
	}
	t := c.ahora()
	antesE, antesS, seg := c.entrada, c.salida, t.Sub(c.cuando).Seconds()
	primera := c.cuando.IsZero()
	c.entrada, c.salida, c.cuando = e, s, t
	if primera || seg <= 0 {
		return nil, nil
	}
	if reinicio(antesE, e) || reinicio(antesS, s) { // el módem reinició sus contadores: ese rato queda sin dato (1.16)
		return nil, nil
	}
	d := lectura.DatosConsumo{BajadaBps: float64(e-antesE) * 8 / seg, SubidaBps: float64(s-antesS) * 8 / seg}
	if d.BajadaBps > 2e9 || d.SubidaBps > 2e9 { // el módem reinició sus contadores
		return nil, nil
	}
	return d, nil
}

// reinicio: el contador bajó y el anterior no estaba en el último octavo de los 32 bits, donde una vuelta sí es lo de esperar (revisión
// de 1.16). Una vuelta (uint32) sale bien en la resta.
func reinicio(antes, ahora uint32) bool {
	return ahora < antes && antes < math.MaxUint32-math.MaxUint32/8
}

var deEnsayo = netip.MustParsePrefix("192.0.2.0/24") // RFC 5737: no existe en ninguna red; la usan los ensayos

func (c *Consumo) propia(u string) (*url.URL, error) {
	x, err := url.Parse(u)
	if err != nil || x.Scheme != "http" || x.Hostname() != c.Modem {
		return nil, fmt.Errorf("UPnP: dirección ajena al módem")
	}
	if ip, err := netip.ParseAddr(x.Hostname()); err != nil || !ip.IsPrivate() && !ip.IsLoopback() && !deEnsayo.Contains(ip) {
		return nil, fmt.Errorf("UPnP: el módem no está en la red de la casa")
	}
	return x, nil
}

func (c *Consumo) hallar(ctx context.Context) error {
	var mal error
	if c.Descripcion != "" {
		if mal = c.describir(ctx, c.Descripcion); mal == nil {
			return nil
		}
	}
	// El módem contesta desde otro puerto: detrás de un NAT (el contenedor) esa respuesta no vuelve.
	desc, err := c.descubrir(ctx, net.JoinHostPort(c.Modem, "1900"))
	if err == nil {
		err = c.describir(ctx, desc)
	}
	if err != nil {
		return errors.Join(mal, err)
	}
	return nil
}

func (c *Consumo) describir(ctx context.Context, desc string) error {
	base, err := c.propia(desc)
	if err != nil {
		return err
	}
	d, err := c.bajar(ctx, http.MethodGet, base.String(), "", nil)
	if err != nil {
		return err
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	var tipo, ruta string
	for {
		t, err := x.Token()
		if errors.Is(err, io.EOF) {
			return errors.New("UPnP: el módem no ofrece contadores")
		}
		if err != nil {
			return errors.New("UPnP: descripción ilegible")
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "service":
				tipo, ruta = "", ""
			case "serviceType":
				_ = x.DecodeElement(&tipo, &e)
			case "controlURL":
				_ = x.DecodeElement(&ruta, &e)
			}
		case xml.EndElement:
			if e.Name.Local == "service" && strings.TrimSpace(tipo) == servicioWAN {
				r, err := url.Parse(strings.TrimSpace(ruta))
				if err != nil {
					return errors.New("UPnP: dirección ilegible")
				}
				u, err := c.propia(base.ResolveReference(r).String())
				if err != nil {
					return err
				}
				c.control = u.String()
				return nil
			}
		}
	}
}

func (c *Consumo) contador(ctx context.Context, accion, campo string) (uint32, error) {
	cuerpo := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` +
		accion + ` xmlns:u="` + servicioWAN + `"/></s:Body></s:Envelope>`
	d, err := c.bajar(ctx, http.MethodPost, c.control, servicioWAN+"#"+accion, []byte(cuerpo))
	if err != nil {
		return 0, err
	}
	x := xml.NewDecoder(bytes.NewReader(d))
	for {
		t, err := x.Token()
		if err != nil {
			return 0, fmt.Errorf("UPnP: respuesta sin %s", campo)
		}
		if e, es := t.(xml.StartElement); es && e.Name.Local == campo {
			var v string
			if err := x.DecodeElement(&v, &e); err != nil {
				return 0, fmt.Errorf("UPnP: respuesta ilegible")
			}
			n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
			return uint32(n), err
		}
	}
}

func (c *Consumo) bajar(ctx context.Context, metodo, u, accion string, cuerpo []byte) ([]byte, error) {
	return c.pedir(ctx, metodo, u, accion, cuerpo, false)
}

func (c *Consumo) pedir(ctx context.Context, metodo, u, accion string, cuerpo []byte, otra bool) ([]byte, error) {
	p, err := http.NewRequestWithContext(ctx, metodo, u, bytes.NewReader(cuerpo))
	if err != nil {
		return nil, err
	}
	p.Close = true // el módem cierra antes la conexión que se iba a reusar
	if accion != "" {
		p.Header.Set("SOAPAction", `"`+accion+`"`)
		p.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	}
	r, err := c.H.Do(p)
	if err != nil && !otra && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)) {
		return c.pedir(ctx, metodo, u, accion, cuerpo, true) // solo son lecturas: repetirlas no cambia nada
	}
	if err != nil {
		return nil, fmt.Errorf("UPnP: %w", err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("UPnP: respondió %d", r.StatusCode)
	}
	return io.ReadAll(io.LimitReader(r.Body, 256<<10))
}

// ssdp pregunta solo al módem (no por multidifusión) dónde está su descripción.
func ssdp(ctx context.Context, destino string) (string, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp4", destino)
	if err != nil {
		return "", err
	}
	defer c.Close()
	limite, hay := ctx.Deadline()
	if t := time.Now().Add(3 * time.Second); !hay || t.Before(limite) {
		limite = t
	}
	if err := c.SetDeadline(limite); err != nil {
		return "", err
	}
	if _, err := io.WriteString(c, "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\n\r\n"); err != nil {
		return "", err
	}
	b := make([]byte, 2048)
	n, err := c.Read(b)
	if err != nil {
		return "", fmt.Errorf("UPnP: el módem no contestó: %w", err)
	}
	r, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(b[:n])), nil)
	if err != nil {
		return "", errors.New("UPnP: respuesta ilegible")
	}
	_ = r.Body.Close()
	return r.Header.Get("Location"), nil
}
