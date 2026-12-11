// collector: reads the devices (read only) and delivers what it read to the core. One module per source, isolated.
//
//	collector -config /etc/tonatiuh/collector.json    serves
//	collector -config … -import-syslog /var/log/net    imports the syslog rsyslog used to keep; may be repeated, with the service stopped
//
// The reading blocks (0.2) are written by the core to settings/connectors.json; the collector hot-rebuilds only the one that changed.
package main

import (
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/clock"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/modules/mikrotik"
	netmod "tonatiuh/backend/internal/modules/net"
	"tonatiuh/backend/internal/modules/netgear"
	"tonatiuh/backend/internal/modules/omada"
	"tonatiuh/backend/internal/modules/openwrt"
	"tonatiuh/backend/internal/modules/opnsense"
	"tonatiuh/backend/internal/modules/snmpswitch"
	"tonatiuh/backend/internal/modules/tplink"
	"tonatiuh/backend/internal/modules/tr064"
	"tonatiuh/backend/internal/modules/unifi"
	"tonatiuh/backend/internal/mqtt"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/syslogd"
)

// config: a missing block turns its module off.
type config struct {
	Socket  string `json:"socket"` // its own
	Key     string `json:"key"`    // file with the key shared with the core
	Core    string `json:"core"`   // the core's socket
	Secrets string `json:"secrets"`
	Shadow  bool   `json:"shadow"` // everything at twice the interval, next to the previous app
	Store   string `json:"store"`
	Switch  *struct {
		Host string `json:"host"`
		Port uint16 `json:"port,omitempty"` // 0 = 161; another only to rehearse against a simulated device
	} `json:"switch"` // SW_USER, SW_AUTH, SW_PRIV
	Switches []struct { // the others, at most 8
		Key  string `json:"key"`
		Host string `json:"host"`
		Port uint16 `json:"port,omitempty"`
	} `json:"switches"` // SW_<KEY>_USER, SW_<KEY>_AUTH, SW_<KEY>_PRIV
	SNMP *struct {
		Devices []struct { // at most 8; each one is one more switch, source sw-<key>
			Key     string `json:"key"`
			Host    string `json:"host"`
			Port    uint16 `json:"port,omitempty"`
			Version string `json:"version,omitempty"` // v3 (also if missing) | v2c
			Privacy string `json:"privacy,omitempty"` // v3: aes (also if missing) | des, only when asked for
		} `json:"devices"`
	} `json:"snmp"` // SNMP_<KEY>_USER, _AUTH, _PRIV (v3) or SNMP_<KEY>_COMMUNITY (v2c)
	OpenWrt *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
	} `json:"openwrt"` // OPENWRT_USER, OPENWRT_PASSWORD
	MikroTik *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
	} `json:"mikrotik"` // MIKROTIK_USER, MIKROTIK_PASSWORD
	OPNsense *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
	} `json:"opnsense"` // OPNSENSE_KEY, OPNSENSE_SECRET
	UniFi *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
		Site        string `json:"site,omitempty"`
	} `json:"unifi"` // UNIFI_USER, UNIFI_PASSWORD
	Omada *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
		ID          string `json:"id,omitempty"`
	} `json:"omada"` // OMADA_CLIENT_ID, OMADA_CLIENT_SECRET
	TR064 *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
	} `json:"tr064"` // TR064_USER?, TR064_PASSWORD
	Netgear *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint,omitempty"`
	} `json:"netgear"` // NETGEAR_USER?, NETGEAR_PASSWORD
	EWC *struct {
		URL         string `json:"url"`
		Fingerprint string `json:"fingerprint"`
	} `json:"ewc"` // EWC_USER, EWC_PASSWORD
	Modem    string `json:"modem"`
	Probes   *bool  `json:"probes"`   // factory default: unset means on; false turns it off
	Internet *bool  `json:"internet"` // same
	Speed    *struct {
		URL string `json:"url"`
	} `json:"speed"`
	UPnP *struct {
		Description string `json:"description"`
	} `json:"upnp"`
	Computer *struct {
		Broker string            `json:"broker"`
		Topic  string            `json:"topic"`
		MAC    string            `json:"mac"`
		Fields map[string]string `json:"fields"`
	} `json:"computer"` // MQTT_USER, MQTT_PASSWORD
	Printer *struct {
		IP  string `json:"ip"`
		URL string `json:"url"`
	} `json:"printer"`
	Tplink *struct {
		URL  string `json:"url"`
		Port string `json:"port"` // the port of the switch it hangs from, if it can't be deduced (used by the core)
	} `json:"tplink"` // TPLINK_USER (optional, «admin»), TPLINK_PASSWORD
	Host *struct {
		Root string `json:"root"` // where the host's / is mounted; without the block, «/»
		Disk string `json:"disk"` // which file system is measured; without the block, «/»
	} `json:"host"`
	Discovery *struct {
		Socket string `json:"socket"` // without the block, /run/discovery/discovery.sock
	} `json:"discovery"`
	Settings string `json:"settings"` // the core's settings.json (first start): whether the speed test was declined
	Bambu    *struct {
		Server string `json:"server"`
	} `json:"bambu"` // BAMBU_UID, BAMBU_SERIAL, BAMBU_TOKEN
	Go2rtc string `json:"go2rtc"` // unix:/run/video/go2rtc.sock, or http://…
	// Coexistence: device → rtsp://IP:port/stream of a go2rtc that already has that camera; without it, direct.
	CamerasSources map[string]string `json:"cameraSources"`
	WSD            *struct {
		Folder string `json:"folder"` // where discovery (on the server's network) leaves what the LAN answered
	} `json:"wsd"`
	Syslog *struct {
		Listen  string `json:"listen"`
		Folder  string `json:"folder"`
		LimitMb int64  `json:"maxMb"` // 0: 2048; the oldest is deleted past that (besides the 183 days)
	} `json:"syslog"`
}

func main() {
	log := logging.New(os.Stderr, slog.LevelInfo, "collector")
	slog.SetDefault(log)
	rpath := flag.String("config", "/etc/tonatiuh/collector.json", "configuration")
	previous := flag.String("import-syslog", "", "import the syslog rsyslog kept in this folder, then exit")
	once := flag.Bool("tplink-once", false, "log in to the TP-Link, read, log out, say how many clients it saw and whether it closed the session, then exit")
	flag.Parse()
	if *once {
		if err := tplinkATime(*rpath, os.Stdout); err != nil {
			log.Error("tplink", "error", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*rpath, *previous, log); err != nil {
		log.Error("the collector stopped", "error", err)
		os.Exit(1)
	}
}

func run(rpath, previous string, log *slog.Logger) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	if previous != "" {
		return importSyslog(c, previous, log)
	}
	if c.Socket == "" || c.Core == "" || c.Store == "" {
		return errors.New("incomplete configuration: socket, core and store are required")
	}
	key, err := signing.ReadKey(c.Key)
	if err != nil {
		return err
	}
	s := map[string]logging.Secret{} // no secrets by factory default: the connectors that ask for them say what they lack
	if c.Secrets != "" {
		if s, err = bootstrap.Secrets(c.Secrets); err != nil {
			return err
		}
	}
	m := collector.New(log, c.Shadow, time.Now, collector.BySocket(signing.NewClient(c.Core, key)))
	if err := m.Save(filepath.Join(c.Store, "connector-largest.json")); err != nil { // Survives restarts and installs
		log.Warn("the saved largest delivery could not be read: it is measured again", "error", err)
	}
	v, err := newInRunning(log, rpath, s, m)
	if err != nil {
		return err
	}
	l, err := signing.Listen(c.Socket)
	if err != nil {
		return err
	}
	ctx, end := bootstrap.Context()
	defer end()
	var wg sync.WaitGroup
	wg.Go(func() { m.Run(ctx, nil) })
	wg.Go(func() { // the first pass builds everything; afterwards, only what changed
		bootstrap.Every(ctx, log, "rebuild connectors", 2*time.Second, func(context.Context) error { v.review(); return nil })
	})
	if c.Syslog != nil {
		hour := clock.New(filepath.Join(c.Store, "clock.json"), time.Now)
		wg.Go(func() {
			bootstrap.Every(ctx, log, "sort the syslog", 6*time.Hour, func(context.Context) error {
				ok, err := hour.Trusted()
				return errors.Join(err, syslogd.Sort(c.Syslog.Folder, time.Now(), c.Syslog.LimitMb<<20, ok))
			})
		})
	}
	log.Info("listening", "socket", c.Socket, "shadow", c.Shadow, "version", bootstrap.Version)
	err = bootstrap.Serve(ctx, l, signing.Require(key, time.Now, collector.Server(v.store, v.configEWC, v.fetchCover, v, wsdFolder(c))), 90*time.Second)
	end()
	wg.Wait()
	return err
}

func importSyslog(c config, folder string, log *slog.Logger) error {
	if c.Syslog == nil {
		return errors.New("the syslog block is missing: there is nowhere to put it")
	}
	ctx, end := bootstrap.Context()
	defer end()
	n, skipped, err := syslogd.Import(ctx, folder, c.Syslog.Folder, time.Now())
	for _, s := range skipped {
		log.Warn("syslog not imported", "which", s)
	}
	log.Info("syslog imported", "messages", n)
	return err
}

func web(waitTime time.Duration) *http.Client {
	return &http.Client{Timeout: waitTime, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, IdleConnTimeout: time.Minute, MaxIdleConns: 4},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// exits: what the collector's server needs from some connectors, besides their modules.
type exits struct {
	ewc     *cisco.EWC
	cover   func(context.Context) ([]byte, error)
	notices []string // what was left out of a connector that does run (a badly set switch)
}

// builder of a connector: present says whether its block is in the configuration; build makes its modules.
type builder struct {
	present func(config) bool
	build   func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error)
}

// share: the connectors that build no module of their own, and whose module they use and take the state from.
var share = map[string]string{"dahua": "tapo", "onvif": "tapo", "rtsp": "tapo"}

// order in which they are built (the usual one: parity compares it); they are the ones in connectors.yaml.
var order = []string{"cisco-ios", "cisco-ewc", "probes", "internet", "speedtest", "upnp", "pc", "agent", "ipp", "host", "bambu", "tapo", "dahua", "onvif", "rtsp", "syslog", "tplink", "snmp", "openwrt", "mikrotik", "opnsense", "unifi", "omada", "tr064", "netgear", "discovery"}

var factoryDefault = func(config) bool { return true } // 0.1: they run without a block

// saidSpeed: what was answered at first start about the speed test; said is false if it has not been answered yet.
func saidSpeed(c config) (si, said bool) {
	var a struct{ Speed *bool }
	if b, err := os.ReadFile(c.Settings); err == nil && json.Unmarshal(b, &a) == nil && a.Speed != nil {
		return *a.Speed, true
	}
	return false, false
}

// yesSpeed: it is built unless it was declined (not answered yet: built, but it does not measure).
func yesSpeed(c config) bool { si, said := saidSpeed(c); return si || !said }

var cameras = func(c config) bool { return c.Go2rtc != "" || len(c.CamerasSources) > 0 }

var builders = map[string]builder{
	"cisco-ios": {func(c config) bool { return c.Switch != nil || len(c.Switches) > 0 }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x2 *exits) ([]collector.Module, error) {
		sw, err := snmp.New(snmp.Config{Host: c.Switch.Host, Port: c.Switch.Port, User: s["SW_USER"].Value(), Auth: s["SW_AUTH"], Priv: s["SW_PRIV"]})
		if err != nil {
			return nil, err
		}
		m := cisco.NewSwitch(sw, time.Now)
		m.Host = c.Switch.Host
		r := []collector.Module{readSwitch(reading.Main, m.Read)}
		keys, hosts := map[string]bool{}, map[string]bool{c.Switch.Host: true}
		for i, x := range c.Switches { // a badly set one is left out on its own, and the reason is given
			outside := ""
			switch {
			case i >= 8:
				outside = "at most 8"
			case !reading.OtherSwitchKey(x.Key) || keys[x.Key]:
				outside = "the key is repeated or not valid (lowercase letters, digits and hyphens, up to 24; not the key of another backed-up device)"
			case x.Host == "":
				outside = "it has no host"
			case hosts[x.Host]:
				outside = "its host " + x.Host + " is another switch's"
			}
			if outside != "" {
				x2.notices = append(x2.notices, fmt.Sprintf("switch «%s» left out: %s", x.Key, outside))
				continue
			}
			keys[x.Key], hosts[x.Host] = true, true
			r = append(r, readSwitch(x.Key, otherSwitch(x.Key, x.Host, x.Port, s)))
		}
		return r, nil
	}},
	"cisco-ewc": {func(c config) bool { return c.EWC != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x *exits) ([]collector.Module, error) {
		ewc, err := cisco.NewEWC(c.EWC.URL, s["EWC_USER"].Value(), s["EWC_PASSWORD"], c.EWC.Fingerprint)
		if err != nil {
			return nil, err
		}
		x.ewc = ewc
		return []collector.Module{{Source: reading.WiFi, Every: time.Minute, Live: 30 * time.Second, Limit: 45 * time.Second, Read: ewc.Read},
			{Source: reading.Neighbors, Every: 15 * time.Minute, Limit: 45 * time.Second, Read: ewc.Neighbors}}, nil
	}},
	"probes": {func(c config) bool { return c.Probes == nil || *c.Probes }, func(*slog.Logger, config, map[string]logging.Secret, home.Store, *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Probes, Every: 30 * time.Second, Limit: 28 * time.Second, Read: netmod.Probes{Eco: netmod.Eco, Touch: netmod.Touch}.Read}}, nil
	}},
	"internet": {func(c config) bool { return c.Internet == nil || *c.Internet }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Internet, Every: time.Minute, Limit: 30 * time.Second, Read: (&netmod.Internet{Modem: c.Modem, Touch: netmod.Touch}).Read}}, nil
	}},
	"speedtest": {func(c config) bool { return c.Speed != nil || yesSpeed(c) }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		every, real := 4*time.Hour, 4*time.Hour
		if c.Shadow { // the previous app already measures every 4 h: once a day is enough to see it works (the engine doubles the pace)
			every, real = 12*time.Hour, 24*time.Hour
		}
		v := netmod.Speed{URL: "https://speed.cloudflare.com", H: web(30 * time.Second), Brand: filepath.Join(c.Store, "speedtest")}
		if c.Speed != nil {
			v.URL = cmp.Or(c.Speed.URL, v.URL)
		}
		read := func(ctx context.Context, o reading.Orders) (any, error) {
			// Without a block, it only measures if first start said yes: before that nothing goes out to the internet. Saying no turns it
			// off hot (running rebuilds speedtest when the answer changes).
			if si, _ := saidSpeed(c); c.Speed == nil && !si {
				return nil, nil
			}
			return v.Read(ctx, o)
		}
		return []collector.Module{{Source: reading.Speed, Every: every, Limit: time.Minute, Delay: max(10*time.Minute, v.Missing(real, time.Now())), Read: read}}, nil
	}},
	"upnp": {func(c config) bool { return c.UPnP != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Usage, Every: time.Minute, Limit: 20 * time.Second, Read: netmod.NewUsage(c.Modem, c.UPnP.Description, web(8*time.Second), time.Now).Read}}, nil
	}},
	"pc": {func(c config) bool { return c.Computer != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		x := c.Computer
		return []collector.Module{{Source: reading.PC, Every: time.Minute, Run: home.Computer{MQTT: mqtt.Options{Dir: x.Broker, ClientID: "tonatiuh", User: s["MQTT_USER"].Value(), Password: s["MQTT_PASSWORD"]},
			Topic: x.Topic, MAC: reading.MAC(x.MAC), Fields: x.Fields, Every: 30 * time.Second, Now: time.Now}.Run}}, nil
	}},
	"ipp": {func(c config) bool { return c.Printer != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		x := c.Printer
		return []collector.Module{{Source: reading.Printer, Every: 5 * time.Minute, Limit: 20 * time.Second, Read: home.Printer{URL: x.URL, IP: x.IP, H: web(15 * time.Second)}.Read}}, nil
	}},
	"tplink": {func(c config) bool { return c.Tplink != nil }, func(log *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		t := newTplink(log, c, s)
		return []collector.Module{{Source: reading.Tplink, Every: 15 * time.Minute, Limit: time.Minute, Read: t.Read}}, nil // logs in, reads and logs out; 96 times a day
	}},
	"host": {factoryDefault, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		h := &home.Host{Root: "/", Disk: "/"}
		if c.Host != nil {
			h.Root, h.Disk = cmp.Or(c.Host.Root, "/"), cmp.Or(c.Host.Disk, "/")
		}
		return []collector.Module{{Source: reading.Host, Every: time.Minute, Limit: 20 * time.Second, Read: h.Read}}, nil
	}},
	"discovery": {factoryDefault, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		sock := "/run/discovery/discovery.sock"
		if c.Discovery != nil {
			sock = cmp.Or(c.Discovery.Socket, sock)
		}
		return []collector.Module{{Source: reading.ObservedSet, Every: time.Minute, Limit: 10 * time.Second, Read: observed(sock)}}, nil
	}},
	"bambu": {func(c config) bool { return c.Bambu != nil }, func(log *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x *exits) ([]collector.Module, error) {
		account, err := bambu.NewAccount(c.Bambu.Server, filepath.Join(c.Store, "bambu-client"), s)
		if err != nil {
			return nil, err
		}
		m := bambu.NewModule(account, time.Now)
		x.cover = (&bambu.Covers{Module: m, H: web(15 * time.Second), Log: log}).Fetch
		return []collector.Module{{Source: reading.Bambu, Every: time.Minute, MaxWait: 5 * time.Minute, Run: m.Run}}, nil
	}},
	// tapo and dahua are the same module (go2rtc by the inventory's stream type): tapo builds it and dahua shares it.
	// With blocks (0.2), running gives tapo the cameraSources of every camera connector (camerasOf).
	"tapo": {cameras, func(_ *slog.Logger, c config, _ map[string]logging.Secret, store home.Store, _ *exits) ([]collector.Module, error) {
		cam, err := home.NewCameras(c.Go2rtc, store, c.CamerasSources, web(10*time.Second), netmod.Touch)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: reading.Cameras, Every: time.Minute, Limit: 30 * time.Second, Read: cam.Read},
			{Source: reading.Cameras, Every: time.Minute, Run: cam.Watch}}, nil
	}},
	"snmp": {func(c config) bool { return c.SNMP != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x2 *exits) ([]collector.Module, error) {
		var r []collector.Module
		keys, hosts := map[string]bool{}, map[string]bool{}
		at := func(h string, p uint16) string { return net.JoinHostPort(h, strconv.Itoa(int(cmp.Or(p, 161)))) } // one agent per address and port
		for _, x := range c.Switches {                                                                          // cisco-ios's: a key or agent is one switch's only
			keys[x.Key], hosts[at(x.Host, x.Port)] = true, true
		}
		if c.Switch != nil {
			hosts[at(c.Switch.Host, c.Switch.Port)] = true
		}
		for i, x := range c.SNMP.Devices { // a badly set one is left out on its own, and the reason is given
			outside := ""
			switch {
			case i >= 8:
				outside = "at most 8"
			case !reading.OtherSwitchKey(x.Key) || keys[x.Key]:
				outside = "the key is repeated (also among cisco-ios's switches) or not valid (lowercase letters, digits and hyphens, up to 24)"
			case x.Host == "":
				outside = "it has no host"
			case hosts[at(x.Host, x.Port)]:
				outside = "its host " + at(x.Host, x.Port) + " is another switch's"
			case x.Version != "" && x.Version != "v3" && x.Version != "v2c":
				outside = "its version is not v3 or v2c"
			case x.Privacy != "" && (x.Privacy != "aes" && x.Privacy != "des" || x.Version == "v2c"):
				outside = "its privacy is not aes or des (v3 only)"
			}
			if outside != "" {
				x2.notices = append(x2.notices, fmt.Sprintf("switch «%s» left out: %s", x.Key, outside))
				continue
			}
			keys[x.Key], hosts[at(x.Host, x.Port)] = true, true
			r = append(r, readSwitch(x.Key, snmpDevice(x.Key, x.Host, x.Port, x.Version == "v2c", x.Privacy == "des", s)))
		}
		return r, nil
	}},
	"openwrt": {func(c config) bool { return c.OpenWrt != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := openwrt.New(c.OpenWrt.URL, c.OpenWrt.Fingerprint, s["OPENWRT_USER"].Value(), s["OPENWRT_PASSWORD"].Value(), time.Now)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "openwrt", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.OpenWrt.URL, r.Read)}}, nil
	}},
	"mikrotik": {func(c config) bool { return c.MikroTik != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := mikrotik.New(c.MikroTik.URL, c.MikroTik.Fingerprint, s["MIKROTIK_USER"].Value(), s["MIKROTIK_PASSWORD"].Value(), time.Now)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "mikrotik", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.MikroTik.URL, r.Read)}}, nil
	}},
	"opnsense": {func(c config) bool { return c.OPNsense != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := opnsense.New(c.OPNsense.URL, c.OPNsense.Fingerprint, s["OPNSENSE_KEY"].Value(), s["OPNSENSE_SECRET"].Value(), time.Now)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "opnsense", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.OPNsense.URL, r.Read)}}, nil
	}},
	"unifi": {func(c config) bool { return c.UniFi != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := unifi.New(c.UniFi.URL, c.UniFi.Fingerprint, c.UniFi.Site, s["UNIFI_USER"].Value(), s["UNIFI_PASSWORD"].Value())
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "unifi", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.UniFi.URL, r.Read)}}, nil
	}},
	"omada": {func(c config) bool { return c.Omada != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := omada.New(c.Omada.URL, c.Omada.Fingerprint, c.Omada.ID, s["OMADA_CLIENT_ID"].Value(), s["OMADA_CLIENT_SECRET"].Value())
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "omada", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.Omada.URL, r.Read)}}, nil
	}},
	"tr064": {func(c config) bool { return c.TR064 != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		r, err := tr064.New(c.TR064.URL, c.TR064.Fingerprint, s["TR064_USER"].Value(), s["TR064_PASSWORD"].Value(), time.Now)
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "tr064", Every: time.Minute, Live: 30 * time.Second, Limit: 45 * time.Second, // one call per host (C17)
			Read: controller(c.TR064.URL, r.Read)}}, nil
	}},
	"netgear": {func(c config) bool { return c.Netgear != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, x *exits) ([]collector.Module, error) {
		r, err := netgear.New(c.Netgear.URL, c.Netgear.Fingerprint, s["NETGEAR_USER"].Value(), s["NETGEAR_PASSWORD"].Value())
		if err != nil {
			return nil, err
		}
		return []collector.Module{{Source: "netgear", Every: time.Minute, Live: 30 * time.Second, Limit: 20 * time.Second, Read: controller(c.Netgear.URL, r.Read)}}, nil
	}},
	"dahua": {cameras, nil},
	"onvif": {cameras, nil},
	"rtsp":  {cameras, nil},
	// The agents publish on 8883 with TLS; the collector reads from the same broker with the PC's account, with another ClientID.
	"agent": {func(c config) bool { return c.Computer != nil }, func(_ *slog.Logger, c config, s map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		return []collector.Module{{Source: reading.Agents, Every: time.Minute, Run: home.Agents{MQTT: agentsMQTT(c, s), Now: time.Now}.Run}}, nil
	}},
	"syslog": {func(c config) bool { return c.Syslog != nil }, func(_ *slog.Logger, c config, _ map[string]logging.Secret, _ home.Store, _ *exits) ([]collector.Module, error) {
		rec := &syslogd.Receiver{Listen: c.Syslog.Listen, Folder: c.Syslog.Folder, Now: time.Now}
		return []collector.Module{{Source: reading.Syslog, Every: time.Minute, Run: rec.Run}}, nil
	}},
}

// DefaultBroker is the agents' broker the installer sets up; computer.broker overrides it.
const DefaultBroker = "mosquitto:1883"

func agentsMQTT(c config, s map[string]logging.Secret) mqtt.Options {
	return mqtt.Options{Dir: cmp.Or(c.Computer.Broker, DefaultBroker), ClientID: "tonatiuh-agents", User: s["MQTT_USER"].Value(), Password: s["MQTT_PASSWORD"]}
}

// readSwitch: the same pace for every switch; each one with its source.
func readSwitch(keyName string, read func(context.Context, reading.Orders) (any, error)) collector.Module {
	return collector.Module{Source: reading.SwitchSource(keyName), Every: time.Minute, Live: 10 * time.Second, Limit: 45 * time.Second, Read: read}
}

// otherSwitch: its reading or, if it can't be built (its secrets are missing), one that says what is missing: so its source shows as
// down with its reason and the main one keeps being read.
func otherSwitch(keyName, host string, port uint16, s map[string]logging.Secret) func(context.Context, reading.Orders) (any, error) {
	p := "SW_" + strings.ToUpper(strings.ReplaceAll(keyName, "-", "_")) + "_"
	sw, err := snmp.New(snmp.Config{Host: host, Port: port, User: s[p+"USER"].Value(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"]})
	if err == nil {
		m := cisco.NewSwitch(sw, time.Now)
		m.Host = host
		return m.Read
	}
	var missing []string
	for _, n := range []string{"USER", "AUTH", "PRIV"} {
		if s[p+n].Value() == "" {
			missing = append(missing, p+n)
		}
	}
	if len(missing) > 0 {
		err = errors.New(lacking(missing))
	}
	return func(context.Context, reading.Orders) (any, error) { return nil, err }
}

// snmpDevice: its reading (any brand, standard MIBs) or, without its secrets, one that says what is missing.
// des: v3 privacy with DES, only because the block says so (a switch without AES); never a fallback by itself.
func snmpDevice(keyName, host string, port uint16, v2c, des bool, s map[string]logging.Secret) func(context.Context, reading.Orders) (any, error) {
	p := "SNMP_" + strings.ToUpper(strings.ReplaceAll(keyName, "-", "_")) + "_"
	cfg, need := snmp.Config{Host: host, Port: port, User: s[p+"USER"].Value(), Auth: s[p+"AUTH"], Priv: s[p+"PRIV"], DES: des}, []string{"USER", "AUTH", "PRIV"}
	if v2c {
		cfg, need = snmp.Config{Host: host, Port: port, Community: s[p+"COMMUNITY"]}, []string{"COMMUNITY"}
	}
	sw, err := snmp.New(cfg)
	if err == nil {
		m := snmpswitch.New(sw, time.Now)
		var other *snmpswitch.Reader // v3: SHA-1 or SHA-256, whichever the switch takes; it stays with the one that answered
		if !v2c {
			cfg.SHA256 = true
			if sw2, err := snmp.New(cfg); err == nil {
				other = snmpswitch.New(sw2, time.Now)
			}
		}
		return func(ctx context.Context, _ reading.Orders) (any, error) {
			d, err := m.Read(ctx)
			if err != nil && other != nil {
				if d2, err2 := other.Read(ctx); err2 == nil {
					m, d, err = other, d2, nil
				}
			}
			if err == nil {
				other = nil // settled
			}
			if err != nil {
				if !v2c && !des { // it may be a switch whose v3 has no AES: say what to try, and only that
					return nil, fmt.Errorf("%w (with SNMPv3 on AES; if the switch has no AES privacy, set privacy: des)", err)
				}
				return nil, err
			}
			d.Host = host
			switch {
			case v2c:
				d.Unknowns = append(d.Unknowns, "clear_text") // the community travels in clear text: v3 is the recommended one
			case des:
				d.Unknowns = append(d.Unknowns, "des_privacy") // DES is weak, if better than v2c's clear text
			}
			return d, nil
		}
	}
	var missing []string
	for _, n := range need {
		if s[p+n].Value() == "" {
			missing = append(missing, p+n)
		}
	}
	if len(missing) > 0 {
		err = errors.New(lacking(missing))
	}
	return func(context.Context, reading.Orders) (any, error) { return nil, err }
}

// modules builds each connector on its own: one without its block stays off, and one half set or that can't be built stays
// incomplete without bringing down the others (before, any of those stopped the whole collector).
func modules(log *slog.Logger, c config, s map[string]logging.Secret, store home.Store) (r []collector.Module, ewc *cisco.EWC, cover func(context.Context) ([]byte, error), states []collector.ConnectorState) {
	var x exits
	byID := map[string]collector.ConnectorState{}
	for _, id := range order {
		mods, e := buildOne(log, id, c, s, store, &x, byID)
		r = append(r, mods...)
		byID[id] = e
		states = append(states, e)
	}
	return r, x.ewc, x.cover, states
}

// buildOne: the modules and the state of a connector with that configuration. previous: the states already built (the one that
// shares a module takes the state of the one that builds it). Failed: what kept it from being built with everything required set.
func buildOne(log *slog.Logger, id string, c config, s map[string]logging.Secret, store home.Store, x *exits, previous map[string]collector.ConnectorState) (r []collector.Module, e collector.ConnectorState) {
	var mp map[string]any
	j, _ := json.Marshal(c)
	_ = json.Unmarshal(j, &mp)
	there := map[string]bool{}
	for k, v := range s {
		there[k] = v.Value() != ""
	}
	f, _ := connector.From(id)
	a := builders[id]
	e = collector.ConnectorState{ID: id, State: "off", Missing: []string{}}
	switch {
	case !a.present(c):
	case len(f.Missing(mp, there)) > 0:
		e.State, e.Missing = "incomplete", f.Missing(mp, there)
		e.Error = lacking(e.Missing)
	case a.build == nil: // shares another's module: it has that one's state
		e.State, e.Error = previous[share[id]].State, previous[share[id]].Error
	default:
		x.notices = nil
		mods, err := buildSafe(a, log, c, s, store, x)
		if err != nil {
			e.State, e.Error, e.Failed = "incomplete", err.Error(), err.Error()
			break
		}
		if slices.Contains(reading.Controllers, id) && plainURL(mp[id]) { // said at once, even before a reading works (VC4, D1)
			x.notices = append(x.notices, "over http its login and what it reads travel unencrypted: use https with its fingerprint")
		}
		e.State, e.Error = "running", strings.Join(x.notices, "; ")
		for _, m := range mods {
			m.Connector, m.ReadingKb, m.Min = id, f.Limit.ReadingKb, time.Duration(f.Limit.MinS)*time.Second
			r = append(r, m)
		}
	}
	if e.Error != "" {
		log.Warn("connector not running", "connector", id, "error", e.Error)
	}
	return r, e
}

// plainURL: a connector's own section (its <id>.url) is plain http.
func plainURL(section any) bool {
	m, _ := section.(map[string]any)
	u, _ := m["url"].(string)
	return strings.HasPrefix(strings.ToLower(u), "http:")
}

// controller: a router or controller connector's reading; over plain http it says so (clear_text): its login and what it reads
// travel unencrypted (http_clear_text, audit 0.4 C11).
func controller(url string, read func(context.Context) (reading.NetworkData, error)) func(context.Context, reading.Orders) (any, error) {
	plain := strings.HasPrefix(strings.ToLower(url), "http:")
	return func(ctx context.Context, _ reading.Orders) (any, error) {
		d, err := read(ctx)
		if err != nil { // a failed read is its error only: the core keeps the last reading and its clients (VC1); refused backs off (C5)
			return nil, err
		}
		if plain {
			d.Unknowns = append(d.Unknowns, "http_clear_text")
		}
		return d, err
	}
}

// lacking: «missing a», «missing a and b», «missing a, b and c».
func lacking(l []string) string {
	if len(l) == 1 {
		return "missing " + l[0]
	}
	return "missing " + strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

func wsdFolder(c config) string {
	if c.WSD == nil {
		return ""
	}
	return c.WSD.Folder
}

// newTplink: the module, with its mark in the store (lockout, bad password and an unclosed session survive a restart).
func newTplink(log *slog.Logger, c config, s map[string]logging.Secret) *tplink.TPLink {
	return &tplink.TPLink{URL: c.Tplink.URL, Port: c.Tplink.Port, Brand: filepath.Join(c.Store, "tplink-lockout"), User: s["TPLINK_USER"].Value(),
		Password: s["TPLINK_PASSWORD"], H: web(20 * time.Second), Now: time.Now, Log: log}
}

// tplinkATime (collector -tplink-once): a single TP-Link round, for the supervised trial with the real device.
func tplinkATime(rpath string, w io.Writer) error {
	var c config
	if err := bootstrap.ReadConfig(rpath, &c); err != nil {
		return err
	}
	if c.Tplink == nil || c.Tplink.URL == "" || c.Store == "" {
		return errors.New("tplink-once: tplink.url or store missing from the configuration")
	}
	s, err := bootstrap.Secrets(c.Secrets)
	if err != nil {
		return err
	}
	ctx, end := context.WithTimeout(context.Background(), time.Minute)
	defer end()
	return newTplink(slog.Default(), c, s).Once(ctx, w)
}

// observed: what discovery (on the host's network) left in its socket.
func observed(sock string) func(context.Context, reading.Orders) (any, error) {
	h := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", sock)
	}}}
	return func(ctx context.Context, _ reading.Orders) (any, error) {
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://discovery/observed", nil)
		if err != nil {
			return nil, err
		}
		w, err := h.Do(q)
		if err != nil {
			return nil, fmt.Errorf("discovery does not answer: %w", err)
		}
		defer w.Body.Close()
		if w.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("discovery said %d", w.StatusCode)
		}
		var x reading.ObservedData
		if err := json.NewDecoder(io.LimitReader(w.Body, 4<<20)).Decode(&x); err != nil {
			return nil, err
		}
		return x, nil
	}
}

// buildSafe: a panic while building is a failure of that connector, not of the collector.
func buildSafe(a builder, log *slog.Logger, c config, s map[string]logging.Secret, store home.Store, x *exits) (mods []collector.Module, err error) {
	defer func() {
		if p := recover(); p != nil {
			mods, err = nil, fmt.Errorf("internal error while building: %v", p)
		}
	}()
	return a.build(log, c, s, store, x)
}
