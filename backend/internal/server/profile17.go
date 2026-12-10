package server

import (
	"cmp"
	"context"
	"slices"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/wifi"
)

const minDisconnection = 10 * 60 // s: less than this is an iPhone that put its Wi-Fi to sleep, not a disconnection

// WifiClientDetail: like the 9800's «Client Details». The wall gets the minimum: no IP, VLAN, authentication or history.
func (s *Server) WifiClientDetail(ctx context.Context, q api.WifiClientDetailRequestObject) (api.WifiClientDetailResponseObject, error) {
	mac := reading.MAC(q.Mac)
	wall := de(ctx).ses.Role == sessions.Wall
	f, inv, now := s.LiveHub.Snapshot(), s.Inventory.Snapshot(), s.c.Now()
	r := api.WifiClientDetail{Mac: mac, Device: deviceId(inv.FromMAC(mac)), Name: text(inv.Name(mac)), Connection: api.WifiClientDetailConnectionNone}
	seen := r.Device != nil
	if c, there := clientOf(f.Clients(), mac); there && now.Sub(f.ReadWiFi) <= whileAgo {
		r.Connection, r.Now, seen = api.WifiClientDetailConnectionWifi, s.wifiState(ctx, c, now, wall), true
	}
	if f.Tplink != nil && now.Sub(f.TplinkRead) <= 2*everyTplink {
		for _, c := range f.Tplink.Clients {
			if c.MAC == mac {
				r.Tplink, seen = tokenTplinkClient(c, f.TplinkRead, wall), true
				if r.Connection == api.WifiClientDetailConnectionNone {
					r.Connection, r.Now = api.WifiClientDetailConnectionTplink, tplinkState(c, f.TplinkRead, wall)
				}
			}
		}
	}
	if r.Connection == api.WifiClientDetailConnectionNone {
		for _, p := range f.Ports() {
			for _, m := range p.MACs {
				if m.MAC == mac && p.Neighbor == nil {
					seen, r.Connection = true, api.WifiClientDetailConnectionCable
					if s.rawWhere(mac, "switch "+p.Port, now.Unix()) == viaTplink { // behind the TP-Link: never «cable»
						r.Connection = api.WifiClientDetailConnectionTplink
					}
				}
			}
		}
	}
	r.Blockable = r.Connection == api.WifiClientDetailConnectionWifi // Only what the controller sees can be blocked
	if !wall {
		h, err := s.wifiHistory(ctx, mac, now, int64(o(q.Params.Hours, 24))*3600, r.Connection != api.WifiClientDetailConnectionNone)
		if err != nil {
			return nil, err
		}
		r.History, seen = h, seen || len(h.Signal) > 0
	}
	if _, there := s.Series.SeenAll()[mac]; !seen && !there {
		return nil, fault.NotFound("That MAC hasn't been seen").T("error.wifi.not_seen")
	}
	return api.WifiClientDetail200JSONResponse(r), nil
}

func clientOf(l []reading.Client, mac string) (reading.Client, bool) {
	for _, c := range l {
		if c.MAC == mac {
			return c, true
		}
	}
	return reading.Client{}, false
}

// wifiState: what the controller's last reading says, with the quality and since when it has been connected without breaks.
func (s *Server) wifiState(ctx context.Context, c reading.Client, now time.Time, wall bool) *api.WifiState {
	e := &api.WifiState{Ap: c.AP, Ssid: text(c.SSID), Channel: measured(c.Channel), Snr: measured(c.SNR), Mbps: mbps(c.Mbps), Streams: c.Streams}
	if b := api.WifiStateBand(c.KnownBand()); b != "" {
		e.Band = &b
	}
	if c.Protocol != "" {
		p := api.WifiProtocol(c.Protocol)
		e.Protocol = &p
	}
	if !wall {
		e.Ip, e.Vlan, e.Authentication = text(c.IP), c.VLAN, text(c.Authentication)
	}
	byRssi, bySnr := "", ""
	if c.WithSignal() {
		e.Rssi, byRssi = &c.RSSI, quality(c.RSSI)
	}
	if c.SNR > 0 {
		bySnr = wifi.SNRQuality(float64(c.SNR))
	}
	q := func(x string) *string {
		if x == "" {
			return nil
		}
		return &x
	}
	e.Quality.Level, e.Quality.ByRssi, e.Quality.BySnr = (*api.WifiQualityLevel)(q(wifi.Worst(byRssi, bySnr))), (*api.WifiQualityByRssi)(q(byRssi)), (*api.WifiQualityBySnr)(q(bySnr))
	if tr, err := s.Series.FromClient(ctx, c.MAC, now.Add(-30*24*time.Hour).Unix(), now.Unix()+1); err == nil && len(tr) > 0 {
		d := tr[len(tr)-1].Since
		for i := len(tr) - 1; i > 0 && tr[i].Since-tr[i-1].Until <= minDisconnection; i-- { // without breaks: changing AP is not disconnecting
			d = tr[i-1].Since
		}
		e.ConnectedSince = pDate(&d)
	} else if c.Since != nil {
		e.ConnectedSince = c.Since
	}
	return e
}

// tplinkState: «now» of one only the TP-Link sees, from what it says; no signal, channel or quality. Nil if it is wired.
func tplinkState(c reading.TplinkClient, wasRead time.Time, wall bool) *api.WifiState {
	x, es := c.Client(wasRead)
	if !es {
		return nil
	}
	r := &api.WifiState{Ap: x.AP, Ssid: text(x.SSID), Mbps: c.Mbps, ConnectedSince: x.Since}
	if b := api.WifiStateBand(x.Band); b != "" {
		r.Band = &b
	}
	if !wall {
		r.Ip = text(x.IP)
	}
	return r
}

// tokenTplinkClient: what the TP-Link says; its firmware doesn't give the signal.
func tokenTplinkClient(c reading.TplinkClient, wasRead time.Time, wall bool) *api.TplinkClient {
	r := &api.TplinkClient{Name: text(c.Name), Wired: c.Wired, Guest: c.Guest, Read: wasRead.UTC(), Note: text("The TP-Link doesn't report the signal"),
		Texts: inAPI(texts.Texts{"note": texts.T("tplink.no_signal")})}
	if !wall {
		r.Ip = text(c.IP)
	}
	if b := api.TplinkClientBand(c.Band); b != "" {
		r.Band = &b
	}
	if c.DownloadBps != nil {
		n := int(*c.DownloadBps)
		r.DownloadBps = &n
	}
	if c.UploadBps != nil {
		n := int(*c.UploadBps)
		r.UploadBps = &n
	}
	return r
}

// wifiHistory in [now-span, now]: AP changes, disconnections (not seen while the controller was measuring), gaps and the signal. Also
// the disconnection that came from before the span (if it had been seen before: a new one wasn't disconnected) and the one still open
// (not with the controller now), which ends now.
func (s *Server) wifiHistory(ctx context.Context, mac string, now time.Time, span int64, connected bool) (*api.WifiHistory, error) {
	end := now.Unix() + 1
	ini := end - span
	tr, err := s.Series.FromClient(ctx, mac, ini, end)
	if err != nil {
		return nil, err
	}
	before, err := s.Series.FromClient(ctx, mac, ini-series.RawDays*series.Day, ini)
	if err != nil {
		return nil, err
	}
	// The gaps of its source: the controller's if it went through it (or it's unknown), the TP-Link's if it went through the TP-Link
	all := append(slices.Clone(before), tr...)
	fromTplink := slices.ContainsFunc(all, func(t series.WiFiSegment) bool { return t.AP == reading.APTplink })
	var gaps [][2]int64
	if !fromTplink || slices.ContainsFunc(all, func(t series.WiFiSegment) bool { return t.AP != reading.APTplink }) {
		if gaps, err = s.Series.Gaps(ctx, ini, end, minDisconnection, "ap.*"); err != nil {
			return nil, err
		}
	}
	if fromTplink {
		h, err := s.Series.Gaps(ctx, ini, end, minDisconnection, "tplink.*")
		if err != nil {
			return nil, err
		}
		gaps = joinGaps(append(gaps, h...))
	}
	h := map[string]any{"since": date(ini), "until": now.UTC(), "apChanges": []any{}, "disconnections": []any{}, "gaps": []any{}, "signal": []any{}}
	for _, x := range gaps {
		h["gaps"] = append(h["gaps"].([]any), map[string]any{"since": date(x[0]), "until": date(x[1])})
	}
	measured := func(a, z int64) (r [][2]int64) { // the break, without what the controller didn't measure
		for _, x := range gaps {
			if x[1] <= a || x[0] >= z {
				continue
			}
			if x[0] > a {
				r = append(r, [2]int64{a, x[0]})
			}
			a = max(a, x[1])
		}
		if a < z {
			r = append(r, [2]int64{a, z})
		}
		return r
	}
	// the minimum is the source's pace: 10 min with the controller; the TP-Link's if on either side it was on it
	minimum := func(aps ...string) int64 {
		if slices.Contains(aps, reading.APTplink) {
			return series.TplinkGap
		}
		return minDisconnection
	}
	disconnections := func(a, z, min int64) {
		for _, x := range measured(a, z) {
			if x[1]-x[0] >= min {
				until := date(x[1])
				if x[1] >= end {
					until = now.UTC()
				}
				h["disconnections"] = append(h["disconnections"].([]any), map[string]any{"since": date(x[0]), "until": until})
			}
		}
	}
	if len(before) > 0 && (len(tr) > 0 || !connected) { // it was disconnected since before the span
		z := end
		if len(tr) > 0 {
			z = tr[0].Since
		}
		ap := before[len(before)-1].AP
		if len(tr) > 0 {
			ap = cmp.Or(tr[0].AP, ap)
		}
		disconnections(max(ini, before[len(before)-1].Until+series.EveryReading), z, minimum(before[len(before)-1].AP, ap))
	}
	for i, t := range tr {
		p := map[string]any{"since": date(t.Since), "until": date(t.Until), "ap": t.AP, "rssi": nil, "snr": nil}
		if t.SNR > 0 {
			p["snr"] = t.SNR
		}
		if t.WithSignal() {
			p["rssi"] = t.RSSI
		}
		h["signal"] = append(h["signal"].([]any), p)
		if i == 0 {
			continue
		}
		a := tr[i-1]
		if a.AP != t.AP {
			h["apChanges"] = append(h["apChanges"].([]any), map[string]any{"when": date(t.Since), "from": a.AP, "to": t.AP})
		}
		disconnections(a.Until+series.EveryReading, t.Since, minimum(a.AP, t.AP))
	}
	if len(tr) > 0 && !connected { // it left and hasn't come back
		disconnections(tr[len(tr)-1].Until+series.EveryReading, end, minimum(tr[len(tr)-1].AP))
	}
	r, err := pass[api.WifiHistory](h)
	return &r, err
}

// joinGaps: sorted and not overlapping.
func joinGaps(h [][2]int64) [][2]int64 {
	slices.SortFunc(h, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	var r [][2]int64
	for _, x := range h {
		if n := len(r); n > 0 && x[0] <= r[n-1][1] {
			r[n-1][1] = max(r[n-1][1], x[1])
			continue
		}
		r = append(r, x)
	}
	return r
}
