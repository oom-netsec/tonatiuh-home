package cisco

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/registro"
)

// Consultas: ruta y campos. Pedir solo lo que se usa deja la respuesta en unos 10 KB.
var consultas = map[string][2]string{
	"clientes": {"Cisco-IOS-XE-wireless-client-oper:client-oper-data", "common-oper-data(client-mac;ap-name);" +
		"dot11-oper-data(ms-mac-address;vap-ssid;current-channel;ewlc-ms-phy-type;ms-assoc-time);" +
		"traffic-stats(ms-mac-address;most-recent-rssi;most-recent-snr;speed);sisf-db-mac(mac-addr;ipv4-binding)"},
	// 1.17, aparte: si esa versión no conoce un campo, falla solo esta y los clientes se leen igual
	"extras": {"Cisco-IOS-XE-wireless-client-oper:client-oper-data", "traffic-stats(ms-mac-address;spatial-stream);policy-data(mac;res-vlan-id);" +
		"dot11-oper-data(ms-mac-address;ms-wifi(wpa-version;auth-key-mgmt))"},
	"aps": {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/capwap-data", "wtp-mac;name;ip-addr;device-detail/static-info/ap-models/model"},
	"radios": {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/radio-oper-data",
		"wtp-mac;radio-slot-id;oper-state;current-band-id;phy-ht-cfg/cfg-data/curr-freq;phy-ht-cfg/cfg-data/chan-width"},
	"carga": {"Cisco-IOS-XE-wireless-rrm-oper:rrm-oper-data/rrm-measurement", "wtp-mac;radio-slot-id;load/cca-util-percentage;load/stations"},
	"vecinos": {"Cisco-IOS-XE-wireless-rogue-oper:rogue-oper-data/rogue-data",
		"rogue-address;ssid-max-rssi;max-detected-rssi;ap-name-max-rssi;last-channel"},
}

// Modelos de configuración que forman el respaldo del EWC.
var Modelos = func() []string {
	r := []string{"Cisco-IOS-XE-native:native"}
	for _, m := range []string{"wlan", "site", "rf", "ap", "general", "apf", "dot11", "rrm", "radio", "flex"} {
		r = append(r, fmt.Sprintf("Cisco-IOS-XE-wireless-%s-cfg:%s-cfg-data", m, m))
	}
	return r
}()

const maxRespuesta = 4 << 20

// EWC es el controlador Wi-Fi. Solo GET.
type EWC struct {
	base       string
	usuario    string
	contrasena registro.Secreto
	h          *http.Client
	ver        turnoVersion
	// plazoExtras: la consulta aparte (1.17) tiene el suyo; si tarda, solo ella queda nula y la lista de clientes sale igual.
	plazoExtras time.Duration
}

// NuevoEWC. huella es el SHA-256 del certificado del EWC (autofirmado): se acepta ese y ningún otro.
func NuevoEWC(base, usuario string, contrasena registro.Secreto, huella string) (*EWC, error) {
	h := strings.ToLower(strings.ReplaceAll(huella, ":", ""))
	u, err := url.Parse(base)
	if b, e := hex.DecodeString(h); err != nil || u.Scheme != "https" || e != nil || len(b) != sha256.Size {
		return nil, errors.New("EWC: hacen falta una URL https y la huella SHA-256 de su certificado")
	}
	t := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, // la cadena no sirve (autofirmado): se compara la huella
		VerifyPeerCertificate: func(c [][]byte, _ [][]*x509.Certificate) error {
			if len(c) > 0 {
				if s := sha256.Sum256(c[0]); hex.EncodeToString(s[:]) == h {
					return nil
				}
			}
			return errors.New("el certificado del EWC cambió: comprueba la huella antes de seguir")
		}}, MaxConnsPerHost: 2, IdleConnTimeout: 2 * time.Minute}
	return &EWC{plazoExtras: 15 * time.Second, base: strings.TrimRight(base, "/") + "/", usuario: usuario, contrasena: contrasena, h: &http.Client{Transport: t, Timeout: 40 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (e *EWC) get(ctx context.Context, ruta, campos string) ([]byte, error) {
	u := e.base + ruta
	if campos != "" {
		u += "?fields=" + strings.NewReplacer("%28", "(", "%29", ")", "%3B", ";", "%2F", "/").Replace(url.QueryEscape(campos))
	}
	p, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	p.SetBasicAuth(e.usuario, e.contrasena.Valor())
	p.Header.Set("Accept", "application/yang-data+json")
	r, err := e.h.Do(p)
	if err != nil {
		return nil, fmt.Errorf("EWC: %w", err)
	}
	defer r.Body.Close()
	d, err := io.ReadAll(io.LimitReader(r.Body, maxRespuesta+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("EWC: %w", err)
	case len(d) > maxRespuesta:
		return nil, errors.New("EWC: respuesta demasiado grande")
	case r.StatusCode == http.StatusNoContent || r.StatusCode == http.StatusOK && len(strings.TrimSpace(string(d))) == 0:
		return []byte("{}"), nil // sin cuerpo = no hay ninguno (p. ej. cero clientes)
	case r.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("EWC: respondió %d", r.StatusCode)
	}
	return d, nil
}

// leer deja en destino el primer valor de la respuesta (RESTCONF lo envuelve en el nombre del módulo).
func (e *EWC) leer(ctx context.Context, que string, destino any) error {
	d, err := e.get(ctx, consultas[que][0], consultas[que][1])
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(d, &m); err != nil {
		return fmt.Errorf("EWC: respuesta ilegible (%s)", que)
	}
	for _, v := range m {
		if err := json.Unmarshal(v, destino); err != nil {
			return fmt.Errorf("EWC: respuesta ilegible (%s)", que)
		}
	}
	return nil
}

type crudoClientes struct {
	Comun []struct {
		MAC string `json:"client-mac"`
		AP  string `json:"ap-name"`
	} `json:"common-oper-data"`
	Dot11 []struct {
		MAC    string `json:"ms-mac-address"`
		Canal  numero `json:"current-channel"`
		SSID   string `json:"vap-ssid"`
		Fisica string `json:"ewlc-ms-phy-type"`
		Desde  string `json:"ms-assoc-time"`
	} `json:"dot11-oper-data"`
	Trafico []struct {
		MAC  string  `json:"ms-mac-address"`
		RSSI *numero `json:"most-recent-rssi"`
		SNR  numero  `json:"most-recent-snr"`
		Mbps numero  `json:"speed"`
	} `json:"traffic-stats"`
	IPs []struct {
		MAC string `json:"mac-addr"`
		IP4 varias[struct {
			Llave struct {
				IP string `json:"ip-addr"`
			} `json:"ip-key"`
		}] `json:"ipv4-binding"`
	} `json:"sisf-db-mac"`
}

// numero acepta 5 y "5": RESTCONF manda los enteros de 64 bits como texto.
type numero int

func (n *numero) UnmarshalJSON(b []byte) error {
	var x int
	err := json.Unmarshal([]byte(strings.Trim(string(b), `"`)), &x)
	*n = numero(x)
	return err
}

// varias acepta uno o una lista.
type varias[T any] []T

func (v *varias[T]) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, (*[]T)(v))
	}
	var x T
	err := json.Unmarshal(b, &x)
	*v = varias[T]{x}
	return err
}

type crudoAP struct {
	MAC     string `json:"wtp-mac"`
	IP      string `json:"ip-addr"`
	Nombre  string `json:"name"`
	Detalle struct {
		Estatico struct {
			Modelos struct {
				Modelo string `json:"model"`
			} `json:"ap-models"`
		} `json:"static-info"`
	} `json:"device-detail"`
}

type crudoRadio struct {
	MAC    string `json:"wtp-mac"`
	Ranura numero `json:"radio-slot-id"`
	Estado string `json:"oper-state"`
	Banda  *int   `json:"current-band-id"`
	Fisica struct {
		Cfg struct {
			Canal *int `json:"curr-freq"`
			Ancho *int `json:"chan-width"`
		} `json:"cfg-data"`
	} `json:"phy-ht-cfg"`
}

type crudoCarga struct {
	MAC    string `json:"wtp-mac"`
	Ranura numero `json:"radio-slot-id"`
	Carga  struct {
		Uso        *int `json:"cca-util-percentage"`
		Estaciones *int `json:"stations"`
	} `json:"load"`
}

// NombreAP: SALA → Sala. Los AP se muestran igual sin importar cómo se escribieron en el EWC.
func NombreAP(n string) string {
	if n == "" {
		return "?"
	}
	r := []rune(strings.ToLower(n))
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func banda(canal int, fisica string) string {
	switch {
	case strings.Contains(fisica, "6ghz"):
		return "6 GHz"
	case canal <= 0:
		return "" // aún no se sabe
	case canal <= 14:
		return "2.4 GHz"
	}
	return "5 GHz"
}

// Leer clientes y APs.
func (e *EWC) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	var c crudoClientes
	var aps []crudoAP
	var radios []crudoRadio
	var carga []crudoCarga
	for que, d := range map[string]any{"clientes": &c, "aps": &aps, "radios": &radios, "carga": &carga} {
		if err := e.leer(ctx, que, d); err != nil {
			return nil, err
		}
	}
	if len(aps) == 0 { // el EWC vive en un AP: sin ninguno, la respuesta no es creíble
		return nil, errors.New("EWC: no listó ningún AP")
	}
	l := clientes(c)
	var x crudoExtras
	cx, fin := context.WithTimeout(ctx, e.plazoExtras)
	if e.leer(cx, "extras", &x) == nil {
		x.poner(l)
	}
	fin()
	return lectura.DatosWiFi{Clientes: l, APs: puntos(aps, radios, carga), Versiones: e.ver.mirar(ctx, time.Now(), e.versiones)}, nil
}

// crudoExtras: lo de la consulta aparte (1.17).
type crudoExtras struct {
	Trafico []struct {
		MAC    string  `json:"ms-mac-address"`
		Flujos *numero `json:"spatial-stream"`
	} `json:"traffic-stats"`
	Politica []struct {
		MAC  string  `json:"mac"`
		VLAN *numero `json:"res-vlan-id"`
	} `json:"policy-data"`
	Dot11 []struct {
		MAC  string `json:"ms-mac-address"`
		WiFi struct {
			WPA string `json:"wpa-version"`
			AKM string `json:"auth-key-mgmt"`
		} `json:"ms-wifi"`
	} `json:"dot11-oper-data"`
}

func (x crudoExtras) poner(l []lectura.Cliente) {
	for i := range l {
		c := &l[i]
		for _, t := range x.Trafico {
			if t.Flujos != nil && *t.Flujos >= 1 && *t.Flujos <= 8 && lectura.MAC(t.MAC) == c.MAC {
				n := int(*t.Flujos)
				c.Flujos = &n
			}
		}
		for _, p := range x.Politica {
			if p.VLAN != nil && *p.VLAN >= 1 && *p.VLAN <= 4094 && lectura.MAC(p.MAC) == c.MAC {
				n := int(*p.VLAN)
				c.VLAN = &n
			}
		}
		for _, d := range x.Dot11 {
			if lectura.MAC(d.MAC) == c.MAC {
				c.Autenticacion = autenticacion(d.WiFi.WPA, d.WiFi.AKM)
			}
		}
	}
}

// autenticacion: «WPA2-PSK», «WPA3-SAE»…; lo que no se reconoce, tal cual y corto.
func autenticacion(wpa, akm string) string {
	a := strings.TrimPrefix(akm, "dot11-akm-")
	a = map[string]string{"psk": "PSK", "sae": "SAE", "802-1x": "802.1X", "ft-psk": "FT-PSK", "ft-sae": "FT-SAE", "ft-802-1x": "FT-802.1X", "owe": "OWE"}[a]
	if a == "" {
		return lectura.DeEquipo(akm)
	}
	if w := strings.ToUpper(lectura.DeEquipo(wpa)); w != "" {
		return w + "-" + a
	}
	return a
}

// protocolo de ewlc-ms-phy-type (client-dot11ax-5ghz-prot…): el más nuevo que nombra.
func protocolo(fisica string) string {
	for _, p := range []string{"ax", "ac", "n", "a", "g", "b"} {
		if strings.Contains(fisica, "dot11"+p) {
			return "802.11" + p
		}
	}
	return ""
}

func clientes(c crudoClientes) []lectura.Cliente {
	r := []lectura.Cliente{}
	for _, x := range c.Comun {
		m := lectura.MAC(x.MAC)
		if m == "" {
			continue
		}
		n := lectura.Cliente{MAC: m, AP: NombreAP(x.AP), RSSI: lectura.SinSenal, Banda: banda(0, "")}
		for _, d := range c.Dot11 {
			if d.MAC == x.MAC {
				n.SSID, n.Canal, n.Banda, n.Protocolo = d.SSID, int(d.Canal), banda(int(d.Canal), d.Fisica), protocolo(d.Fisica)
				if t, err := time.Parse(time.RFC3339Nano, d.Desde); err == nil {
					u := t.UTC()
					n.Desde = &u
				}
			}
		}
		for _, t := range c.Trafico {
			if t.MAC == x.MAC {
				if t.RSSI != nil {
					n.RSSI = int(*t.RSSI)
				}
				n.SNR, n.Mbps = int(t.SNR), int(t.Mbps)
			}
		}
		for _, i := range c.IPs {
			if i.MAC == x.MAC && len(i.IP4) > 0 {
				n.IP = i.IP4[0].Llave.IP
			}
		}
		r = append(r, n)
	}
	slices.SortStableFunc(r, func(a, b lectura.Cliente) int { return cmp.Or(cmp.Compare(a.AP, b.AP), cmp.Compare(b.RSSI, a.RSSI)) })
	return r
}

func puntos(aps []crudoAP, radios []crudoRadio, carga []crudoCarga) []lectura.AP {
	r := []lectura.AP{}
	for _, a := range aps {
		n := lectura.AP{Nombre: NombreAP(a.Nombre), IP: a.IP, MACRadio: lectura.MAC(a.MAC), Modelo: a.Detalle.Estatico.Modelos.Modelo, Radios: []lectura.Radio{}}
		for _, x := range radios {
			if x.MAC != a.MAC || x.Estado == "" { // ranura sin radio (p. ej. el módulo vacío de un AP3802)
				continue
			}
			rad := lectura.Radio{Banda: "?", Canal: x.Fisica.Cfg.Canal, AnchoMHz: x.Fisica.Cfg.Ancho, Encendido: x.Estado == "radio-up"}
			if x.Banda != nil && *x.Banda >= 0 && *x.Banda <= 2 {
				rad.Banda = []string{"2.4 GHz", "5 GHz", "6 GHz"}[*x.Banda]
			}
			for _, k := range carga {
				if k.MAC == x.MAC && k.Ranura == x.Ranura {
					rad.UsoCanal, rad.Estaciones = k.Carga.Uso, k.Carga.Estaciones
				}
			}
			n.Radios = append(n.Radios, rad)
		}
		slices.SortStableFunc(n.Radios, func(a, b lectura.Radio) int { return cmp.Compare(a.Banda, b.Banda) })
		r = append(r, n)
	}
	slices.SortFunc(r, func(a, b lectura.AP) int { return cmp.Compare(a.Nombre, b.Nombre) })
	return r
}

// Vecinos: redes ajenas. Consulta pesada y que cambia poco: cada 15 min.
func (e *EWC) Vecinos(ctx context.Context, _ lectura.Ordenes) (any, error) {
	var l []struct {
		MAC   string  `json:"rogue-address"`
		SSID  string  `json:"ssid-max-rssi"`
		RSSI  *numero `json:"max-detected-rssi"`
		AP    string  `json:"ap-name-max-rssi"`
		Canal numero  `json:"last-channel"`
	}
	if err := e.leer(ctx, "vecinos", &l); err != nil {
		return nil, err
	}
	r := []lectura.Vecino{}
	for _, x := range l {
		m := lectura.MAC(x.MAC)
		if x.Canal == 0 || m == "" {
			continue
		}
		v := lectura.Vecino{MAC: m, SSID: x.SSID, RSSI: -100, AP: NombreAP(x.AP), Canal: int(x.Canal), Banda: banda(int(x.Canal), "")}
		if x.RSSI != nil {
			v.RSSI = int(*x.RSSI)
		}
		r = append(r, v)
	}
	return r, nil
}

// Config completa, un modelo tras otro, en un JSON estable: claves en orden y un dato por renglón, para poder compararlo. Solo lecturas.
func (e *EWC) Config(ctx context.Context) ([]byte, error) {
	r := map[string]any{}
	for _, m := range Modelos {
		d, err := e.get(ctx, m, "")
		if err != nil {
			return nil, err
		}
		var v any
		x := json.NewDecoder(bytes.NewReader(d))
		x.UseNumber()
		if err := x.Decode(&v); err != nil {
			return nil, fmt.Errorf("EWC: respuesta ilegible (%s)", m)
		}
		r[m] = v
	}
	var b bytes.Buffer
	j := json.NewEncoder(&b)
	j.SetEscapeHTML(false)
	j.SetIndent("", " ")
	err := j.Encode(r)
	return bytes.TrimRight(b.Bytes(), "\n"), err
}
