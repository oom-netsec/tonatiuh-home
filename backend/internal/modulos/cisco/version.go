package cisco

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/lectura"
)

const (
	cadaVersion   = 6 * time.Hour
	otraVersion   = time.Hour // si no se pudo
	topeVersion   = 8 * time.Second
	oidSysDescr   = ".1.3.6.1.2.1.1.1"
	oidClase      = ".1.3.6.1.2.1.47.1.1.1.1.5" // 3 = chasis
	oidSerie      = ".1.3.6.1.2.1.47.1.1.1.1.11"
	oidModelo     = ".1.3.6.1.2.1.47.1.1.1.1.13"
	claseDeChasis = 3
)

var (
	enDescr = regexp.MustCompile(`(?:^|[ ,])Version ([^\s,]{1,40})(?:,|\s|$)`)
	formaSO = regexp.MustCompile(`^[A-Za-z][\w .()\[\]/-]{1,60}$`)
)

// deDescr saca sistema y versión de lo que dicen los Cisco de sí mismos; vacíos si no se reconoce.
func deDescr(t string) (so, version string) {
	t, _, _ = strings.Cut(strings.TrimSpace(strings.ReplaceAll(t, "\r", "")), "\n")
	if so, _, _ = strings.Cut(t, ","); !formaSO.MatchString(so) {
		so = ""
	}
	if m := enDescr.FindStringSubmatch(t); m != nil {
		version = lectura.DeEquipo(m[1])
	}
	return lectura.DeEquipo(so), version
}

// cuando toca leer la versión: cada 6 h, o en una hora si no se pudo.
type turnoVersion struct {
	toca time.Time
	l    []lectura.Version
}

func (t *turnoVersion) mirar(ctx context.Context, ahora time.Time, leer func(context.Context) []lectura.Version) []lectura.Version {
	if ahora.Before(t.toca) && t.toca.Sub(ahora) <= cadaVersion { // la hora pudo regresar
		return t.l
	}
	ctx, fin := context.WithTimeout(ctx, topeVersion)
	defer fin()
	l := slices.DeleteFunc(leer(ctx), lectura.Version.Vacia)
	if t.toca = ahora.Add(cadaVersion); len(l) == 0 {
		t.toca = ahora.Add(otraVersion)
		return t.l
	}
	t.l = l
	return l
}

// version por SNMP. Cada dato que la vista no deje ver queda vacío; nada de esto tumba la lectura del switch.
func (s *Switch) version(ctx context.Context) []lectura.Version {
	v := lectura.Version{IP: s.Host, Fuente: lectura.PorSNMP, Leido: s.ahora().UTC()}
	if t, err := s.l.Tabla(ctx, oidSysDescr); err == nil && len(t) == 1 {
		for _, x := range t {
			v.SO, v.Version = deDescr(x.Texto)
		}
	}
	if clases, err := s.l.Tabla(ctx, oidClase); err == nil {
		var chasis []string
		for k, x := range clases {
			if x.Num == claseDeChasis {
				chasis = append(chasis, k)
			}
		}
		if len(chasis) == 1 { // con varios (una pila) no se sabe cuál es «la» serie
			de := func(oid string) string {
				t, err := s.l.Tabla(ctx, oid)
				if err != nil {
					return ""
				}
				return lectura.DeEquipo(t[chasis[0]].Texto)
			}
			v.Serie, v.Modelo = de(oidSerie), de(oidModelo) // la versión, solo de sysDescr: de ENTITY se escribe distinto y sería un cambio que no pasó
		}
	}
	return []lectura.Version{v}
}

// Dónde está la versión en el EWC: lo suyo y lo de cada AP, en consultas aparte. Los campos no se han visto en el equipo del dueño: lo que no venga queda vacío.
var consultasVersion = map[string][2]string{
	"sistema": {"Cisco-IOS-XE-device-hardware-oper:device-hardware-data/device-hardware/device-system-data", "software-version"},
	"aps":     {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/capwap-data", "wtp-mac;ip-addr;device-detail/wtp-version;device-detail/static-info/board-data;device-detail/static-info/ap-models/model"},
}

func (e *EWC) host() string {
	u, err := url.Parse(e.base)
	if err != nil {
		return ""
	}
	if a, err := netip.ParseAddr(u.Hostname()); err != nil || !a.Is4() {
		return ""
	}
	return u.Hostname()
}

func (e *EWC) versiones(ctx context.Context) (l []lectura.Version) {
	t := time.Now().UTC()
	if d, err := e.get(ctx, consultasVersion["sistema"][0], consultasVersion["sistema"][1]); err == nil {
		var x map[string]struct {
			Version string `json:"software-version"`
		}
		if json.Unmarshal(d, &x) == nil && len(x) == 1 && e.host() != "" {
			for _, y := range x {
				v := lectura.Version{IP: e.host(), Fuente: lectura.PorRESTCONF, Leido: t}
				v.SO, v.Version = deDescr(y.Version)
				l = append(l, v)
			}
		}
	}
	if d, err := e.get(ctx, consultasVersion["aps"][0], consultasVersion["aps"][1]); err == nil {
		var x map[string][]struct {
			IP      string `json:"ip-addr"`
			Detalle struct {
				Version struct {
					SW  json.RawMessage `json:"sw-version"`
					Ver *struct {
						Version, Release, Maint, Build *numero
					} `json:"sw-ver"`
				} `json:"wtp-version"`
				Estatico struct {
					Tarjeta struct {
						Serie string `json:"wtp-serial-num"`
					} `json:"board-data"`
					Modelos struct {
						Modelo string `json:"model"`
					} `json:"ap-models"`
				} `json:"static-info"`
			} `json:"device-detail"`
		}
		if json.Unmarshal(d, &x) == nil {
			for _, aps := range x {
				for _, a := range aps {
					if ip, err := netip.ParseAddr(a.IP); err != nil || !ip.Is4() {
						continue
					}
					v := lectura.Version{IP: a.IP, Fuente: lectura.PorRESTCONF, Leido: t, Serie: lectura.DeEquipo(a.Detalle.Estatico.Tarjeta.Serie), Modelo: lectura.DeEquipo(a.Detalle.Estatico.Modelos.Modelo)}
					var sw string
					if json.Unmarshal(a.Detalle.Version.SW, &sw) == nil {
						v.Version = lectura.DeEquipo(sw)
					}
					if n := a.Detalle.Version.Ver; v.Version == "" && n != nil && n.Version != nil && n.Release != nil && n.Maint != nil && n.Build != nil {
						v.Version = fmt.Sprintf("%d.%d.%d.%d", *n.Version, *n.Release, *n.Maint, *n.Build)
					}
					l = append(l, v)
				}
			}
		}
	}
	return l
}
