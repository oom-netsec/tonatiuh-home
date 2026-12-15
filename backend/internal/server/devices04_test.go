package server

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/devices"
	"tonatiuh/backend/internal/reading"
)

// 0.4: the supported-device catalog, read only, for whoever is signed in; an upcoming connector shows as not available.
func TestSupportedDevices(t *testing.T) {
	b := newBench(t)
	var l []struct {
		Id, Brand, Connector, Guide string
		Available                   bool
		Models, Sees, Misses, Steps []string
		Verified                    *struct{ Level, TestedOn, Tonatiuh string }
		Texts                       map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/connectors/devices", role: "viewer"}, &l)
	if len(l) != len(devices.List()) || l[0].Id != devices.List()[0].ID {
		t.Fatal(len(l))
	}
	by := map[string]int{}
	for i, x := range l {
		by[x.Id] = i
	}
	if x := l[by["anything_else"]]; x.Texts["family"].Key != "device.anything_else.family" || x.Texts["brand"].Key != "device.brand.any" {
		t.Errorf("family and «any» carry their texts: %+v", x.Texts)
	}
	if x := l[by["cisco_ewc"]]; x.Texts["brand"].Key != "" || x.Texts["family"].Key != "device.cisco_ewc.family" {
		t.Errorf("a brand name is not translated: %+v", x.Texts)
	}
	if x := l[by["cisco_ewc"]]; !x.Available || x.Connector != "cisco-ewc" || x.Verified != nil || x.Texts["misses.0"].Key != "device.cisco_ewc.misses.0" || x.Texts["steps.3"].Key != "device.cisco_ewc.steps.3" || len(x.Steps) != 4 {
		t.Errorf("%+v", x)
	}
	if x := l[by["netgear_router"]]; !x.Available || x.Verified != nil { // compiled in, from the specification only: not verified
		t.Errorf("%+v", x)
	}
	if x := l[by["upnp_modem"]]; x.Verified == nil || x.Verified.Level != "hardware" || x.Verified.Tonatiuh == "" {
		t.Errorf("%+v", x)
	}
	if r := b.ask(req{method: "GET", rpath: "/api/v1/connectors/devices"}); r.Code != 401 {
		t.Fatal(r.Code)
	}
	if r := b.ask(req{method: "PUT", rpath: "/api/v1/connectors/devices", role: "admin"}); r.Code != 405 && r.Code != 404 {
		t.Fatal("read only", r.Code)
	}
}

// The web app may not hold outside addresses: the core gives the guides' base (pinned to the running version) and the report form.
// The repository is set by the linker at release; a development build gives neither.
func TestAboutGivesDocsAndReportLinks(t *testing.T) {
	const repo = "https://example.invalid/tonatiuh/"
	for v, want := range map[string]string{"0.4.0": repo + "blob/v0.4.0/", "0.4.0-rc.1": repo + "blob/v0.4.0-rc.1/", "test": repo + "blob/main/",
		"development": repo + "blob/main/", "1.0/../x": repo + "blob/main/"} {
		if got := docsBase(repo, v); got == nil || *got != want {
			t.Errorf("%s: %v", v, got)
		}
	}
	if docsBase("", "0.4.0") != nil || deviceReport("") != nil || *deviceReport(repo) != repo+"issues/new?template=device_report.yml" {
		t.Fatal("no repo, no links")
	}
	for _, bad := range []string{"http://example.invalid/tonatiuh/", "https://example.invalid/tonatiuh", "javascript:alert(1)//", "https://example.invalid/a b/",
		"https://example.invalid/t\"><x/", "https:///", "https://user@example.invalid/t/"} { // audit 0.4 (K9): a bad -X bootstrap.Repo gives no links
		if docsBase(bad, "0.4.0") != nil || deviceReport(bad) != nil {
			t.Errorf("%q accepted", bad)
		}
	}
	b := newBench(t)
	var a struct{ DocsBase, DeviceReportUrl *string }
	b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "wall"}, &a)
	if a.DocsBase != nil || a.DeviceReportUrl != nil {
		t.Fatalf("%+v", a)
	}
	b.s.c.Repo = repo
	b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "wall"}, &a)
	if a.DocsBase == nil || *a.DocsBase != repo+"blob/main/" || *a.DeviceReportUrl != repo+"issues/new?template=device_report.yml" {
		t.Fatalf("%+v", a)
	}
}

// 0.4: a port's neighbour says how it was learned; a reading saved before 0.4 has no via, and it was CDP.
func TestNeighborSaysVia(t *testing.T) {
	b := newBench(t)
	b.fill()
	var p struct {
		Port struct{ Neighbor *struct{ Via, Name string } }
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/switch/ports/Gi0%2F5", role: "viewer"}, &p)
	if n := p.Port.Neighbor; n == nil || n.Via != "cdp" || n.Name != "NORTE" {
		t.Fatalf("%+v", n)
	}
}

// Routers and controllers: only those that run or have delivered; their reading as it came, with when.
func TestNetworkControllers(t *testing.T) {
	b := newBench(t)
	var l []struct {
		Connector string
		When      *time.Time
		Error     *string
		Data      *struct {
			Clients []struct {
				Mac       string
				Ip        *string
				LeaseOnly bool
			}
			DroppedNoMac int
		}
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/controllers", role: "wall"}, &l)
	if l == nil || len(l) != 0 {
		t.Fatal(l)
	}
	ip := "192.0.2.21"
	d := reading.NewNetworkData()
	d.Clients, d.DroppedNoMac = []reading.NetClient{{MAC: "00:00:5e:00:53:21", IP: &ip, LeaseOnly: true}}, 1
	j, _ := json.Marshal(d)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "openwrt", When: b.now(), EveryS: 30, Data: j}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "mikrotik", When: b.now(), EveryS: 30, Error: "MikroTik did not answer in 5 s"}); err != nil {
		t.Fatal(err)
	}
	b.good(req{method: "GET", rpath: "/api/v1/network/controllers", role: "viewer"}, &l)
	if len(l) != 2 || l[0].Connector != "openwrt" || l[0].When == nil || l[0].Data == nil || l[0].Data.Clients[0].Mac != "00:00:5e:00:53:21" || !l[0].Data.Clients[0].LeaseOnly || l[0].Data.DroppedNoMac != 1 ||
		l[1].Connector != "mikrotik" || l[1].Data != nil || l[1].Error == nil {
		t.Fatalf("%+v", l)
	}
	// audit 0.4 (K2): a source's error carries addresses, users and URLs; outside the admin, the public text (as /settings/sources)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "unifi", When: b.now(), EveryS: 30, Error: `Post "https://192.0.2.77:8443/api/login": dial tcp (user tonatiuh-ro)`}); err != nil {
		t.Fatal(err)
	}
	for role, raw := range map[string]bool{"admin": true, "viewer": false, "wall": false} {
		var tt []struct {
			Connector string
			Texts     map[string]struct{ Key string }
		}
		b.good(req{method: "GET", rpath: "/api/v1/network/controllers", role: role}, &tt)
		for _, x := range tt { // the public error carries its key, as in /settings/sources; a device's own words don't
			if x.Connector == "unifi" && (x.Texts["error"].Key == "error.device.not_answering") == raw {
				t.Errorf("%s: %+v", role, x.Texts)
			}
		}
		b.good(req{method: "GET", rpath: "/api/v1/network/controllers", role: role}, &l)
		for _, x := range l {
			if x.Connector == "unifi" && (x.Error == nil || strings.Contains(*x.Error, "192.0.2.77") != raw || strings.Contains(*x.Error, "tonatiuh-ro") != raw) {
				t.Errorf("%s: %v", role, *x.Error)
			}
		}
	}
}

// 0.5: the docs site (GitHub Pages) of the running release, derived from the repository the linker sets: only a github.com
// repository has one, at <owner, lower-cased>.github.io/<repo>/v<version>/. Any other host or form, or a build that is not a
// release, gives none; docsBase is unchanged.
func TestAboutGivesSiteBase(t *testing.T) {
	for repo, want := range map[string]string{"https://github.com/example/tonatiuh/": "https://example.github.io/tonatiuh/v0.5.0/",
		"https://github.com/Example-Org/tonatiuh/": "https://example-org.github.io/tonatiuh/v0.5.0/", "https://github.com/example/tonatiuh": "https://example.github.io/tonatiuh/v0.5.0/",
		"https://github.com/o/r.git": "https://o.github.io/r/v0.5.0/", "https://github.com/o/r.git/": "https://o.github.io/r/v0.5.0/", "https://github.com/o/r/": "https://o.github.io/r/v0.5.0/",
		"https://github.com/o/R.GIT": "https://o.github.io/R/v0.5.0/", "https://github.com/o/x.git-tools/": "https://o.github.io/x.git-tools/v0.5.0/"} { // a clone URL's .git is not part of the site's path (audit 0.5, W8)
		if got := siteBase(repo, "0.5.0"); got == nil || *got != want {
			t.Errorf("%s: %v", repo, got)
		}
	}
	for _, v := range []string{"development", "test", "1.0/../x", "", "0.5.0-rc.1", "x/0.5.0", "../0.5.0", "a/../../0.5.0"} {
		if siteBase("https://github.com/example/tonatiuh/", v) != nil {
			t.Errorf("%q is not a published release", v)
		}
	}
	for _, bad := range []string{"", "https://example.invalid/tonatiuh/", "https://gitlab.com/example/tonatiuh/", "https://www.github.com/example/tonatiuh/",
		"http://github.com/example/tonatiuh/", "https://github.com/example/", "https://github.com/example/tonatiuh/tree/main/", "https://github.com/example/tonatiuh//",
		"https://github.com/example/to\"><x/", "https://user@github.com/example/tonatiuh/", "https://github.com:443/example/tonatiuh/", "javascript:alert(1)//",
		"https://github.com/o/.git", "https://github.com/o/.GIT/", "https://github.com/o/../", "https://github.com/o/./"} { // no repository name: no site (verification 0.5b, XW2)
		if got := siteBase(bad, "0.5.0"); got != nil {
			t.Errorf("%q gave %s", bad, *got)
		}
	}
	b := newBench(t)
	b.s.c.Version = "0.5.0"
	var a struct{ SiteBase, DocsBase *string }
	b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "wall"}, &a)
	if a.SiteBase != nil {
		t.Fatalf("without a repository: %v", *a.SiteBase)
	}
	b.s.c.Repo = "https://github.com/Example/tonatiuh/"
	b.good(req{method: "GET", rpath: "/api/v1/settings/about", role: "wall"}, &a)
	if a.SiteBase == nil || *a.SiteBase != "https://example.github.io/tonatiuh/v0.5.0/" || a.DocsBase == nil || *a.DocsBase != b.s.c.Repo+"blob/v0.5.0/" {
		t.Fatalf("%v %v", a.SiteBase, a.DocsBase)
	}
	if !regexp.MustCompile(`^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)*/v[0-9A-Za-z.+-]+/$`).MatchString(*a.SiteBase) {
		t.Fatal("outside the contract's pattern")
	}
}
