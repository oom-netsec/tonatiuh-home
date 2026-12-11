package server

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/wsd"
)

// ONVIF and RTSP cameras.

// underTest: one test at a time in the whole home.
var underTest sync.Mutex

// testReasons: the text of each reason (camera.test.<reason>).
var testReasons = map[string]string{
	"not_answering": "The camera does not answer", "credential": "The camera rejected the user or password", "no_profiles": "The camera has no video profiles",
	"other_address": "The camera gave a URL to another address: discarded", "no_video": "It answers, but there is no video at that URL", "not_understood": "The camera answered something that cannot be understood",
	"basic_unencrypted": "The camera only accepts the password unencrypted (Basic over http): it was not sent",
}

// homeNetwork: the imported one; without it (a new install), the subnet the discovery service reports.
func (s *Server) homeNetwork() (netip.Prefix, error) {
	if p := s.Inventory.Snapshot().Network.Prefix; p != "" {
		return netip.ParsePrefix(p)
	}
	if r := s.LiveHub.Snapshot().SeenNetwork; r.IsValid() {
		return r, nil
	}
	return netip.Prefix{}, errors.New("the home network is not known yet")
}

// home: an IP of the home network that can be a device.
func (s *Server) home(ip string) bool {
	network, err := s.homeNetwork()
	a, e2 := netip.ParseAddr(ip)
	if err != nil || e2 != nil || !a.Is4() || !network.Contains(a) || a == network.Masked().Addr() || !reading.DeviceIP(ip) {
		return false
	}
	last := network.Masked().Addr().As4() // the broadcast address is not a device either
	for i := network.Bits(); i < 32; i++ {
		last[i/8] |= 1 << (7 - i%8)
	}
	return a != netip.AddrFrom4(last)
}

func (s *Server) TestCamera(ctx context.Context, q api.TestCameraRequestObject) (api.TestCameraResponseObject, error) {
	b := q.Body
	if !s.home(b.Ip) {
		return nil, fault.Invalid("ip", "%s is not a home address", b.Ip).T("error.camera.ip_outside", "ip", b.Ip)
	}
	if b.Path != nil && inventory.PathWithKey(*b.Path) {
		return nil, fault.Invalid("path", "The path carries a user or password: those go in the camera secret").T("error.device.path_with_secret")
	}
	if !underTest.TryLock() {
		return nil, fault.TooMany("A test is already running: wait for it to finish").T("error.camera.test_one")
	}
	defer underTest.Unlock()
	p := home.Test{IP: b.Ip, Type: string(b.Type), Path: b.Path, Profile: b.Profile, User: b.User, Password: b.Password}
	if b.Port != nil {
		p.Port = *b.Port
	}
	if b.Channel != nil {
		p.Channel = *b.Channel
	}
	c, end := context.WithTimeout(ctx, home.TestLimit+2*time.Second)
	defer end()
	var r home.Result
	if err := s.Collector.Request(c, "POST", "/cameras/test", p, &r); err != nil {
		return nil, noCollector(err)
	}
	x := api.TestCamera200JSONResponse{Ok: r.OK, Basic: r.Basic, Vendor: notEmpty(r.Vendor), Model: notEmpty(r.Model), Version: notEmpty(r.Version), Serial: notEmpty(r.Serial),
		Chosen: notEmpty(r.Chosen), Codec: notEmpty(r.Codec)}
	for _, l := range r.Profiles {
		x.Profiles = append(x.Profiles, struct {
			Codec  *string `json:"codec"`
			Height *int    `json:"height"`

			Name  string `json:"name"`
			Token string `json:"token"`
			Width *int   `json:"width"`
		}{Height: notIZero(l.Height), Width: notIZero(l.Width), Codec: notEmpty(l.Codec), Name: l.Name, Token: l.Token})
	}
	if x.Profiles == nil {
		x.Profiles = make([]struct {
			Codec  *string `json:"codec"`
			Height *int    `json:"height"`

			Name  string `json:"name"`
			Token string `json:"token"`
			Width *int   `json:"width"`
		}, 0)
	}
	if m, there := testReasons[r.Reason]; there && !r.OK {
		x.Reason = &m
		x.Texts = inAPI(texts.Texts{"reason": texts.T("camera.test." + r.Reason)})
	}
	return x, nil
}

func notEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func notIZero(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func (s *Server) DiscoveredCameras(ctx context.Context, _ api.DiscoveredCamerasRequestObject) (api.DiscoveredCamerasResponseObject, error) {
	r, err := s.discover(ctx, "GET", "/cameras/discovered", connectorsWait)
	return api.DiscoveredCameras200JSONResponse(r), err
}

func (s *Server) DiscoverCameras(ctx context.Context, _ api.DiscoverCamerasRequestObject) (api.DiscoverCamerasResponseObject, error) {
	r, err := s.discover(ctx, "POST", "/cameras/discover", 8*time.Second)
	return api.DiscoverCameras200JSONResponse(r), err
}

// discover: what answered on the LAN (the collector asks), with the MAC seen at that IP and the device if it already is one. It only proposes.
func (s *Server) discover(ctx context.Context, method, rpath string, waitTime time.Duration) (api.DiscoveredCameras, error) {
	c, end := context.WithTimeout(ctx, waitTime)
	defer end()
	var w wsd.Result
	if err := s.Collector.Request(c, method, rpath, nil, &w); err != nil {
		return api.DiscoveredCameras{}, noCollector(err)
	}
	r := api.DiscoveredCameras{Data: []api.DiscoveredCamera{}, When: notZero(w.Asked)}
	inv := s.Inventory.Snapshot()
	macOf := map[string]string{}
	if ips, _ := s.ipsNow(); ips != nil {
		for m, l := range ips {
			for _, ip := range l {
				macOf[ip] = m
			}
		}
	}
	for _, x := range w.Cameras {
		if !s.home(x.IP) {
			continue
		}
		d := api.DiscoveredCamera{Ip: x.IP, Port: x.Port, Name: notEmpty(x.Name), Hardware: notEmpty(x.Hardware), Seen: x.Seen}
		if m := macOf[x.IP]; m != "" {
			d.Mac = &m
		}
		device := ""
		if d.Mac != nil {
			if e := inv.FromMAC(*d.Mac); e != nil && e.Stage != inventory.Retired {
				device = e.ID
			}
		}
		if device == "" {
			device = s.deviceWith(x.IP)
		}
		if device != "" {
			d.Device = uidP(&device)
		}
		r.Data = append(r.Data, d)
	}
	return r, nil
}
