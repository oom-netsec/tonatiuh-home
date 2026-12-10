package snmpswitch

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/snmp"
)

// TestLab reads a real snmpd (Release's lab, release/lab/targets/snmp.sh) when LAB_SNMP_HOST is set; otherwise it is skipped. Built
// with `go test -c`, it runs on the lab host inside a simulated device's namespace: LAB_SNMP_COMMUNITY for v2c, or LAB_SNMP_USER,
// LAB_SNMP_AUTH and LAB_SNMP_PRIV for v3 (SHA-256). It prints the reading for the record.
func TestLab(t *testing.T) {
	host := os.Getenv("LAB_SNMP_HOST")
	if host == "" {
		t.Skip("no lab")
	}
	for _, v3 := range []bool{false, true} {
		c := snmp.Config{Host: host, Community: logging.Secret(os.Getenv("LAB_SNMP_COMMUNITY")), Wait: 3 * time.Second}
		if v3 {
			c = snmp.Config{Host: host, User: os.Getenv("LAB_SNMP_USER"), Auth: logging.Secret(os.Getenv("LAB_SNMP_AUTH")), Priv: logging.Secret(os.Getenv("LAB_SNMP_PRIV")), SHA256: true, Wait: 3 * time.Second}
		}
		cl, err := snmp.New(c)
		if err != nil {
			t.Fatal(err)
		}
		r := New(cl, time.Now)
		if _, err := r.Read(context.Background()); err != nil {
			t.Fatalf("v3=%v: %v", v3, err)
		}
		time.Sleep(2 * time.Second)
		d, err := r.Read(context.Background())
		if err != nil {
			t.Fatalf("v3=%v: %v", v3, err)
		}
		b, _ := json.Marshal(d)
		t.Logf("v3=%v: %s", v3, b)
		if len(d.Ports) == 0 || d.Ports[0].InBps == nil {
			t.Errorf("v3=%v: no ports or no rate", v3)
		}
		cl.Close()
	}
}
