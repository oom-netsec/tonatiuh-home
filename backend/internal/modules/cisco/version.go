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

	"tonatiuh/backend/internal/reading"
)

const (
	everyVersion = 6 * time.Hour
	otherVersion = time.Hour // si no se pudo
	versionLimit = 8 * time.Second
	descrSysOid  = ".1.3.6.1.2.1.1.1"
	classOid     = ".1.3.6.1.2.1.47.1.1.1.1.5" // 3 = chasis
	serialOid    = ".1.3.6.1.2.1.47.1.1.1.1.11"
	modelOid     = ".1.3.6.1.2.1.47.1.1.1.1.13"
	chassisClass = 3
)

var (
	inDescr = regexp.MustCompile(`(?:^|[ ,])Version ([^\s,]{1,40})(?:,|\s|$)`)
	osShape = regexp.MustCompile(`^[A-Za-z][\w .()\[\]/-]{1,60}$`)
)

// deDescr saca sistema y versión de lo que dicen los Cisco de sí mismos; vacíos si no se reconoce.
func fromDescr(t string) (os, version string) {
	t, _, _ = strings.Cut(strings.TrimSpace(strings.ReplaceAll(t, "\r", "")), "\n")
	if os, _, _ = strings.Cut(t, ","); !osShape.MatchString(os) {
		os = ""
	}
	if m := inDescr.FindStringSubmatch(t); m != nil {
		version = reading.FromDevice(m[1])
	}
	return reading.FromDevice(os), version
}

// cuando toca leer la versión: cada 6 h, o en una hora si no se pudo.
type versionTurn struct {
	touches time.Time
	l       []reading.Version
}

func (t *versionTurn) watch(ctx context.Context, now time.Time, read func(context.Context) []reading.Version) []reading.Version {
	if now.Before(t.touches) && t.touches.Sub(now) <= everyVersion { // la hora pudo regresar
		return t.l
	}
	ctx, end := context.WithTimeout(ctx, versionLimit)
	defer end()
	l := slices.DeleteFunc(read(ctx), reading.Version.Empty)
	if t.touches = now.Add(everyVersion); len(l) == 0 {
		t.touches = now.Add(otherVersion)
		return t.l
	}
	t.l = l
	return l
}

// version por SNMP. Cada dato que la vista no deje ver queda vacío; nada de esto tumba la lectura del switch.
func (s *Switch) version(ctx context.Context) []reading.Version {
	v := reading.Version{IP: s.Host, Source: reading.BySNMP, Read: s.now().UTC()}
	if t, err := s.l.Table(ctx, descrSysOid); err == nil && len(t) == 1 {
		for _, x := range t {
			v.OS, v.Version = fromDescr(x.Text)
		}
	}
	if classes, err := s.l.Table(ctx, classOid); err == nil {
		var chassis []string
		for k, x := range classes {
			if x.Num == chassisClass {
				chassis = append(chassis, k)
			}
		}
		if len(chassis) == 1 { // con varios (una pila) no se sabe cuál es «la» serie
			de := func(oid string) string {
				t, err := s.l.Table(ctx, oid)
				if err != nil {
					return ""
				}
				return reading.FromDevice(t[chassis[0]].Text)
			}
			v.Serial, v.Model = de(serialOid), de(modelOid) // la versión, solo de sysDescr: de ENTITY se escribe distinto y sería un cambio que no pasó
		}
	}
	return []reading.Version{v}
}

// Dónde está la versión en el EWC: lo suyo y lo de cada AP, en consultas aparte. Los campos no se han visto en el equipo del dueño: lo que no venga queda vacío.
var versionQueries = map[string][2]string{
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

func (e *EWC) versions(ctx context.Context) (l []reading.Version) {
	t := time.Now().UTC()
	if d, err := e.get(ctx, versionQueries["sistema"][0], versionQueries["sistema"][1]); err == nil {
		var x map[string]struct {
			Version string `json:"software-version"`
		}
		if json.Unmarshal(d, &x) == nil && len(x) == 1 && e.host() != "" {
			for _, and := range x {
				v := reading.Version{IP: e.host(), Source: reading.ByRESTCONF, Read: t}
				v.OS, v.Version = fromDescr(and.Version)
				l = append(l, v)
			}
		}
	}
	if d, err := e.get(ctx, versionQueries["aps"][0], versionQueries["aps"][1]); err == nil {
		var x map[string][]struct {
			IP     string `json:"ip-addr"`
			Detail struct {
				Version struct {
					SW   json.RawMessage `json:"sw-version"`
					View *struct {
						Version, Release, Maint, Build *number
					} `json:"sw-ver"`
				} `json:"wtp-version"`
				Static struct {
					Card struct {
						Serial string `json:"wtp-serial-num"`
					} `json:"board-data"`
					Models struct {
						Model string `json:"model"`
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
					v := reading.Version{IP: a.IP, Source: reading.ByRESTCONF, Read: t, Serial: reading.FromDevice(a.Detail.Static.Card.Serial), Model: reading.FromDevice(a.Detail.Static.Models.Model)}
					var sw string
					if json.Unmarshal(a.Detail.Version.SW, &sw) == nil {
						v.Version = reading.FromDevice(sw)
					}
					if n := a.Detail.Version.View; v.Version == "" && n != nil && n.Version != nil && n.Release != nil && n.Maint != nil && n.Build != nil {
						v.Version = fmt.Sprintf("%d.%d.%d.%d", *n.Version, *n.Release, *n.Maint, *n.Build)
					}
					l = append(l, v)
				}
			}
		}
	}
	return l
}
