package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/orders"
)

// blocks on the Wi-Fi between the real services: off, set, killed halfway and removed.
func (c *home) blocks(mac, point string) {
	c.t.Helper()
	view := func() (x struct {
		State      string
		Blocked    *[]struct{ Mac, Who string }
		InProgress *struct{ Id string }
	}) {
		c.t.Helper()
		k, d := c.ask("GET", "/network/wifi/blocks", "viewer", nil, nil)
		if err := json.Unmarshal(d, &x); k != 200 || err != nil {
			c.t.Fatal(k, string(d))
		}
		return x
	}
	if x := view(); x.State != "not_configured" || x.Blocked != nil {
		c.t.Fatalf("%+v", x)
	}
	e, err := fakeewc.New()
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(e.Close)
	sec := filepath.Dir(c.rpath("rw.env")) // next to the secrets, as operar.sh ewc leaves it
	e.Secrets(c.t, sec, `[{"mac":"00:00:5e:00:53:01","why":"este servidor (eth0)"}]`)
	private, err := os.ReadFile(filepath.Join(sec, "ewc_ed25519"))
	if err != nil {
		c.t.Fatal(err)
	}
	var m map[string]any
	j, err := os.ReadFile(c.rpath("executor.json"))
	if err != nil || json.Unmarshal(j, &m) != nil {
		c.t.Fatal(err)
	}
	m["ewc"] = map[string]string{"address": e.Dir}
	c.config("executor.json", m)
	c.stop("executor")
	c.launch("executor")
	c.until("the executor sees it", 15*time.Second, func() bool {
		k, d := c.ask("GET", "/network/wifi/blocks", "viewer", nil, nil)
		return k == 200 && strings.Contains(string(d), `"ready"`)
	})
	asks := func(action string) string {
		c.t.Helper()
		body := map[string]any{"action": action, "mac": mac, "name": nil, "reason": "test", "confirmed": true}
		for range 2 { // if it has a name, the first one says so
			k, d := c.ask("POST", "/network/wifi/blocks", "admin", body, map[string]string{"X-Pin": pin})
			var r struct {
				Id     string
				Detail struct{ Current *string }
			}
			_ = json.Unmarshal(d, &r)
			if k == 409 && r.Detail.Current != nil {
				body["name"] = *r.Detail.Current
				continue
			}
			if k != 202 {
				c.t.Fatal(k, string(d))
			}
			return r.Id
		}
		c.t.Fatal("it was not accepted")
		return ""
	}
	ends := func(id, phase string) {
		c.t.Helper()
		c.until(phase, 30*time.Second, func() bool {
			_, d := c.ask("GET", "/network/wifi/blocks/changes/"+id, "viewer", nil, nil)
			return strings.Contains(string(d), `"phase":"`+phase+`"`)
		})
	}
	id := asks("block")
	ends(id, "done")
	if f, there := e.List()[point]; !there || f.Description != orders.Brand(id) {
		c.t.Fatal(e.List())
	}
	if x := view(); x.Blocked == nil || len(*x.Blocked) != 1 || (*x.Blocked)[0].Who != "admin" {
		c.t.Fatalf("%+v", x)
	}
	if k, _ := c.ask("GET", "/network/wifi/blocks", "", nil, nil); k != 401 {
		c.t.Error(k)
	}
	// the executor dies with the order given and without knowing how it ended: when it comes back it does not repeat it and it is left for review
	e.Con(func(e *fakeewc.Controller) { e.Silences = "no wireless" })
	n := len(e.Orders())
	id = asks("unblock")
	c.until("it sends it", 15*time.Second, func() bool { return len(e.Orders()) > n })
	p := c.procs["executor"]
	p.Process.Kill()
	p.Wait()
	e.Con(func(e *fakeewc.Controller) { e.Silences = "" })
	c.launch("executor")
	ends(id, "review")
	if o := e.Orders(); len(o) != n+1 {
		c.t.Error("it repeated it", o)
	}
	c.until("read again", 15*time.Second, func() bool { x := view(); return x.Blocked != nil && len(*x.Blocked) == 0 })
	if _, d := c.ask("GET", "/operations/timeline", "viewer", nil, nil); !strings.Contains(string(d), "timeline.block.block") {
		c.t.Error("it is not in the timeline")
	}
	if strings.Contains(c.log.String(), strings.Split(string(private), "\n")[2]) {
		c.t.Error("the key came out in the logs")
	}
}
