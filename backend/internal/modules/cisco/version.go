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
	otherVersion = time.Hour // if it couldn't be read
	versionLimit = 8 * time.Second
	descrSysOid  = ".1.3.6.1.2.1.1.1"
	classOid     = ".1.3.6.1.2.1.47.1.1.1.1.5" // 3 = chassis
	serialOid    = ".1.3.6.1.2.1.47.1.1.1.1.11"
	modelOid     = ".1.3.6.1.2.1.47.1.1.1.1.13"
	chassisClass = 3
)

var (
	inDescr = regexp.MustCompile(`(?:^|[ ,])Version ([^\s,]{1,40})(?:,|\s|$)`)
	osShape = regexp.MustCompile(`^[A-Za-z][\w .()\[\]/-]{1,60}$`)
)

// fromDescr takes the system and version from what Ciscos say about themselves; empty if not recognized.
func fromDescr(t string) (so, version string) {
	t, _, _ = strings.Cut(strings.TrimSpace(strings.ReplaceAll(t, "\r", "")), "\n")
	if so, _, _ = strings.Cut(t, ","); !osShape.MatchString(so) {
		so = ""
	}
	if m := inDescr.FindStringSubmatch(t); m != nil {
		version = reading.FromDevice(m[1])
	}
	return reading.FromDevice(so), version
}

// versionTurn says when the version is due: every 6 h, or in an hour if it couldn't be read.
type versionTurn struct {
	touches time.Time
	l       []reading.Version
}

func (t *versionTurn) watch(ctx context.Context, now time.Time, read func(context.Context) []reading.Version) []reading.Version {
	if now.Before(t.touches) && t.touches.Sub(now) <= everyVersion { // the clock may have gone back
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

// version over SNMP. Each datum the view doesn't show stays empty; none of this brings down the switch reading.
func (s *Switch) version(ctx context.Context) []reading.Version {
	v := reading.Version{IP: s.Host, Source: reading.BySNMP, Read: s.now().UTC()}
	if t, err := s.l.Table(ctx, descrSysOid); err == nil && len(t) == 1 {
		for _, x := range t {
			v.SO, v.Version = fromDescr(x.Text)
		}
	}
	if classes, err := s.l.Table(ctx, classOid); err == nil {
		var chassis []string
		for k, x := range classes {
			if x.Num == chassisClass {
				chassis = append(chassis, k)
			}
		}
		if len(chassis) == 1 { // with several (a stack) it's not known which is «the» serial
			de := func(oid string) string {
				t, err := s.l.Table(ctx, oid)
				if err != nil {
					return ""
				}
				return reading.FromDevice(t[chassis[0]].Text)
			}
			v.Serial, v.Model = de(serialOid), de(modelOid) // the version only from sysDescr: ENTITY writes it differently and it would be a change that didn't happen
		}
	}
	return []reading.Version{v}
}

// versionQueries: where the version is in the EWC: its own and each AP's, in separate queries. The fields haven't been seen on the owner's device: what doesn't come stays empty.
var versionQueries = map[string][2]string{
	"system": {"Cisco-IOS-XE-device-hardware-oper:device-hardware-data/device-hardware/device-system-data", "software-version"},
	"aps":    {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/capwap-data", "wtp-mac;ip-addr;device-detail/wtp-version;device-detail/static-info/board-data;device-detail/static-info/ap-models/model"},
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
	if d, err := e.get(ctx, versionQueries["system"][0], versionQueries["system"][1]); err == nil {
		var x map[string]struct {
			Version string `json:"software-version"`
		}
		if json.Unmarshal(d, &x) == nil && len(x) == 1 && e.host() != "" {
			for _, y := range x {
				v := reading.Version{IP: e.host(), Source: reading.ByRESTCONF, Read: t}
				v.SO, v.Version = fromDescr(y.Version)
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
