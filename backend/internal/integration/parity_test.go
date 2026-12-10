package integration

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Parity of step 2 (connectors): with the same inputs, /settings/sources, the inventory and the actions come out identical before and
// after. What depends on the clock or on chance (moments, ids, measurements) is masked; everything else is compared byte by byte.
// PARITY_WRITE=1 rewrites testdata/paridad with today's code: only before a change that must not change anything.

var (
	moment = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$`)
	uuid   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// vary: fields that depend on when they were asked for (probe state, measurements, ages).
var vary = map[string]bool{"lastGood": true}

func mask(x any) any {
	switch v := x.(type) {
	case map[string]any:
		for k, y := range v {
			if vary[k] {
				v[k] = "…"
			} else {
				v[k] = mask(y)
			}
		}
	case []any:
		for i, y := range v {
			v[i] = mask(y)
		}
	case string:
		if moment.MatchString(v) {
			return "<moment>"
		}
		if uuid.MatchString(v) {
			return "<id>"
		}
	}
	return x
}

func (c *home) parity() {
	c.t.Helper()
	for _, r := range []struct{ rpath, file string }{{rpath: "/settings/sources", file: "sources.json"}, {rpath: "/devices", file: "devices.json"}, {rpath: "/actions", file: "actions.json"}} {
		k, d := c.ask("GET", r.rpath, "admin", nil, nil)
		if k != 200 {
			c.t.Fatalf("%s: %d %s", r.rpath, k, d)
		}
		var x any
		if err := json.Unmarshal(d, &x); err != nil {
			c.t.Fatal(r.rpath, err)
		}
		if l, ok := x.([]any); ok && r.file == "sources.json" { // the order of the sources is the order of arrival
			slices.SortFunc(l, func(a, b any) int {
				return strings.Compare(a.(map[string]any)["id"].(string), b.(map[string]any)["id"].(string))
			})
		}
		today, _ := json.MarshalIndent(mask(x), "", " ")
		today = append(today, '\n')
		golden := filepath.Join("testdata", "paridad", r.file)
		if os.Getenv("PARITY_WRITE") == "1" {
			os.MkdirAll(filepath.Dir(golden), 0o755)
			if err := os.WriteFile(golden, today, 0o644); err != nil {
				c.t.Fatal(err)
			}
			continue
		}
		before, err := os.ReadFile(golden)
		if err != nil {
			c.t.Fatal(err)
		}
		if !bytes.Equal(before, today) {
			c.t.Errorf("%s changed:\n--- before\n%s\n--- now\n%s", r.rpath, before, today)
		}
	}
}

// connectors: end to end, what the real collector says reaches the API (with largestKb, which the limits are set from).
func (c *home) connectors() {
	c.t.Helper()
	c.until("see the connectors", 20*time.Second, func() bool {
		k, d := c.ask("GET", "/settings/connectors", "viewer", nil, nil)
		var l []struct {
			Id, State string
			LargestKb *int
		}
		if k != 200 || json.Unmarshal(d, &l) != nil {
			return false
		}
		e := map[string]string{}
		for _, x := range l {
			e[x.Id] = x.State
			if x.Id == "cisco-ios" && (x.LargestKb == nil || *x.LargestKb < 1) {
				return false
			}
		}
		return e["cisco-ios"] == "ok" && e["cisco-ewc"] == "ok" && e["host"] == "ok" && e["speedtest"] == "off" && e["bambu"] == "off"
	})
}
