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

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/reading"
)

// queries: path and fields. Asking only for what is used keeps the reply around 10 KB.
var queries = map[string][2]string{
	"clients": {"Cisco-IOS-XE-wireless-client-oper:client-oper-data", "common-oper-data(client-mac;ap-name);" +
		"dot11-oper-data(ms-mac-address;vap-ssid;current-channel;ewlc-ms-phy-type;ms-assoc-time);" +
		"traffic-stats(ms-mac-address;most-recent-rssi;most-recent-snr;speed);sisf-db-mac(mac-addr;ipv4-binding)"},
	// separate: if that version doesn't know a field, only this one fails and the clients are read anyway
	"extras": {"Cisco-IOS-XE-wireless-client-oper:client-oper-data", "traffic-stats(ms-mac-address;spatial-stream);policy-data(mac;res-vlan-id);" +
		"dot11-oper-data(ms-mac-address;ms-wifi(wpa-version;auth-key-mgmt))"},
	"aps": {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/capwap-data", "wtp-mac;name;ip-addr;device-detail/static-info/ap-models/model"},
	"radios": {"Cisco-IOS-XE-wireless-access-point-oper:access-point-oper-data/radio-oper-data",
		"wtp-mac;radio-slot-id;oper-state;current-band-id;phy-ht-cfg/cfg-data/curr-freq;phy-ht-cfg/cfg-data/chan-width"},
	"load": {"Cisco-IOS-XE-wireless-rrm-oper:rrm-oper-data/rrm-measurement", "wtp-mac;radio-slot-id;load/cca-util-percentage;load/stations"},
	"neighbors": {"Cisco-IOS-XE-wireless-rogue-oper:rogue-oper-data/rogue-data",
		"rogue-address;ssid-max-rssi;max-detected-rssi;ap-name-max-rssi;last-channel"},
}

// Models are the configuration models that make up the EWC backup.
var Models = func() []string {
	r := []string{"Cisco-IOS-XE-native:native"}
	for _, m := range []string{"wlan", "site", "rf", "ap", "general", "apf", "dot11", "rrm", "radio", "flex"} {
		r = append(r, fmt.Sprintf("Cisco-IOS-XE-wireless-%s-cfg:%s-cfg-data", m, m))
	}
	return r
}()

const maxResponse = 4 << 20

// EWC is the Wi-Fi controller. GET only.
type EWC struct {
	base     string
	user     string
	password logging.Secret
	h        *http.Client
	view     versionTurn
	// extrasDeadline: the separate query has its own; if it is slow, only it stays null and the client list comes out anyway.
	extrasDeadline time.Duration
}

// NewEWC. fingerprint is the SHA-256 of the EWC's (self-signed) certificate: that one is accepted and no other.
func NewEWC(base, user string, password logging.Secret, fingerprint string) (*EWC, error) {
	h := strings.ToLower(strings.ReplaceAll(fingerprint, ":", ""))
	u, err := url.Parse(base)
	if b, e := hex.DecodeString(h); err != nil || u.Scheme != "https" || e != nil || len(b) != sha256.Size {
		return nil, errors.New("EWC: an https URL and the SHA-256 fingerprint of its certificate are required")
	}
	t := &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, // the chain is useless (self-signed): the fingerprint is compared
		VerifyPeerCertificate: func(c [][]byte, _ [][]*x509.Certificate) error {
			if len(c) > 0 {
				if s := sha256.Sum256(c[0]); hex.EncodeToString(s[:]) == h {
					return nil
				}
			}
			return errors.New("the EWC certificate changed: check the fingerprint before going on")
		}}, MaxConnsPerHost: 2, IdleConnTimeout: 2 * time.Minute}
	return &EWC{extrasDeadline: 15 * time.Second, base: strings.TrimRight(base, "/") + "/", user: user, password: password, h: &http.Client{Transport: t, Timeout: 40 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (e *EWC) get(ctx context.Context, rpath, fields string) ([]byte, error) {
	u := e.base + rpath
	if fields != "" {
		u += "?fields=" + strings.NewReplacer("%28", "(", "%29", ")", "%3B", ";", "%2F", "/").Replace(url.QueryEscape(fields))
	}
	p, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	p.SetBasicAuth(e.user, e.password.Value())
	p.Header.Set("Accept", "application/yang-data+json")
	r, err := e.h.Do(p)
	if err != nil {
		return nil, fmt.Errorf("EWC: %w", err)
	}
	defer r.Body.Close()
	d, err := io.ReadAll(io.LimitReader(r.Body, maxResponse+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("EWC: %w", err)
	case len(d) > maxResponse:
		return nil, errors.New("EWC: reply too large")
	case r.StatusCode == http.StatusNoContent || r.StatusCode == http.StatusOK && len(strings.TrimSpace(string(d))) == 0:
		return []byte("{}"), nil // no body = there are none (e.g. zero clients)
	case r.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("EWC: replied %d", r.StatusCode)
	}
	return d, nil
}

// read leaves the reply's first value in destination (RESTCONF wraps it in the module name).
func (e *EWC) read(ctx context.Context, what string, destination any) error {
	d, err := e.get(ctx, queries[what][0], queries[what][1])
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(d, &m); err != nil {
		return fmt.Errorf("EWC: unreadable reply (%s)", what)
	}
	for _, v := range m {
		if err := json.Unmarshal(v, destination); err != nil {
			return fmt.Errorf("EWC: unreadable reply (%s)", what)
		}
	}
	return nil
}

type clientsRaw struct {
	Common []struct {
		MAC string `json:"client-mac"`
		AP  string `json:"ap-name"`
	} `json:"common-oper-data"`
	Dot11 []struct {
		MAC      string `json:"ms-mac-address"`
		Channel  number `json:"current-channel"`
		SSID     string `json:"vap-ssid"`
		Physical string `json:"ewlc-ms-phy-type"`
		Since    string `json:"ms-assoc-time"`
	} `json:"dot11-oper-data"`
	Traffic []struct {
		MAC  string  `json:"ms-mac-address"`
		RSSI *number `json:"most-recent-rssi"`
		SNR  number  `json:"most-recent-snr"`
		Mbps number  `json:"speed"`
	} `json:"traffic-stats"`
	IPs []struct {
		MAC string `json:"mac-addr"`
		IP4 several[struct {
			Key struct {
				IP string `json:"ip-addr"`
			} `json:"ip-key"`
		}] `json:"ipv4-binding"`
	} `json:"sisf-db-mac"`
}

// number accepts 5 and "5": RESTCONF sends 64-bit integers as text.
type number int

func (n *number) UnmarshalJSON(b []byte) error {
	var x int
	err := json.Unmarshal([]byte(strings.Trim(string(b), `"`)), &x)
	*n = number(x)
	return err
}

// several accepts one or a list.
type several[T any] []T

func (v *several[T]) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, (*[]T)(v))
	}
	var x T
	err := json.Unmarshal(b, &x)
	*v = several[T]{x}
	return err
}

type apRaw struct {
	MAC    string `json:"wtp-mac"`
	IP     string `json:"ip-addr"`
	Name   string `json:"name"`
	Detail struct {
		Static struct {
			Models struct {
				Model string `json:"model"`
			} `json:"ap-models"`
		} `json:"static-info"`
	} `json:"device-detail"`
}

type radioRaw struct {
	MAC      string `json:"wtp-mac"`
	Slot     number `json:"radio-slot-id"`
	State    string `json:"oper-state"`
	Band     *int   `json:"current-band-id"`
	Physical struct {
		Cfg struct {
			Channel *int `json:"curr-freq"`
			Width   *int `json:"chan-width"`
		} `json:"cfg-data"`
	} `json:"phy-ht-cfg"`
}

type loadRaw struct {
	MAC  string `json:"wtp-mac"`
	Slot number `json:"radio-slot-id"`
	Load struct {
		Use      *int `json:"cca-util-percentage"`
		Stations *int `json:"stations"`
	} `json:"load"`
}

// APName: SALA → Sala. APs are shown the same no matter how they were written in the EWC.
func APName(n string) string {
	if n == "" {
		return "?"
	}
	r := []rune(strings.ToLower(n))
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func band(channel int, physical string) string {
	switch {
	case strings.Contains(physical, "6ghz"):
		return "6 GHz"
	case channel <= 0:
		return "" // not known yet
	case channel <= 14:
		return "2.4 GHz"
	}
	return "5 GHz"
}

// Read clients and APs.
func (e *EWC) Read(ctx context.Context, _ reading.Orders) (any, error) {
	var c clientsRaw
	var aps []apRaw
	var radios []radioRaw
	var load []loadRaw
	for what, d := range map[string]any{"clients": &c, "aps": &aps, "radios": &radios, "load": &load} {
		if err := e.read(ctx, what, d); err != nil {
			return nil, err
		}
	}
	if len(aps) == 0 { // the EWC lives on an AP: with none, the reply isn't credible
		return nil, errors.New("EWC: listed no AP")
	}
	l := clients(c)
	var x extrasRaw
	cx, end := context.WithTimeout(ctx, e.extrasDeadline)
	if e.read(cx, "extras", &x) == nil {
		x.set(l)
	}
	end()
	return reading.WiFiData{Clients: l, APs: points(aps, radios, load), Versions: e.view.watch(ctx, time.Now(), e.versions)}, nil
}

// extrasRaw: what the separate query returns.
type extrasRaw struct {
	Traffic []struct {
		MAC     string  `json:"ms-mac-address"`
		Streams *number `json:"spatial-stream"`
	} `json:"traffic-stats"`
	Policy []struct {
		MAC  string  `json:"mac"`
		VLAN *number `json:"res-vlan-id"`
	} `json:"policy-data"`
	Dot11 []struct {
		MAC  string `json:"ms-mac-address"`
		WiFi struct {
			WPA string `json:"wpa-version"`
			AKM string `json:"auth-key-mgmt"`
		} `json:"ms-wifi"`
	} `json:"dot11-oper-data"`
}

func (x extrasRaw) set(l []reading.Client) {
	for i := range l {
		c := &l[i]
		for _, t := range x.Traffic {
			if t.Streams != nil && *t.Streams >= 1 && *t.Streams <= 8 && reading.MAC(t.MAC) == c.MAC {
				n := int(*t.Streams)
				c.Streams = &n
			}
		}
		for _, p := range x.Policy {
			if p.VLAN != nil && *p.VLAN >= 1 && *p.VLAN <= 4094 && reading.MAC(p.MAC) == c.MAC {
				n := int(*p.VLAN)
				c.VLAN = &n
			}
		}
		for _, d := range x.Dot11 {
			if reading.MAC(d.MAC) == c.MAC {
				c.Authentication = authentication(d.WiFi.WPA, d.WiFi.AKM)
			}
		}
	}
}

// authentication: «WPA2-PSK», «WPA3-SAE»…; what isn't recognized, as it is and short.
func authentication(wpa, akm string) string {
	a := strings.TrimPrefix(akm, "dot11-akm-")
	a = map[string]string{"psk": "PSK", "sae": "SAE", "802-1x": "802.1X", "ft-psk": "FT-PSK", "ft-sae": "FT-SAE", "ft-802-1x": "FT-802.1X", "owe": "OWE"}[a]
	if a == "" {
		return reading.FromDevice(akm)
	}
	if w := strings.ToUpper(reading.FromDevice(wpa)); w != "" {
		return w + "-" + a
	}
	return a
}

// protocol from ewlc-ms-phy-type (client-dot11ax-5ghz-prot…): the newest one it names.
func protocol(physical string) string {
	for _, p := range []string{"ax", "ac", "n", "a", "g", "b"} {
		if strings.Contains(physical, "dot11"+p) {
			return "802.11" + p
		}
	}
	return ""
}

func clients(c clientsRaw) []reading.Client {
	r := []reading.Client{}
	for _, x := range c.Common {
		m := reading.MAC(x.MAC)
		if m == "" {
			continue
		}
		n := reading.Client{MAC: m, AP: APName(x.AP), RSSI: reading.NoSignal, Band: band(0, "")}
		for _, d := range c.Dot11 {
			if d.MAC == x.MAC {
				n.SSID, n.Channel, n.Band, n.Protocol = d.SSID, int(d.Channel), band(int(d.Channel), d.Physical), protocol(d.Physical)
				if t, err := time.Parse(time.RFC3339Nano, d.Since); err == nil {
					u := t.UTC()
					n.Since = &u
				}
			}
		}
		for _, t := range c.Traffic {
			if t.MAC == x.MAC {
				if t.RSSI != nil {
					n.RSSI = int(*t.RSSI)
				}
				n.SNR, n.Mbps = int(t.SNR), int(t.Mbps)
			}
		}
		for _, i := range c.IPs {
			if i.MAC == x.MAC && len(i.IP4) > 0 {
				n.IP = i.IP4[0].Key.IP
			}
		}
		r = append(r, n)
	}
	slices.SortStableFunc(r, func(a, b reading.Client) int { return cmp.Or(cmp.Compare(a.AP, b.AP), cmp.Compare(b.RSSI, a.RSSI)) })
	return r
}

func points(aps []apRaw, radios []radioRaw, load []loadRaw) []reading.AP {
	r := []reading.AP{}
	for _, a := range aps {
		n := reading.AP{Name: APName(a.Name), IP: a.IP, MACRadio: reading.MAC(a.MAC), Model: a.Detail.Static.Models.Model, Radios: []reading.Radio{}}
		for _, x := range radios {
			if x.MAC != a.MAC || x.State == "" { // slot without a radio (e.g. the empty module of an AP3802)
				continue
			}
			rad := reading.Radio{Band: "?", Channel: x.Physical.Cfg.Channel, WidthMHz: x.Physical.Cfg.Width, On: x.State == "radio-up"}
			if x.Band != nil && *x.Band >= 0 && *x.Band <= 2 {
				rad.Band = []string{"2.4 GHz", "5 GHz", "6 GHz"}[*x.Band]
			}
			for _, k := range load {
				if k.MAC == x.MAC && k.Slot == x.Slot {
					rad.ChannelUse, rad.Stations = k.Load.Use, k.Load.Stations
				}
			}
			n.Radios = append(n.Radios, rad)
		}
		slices.SortStableFunc(n.Radios, func(a, b reading.Radio) int { return cmp.Compare(a.Band, b.Band) })
		r = append(r, n)
	}
	slices.SortFunc(r, func(a, b reading.AP) int { return cmp.Compare(a.Name, b.Name) })
	return r
}

// Neighbors: foreign networks. A heavy query that changes little: every 15 min.
func (e *EWC) Neighbors(ctx context.Context, _ reading.Orders) (any, error) {
	var l []struct {
		MAC     string  `json:"rogue-address"`
		SSID    string  `json:"ssid-max-rssi"`
		RSSI    *number `json:"max-detected-rssi"`
		AP      string  `json:"ap-name-max-rssi"`
		Channel number  `json:"last-channel"`
	}
	if err := e.read(ctx, "neighbors", &l); err != nil {
		return nil, err
	}
	r := []reading.Neighbor{}
	for _, x := range l {
		m := reading.MAC(x.MAC)
		if x.Channel == 0 || m == "" {
			continue
		}
		v := reading.Neighbor{MAC: m, SSID: x.SSID, RSSI: -100, AP: APName(x.AP), Channel: int(x.Channel), Band: band(int(x.Channel), "")}
		if x.RSSI != nil {
			v.RSSI = int(*x.RSSI)
		}
		r = append(r, v)
	}
	return r, nil
}

// Config returns the full config, one model after another, as stable JSON: keys in order and one datum per line, so it can be compared. Reads only.
func (e *EWC) Config(ctx context.Context) ([]byte, error) {
	r := map[string]any{}
	for _, m := range Models {
		d, err := e.get(ctx, m, "")
		if err != nil {
			return nil, err
		}
		var v any
		x := json.NewDecoder(bytes.NewReader(d))
		x.UseNumber()
		if err := x.Decode(&v); err != nil {
			return nil, fmt.Errorf("EWC: unreadable reply (%s)", m)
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
