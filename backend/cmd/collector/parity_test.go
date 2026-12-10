package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tonatiuh/backend/internal/logging"
)

var completeSecrets = map[string]logging.Secret{"SW_USER": "u", "SW_AUTH": "authentication", "SW_PRIV": "privacidad", "EWC_USER": "u", "EWC_PASSWORD": "c",
	"MQTT_USER": "u", "MQTT_PASSWORD": "c", "BAMBU_UID": "1234567", "BAMBU_SERIAL": "01S00A000000000", "BAMBU_TOKEN": "t", "TPLINK_PASSWORD": "c",
	"SNMP_GARAGE_USER": "u", "SNMP_GARAGE_AUTH": "authentication", "SNMP_GARAGE_PRIV": "privacidad",
	"OPENWRT_USER": "u", "OPENWRT_PASSWORD": "c", "MIKROTIK_USER": "u", "MIKROTIK_PASSWORD": "c", "NETGEAR_USER": "c", "NETGEAR_PASSWORD": "c", "TR064_USER": "c", "TR064_PASSWORD": "c", "OMADA_CLIENT_ID": "c", "OMADA_CLIENT_SECRET": "c", "UNIFI_USER": "c", "UNIFI_PASSWORD": "c", "OPNSENSE_KEY": "c", "OPNSENSE_SECRET": "c"}

func completeConfig(d string) string {
	return `{"modem": "127.0.0.1", "probes": true, "internet": true, "switch": {"host": "127.0.0.1"}, "ewc": {"url": "https://127.0.0.1", "fingerprint": "` + strings.Repeat("ab", 32) + `"},
		"speed": {"url": "https://127.0.0.1"}, "upnp": {"description": "http://127.0.0.1:5000/desc.xml"},
		"computer": {"broker": "127.0.0.1:1883", "topic": "pc/estado", "mac": "00:00:5e:00:53:99", "fields": {"cpu": "cpu"}},
		"printer": {"ip": "127.0.0.1", "url": "ipp://127.0.0.1/ipp/print"},
		"host": {"root": "/", "disk": "/"}, "bambu": {"server": "us.mqtt.bambulab.com:8883"}, "go2rtc": "http://127.0.0.1:1984",
		"syslog": {"listen": "127.0.0.1:0", "folder": "` + filepath.Join(d, "syslog") + `"}, "tplink": {"url": "http://127.0.0.1"},
		"snmp": {"devices": [{"key": "garage", "host": "127.0.0.2"}]}, "openwrt": {"url": "http://127.0.0.1"}, "mikrotik": {"url": "http://127.0.0.1"}, "netgear": {"url": "http://127.0.0.1"}, "tr064": {"url": "http://127.0.0.1"}, "omada": {"url": "http://127.0.0.1", "id": "0123456789abcdef"}, "unifi": {"url": "http://127.0.0.1", "site": "default"}, "opnsense": {"url": "http://127.0.0.1"}}`
}

// Parity of step 2 (connectors): with the complete configuration, the collector schedules the same as before, with the same paces and limits.
// PARITY_WRITE=1 rewrites testdata/modulos.txt: only before a change that must not change anything.
func TestParityOfModules(t *testing.T) {
	mods, _ := build(t, completeConfig(t.TempDir()), completeSecrets)
	var b strings.Builder
	for _, m := range mods {
		mode := "read"
		if m.Run != nil {
			mode = "run"
		}
		fmt.Fprintf(&b, "%s %s every=%s live=%s limit=%s maxWait=%s delay=%s readingKb=%d min=%s\n", m.Source, mode, m.Every, m.Live, m.Limit, m.MaxWait, m.Delay, m.ReadingKb, m.Min)
	}
	golden := filepath.Join("testdata", "modulos.txt")
	if os.Getenv("PARITY_WRITE") == "1" {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	before, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != b.String() {
		t.Errorf("what is scheduled changed:\n--- before\n%s--- now\n%s", before, b.String())
	}
}
